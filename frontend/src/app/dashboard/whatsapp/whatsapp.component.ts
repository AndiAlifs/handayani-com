import { Component, OnInit, OnDestroy } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { DomSanitizer, SafeUrl } from '@angular/platform-browser';
import { Subject, Subscription } from 'rxjs';
import { debounceTime } from 'rxjs/operators';
import { ApiService } from '../../core/services/api.service';
import { WhatsAppEventsService } from '../../core/services/whatsapp-events.service';
import {
  WhatsAppStatus,
  WhatsAppMessage,
  WhatsAppConfig,
  WhatsAppConfigInput,
  WhatsAppConfigSource,
  WhatsAppMessageFilter,
  EMPTY_MESSAGE_FILTER,
  MESSAGE_CONTEXTS,
  CONTACT_TYPES,
  CONTACT_TYPE_LABELS,
  WhatsAppContactType,
  normalizePhoneQuery
} from '../../core/models/whatsapp.model';

@Component({
  selector: 'app-whatsapp',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './whatsapp.component.html',
  styleUrl: './whatsapp.component.css'
})
export class WhatsappComponent implements OnInit, OnDestroy {
  status: WhatsAppStatus | null = null;
  messages: WhatsAppMessage[] = [];

  /** Whether the live event stream is currently connected. */
  live = false;

  qrUrl: SafeUrl | null = null;
  private qrObjectUrl: string | null = null;
  private qrTimer: ReturnType<typeof setInterval> | null = null;
  private events: Subscription | null = null;

  // Message log: filters, paging, and the live-but-hidden counter.
  filter: WhatsAppMessageFilter = { ...EMPTY_MESSAGE_FILTER };
  readonly contexts = MESSAGE_CONTEXTS;
  readonly contactTypes = CONTACT_TYPES;

  /** Indonesian label for a contact type; the raw value is an English enum. */
  contactLabel(type: WhatsAppContactType | string | null | undefined): string {
    if (!type) return '';
    return CONTACT_TYPE_LABELS[type as WhatsAppContactType] ?? type;
  }
  hiddenNew = 0;
  hasMore = false;
  loadingMore = false;

  expandedId: number | null = null;
  private readonly pageSize = 50;
  private filterChanges = new Subject<void>();

  testPhone = '';
  testText = '';
  sending = false;
  sendNotice = '';
  /** A failed start/stop/restart/logout. */
  actionError = '';
  /** The message log could not be read (as opposed to being empty). */
  logError = '';
  busy = false;

  // Connection settings
  config: WhatsAppConfig | null = null;
  form: WhatsAppConfigInput = { baseUrl: '', sessionName: '', apiKey: '', hmacKey: '' };
  showSettings = false;
  savingConfig = false;
  testingConfig = false;
  configNotice = '';
  configError = '';

  constructor(
    private api: ApiService,
    private sanitizer: DomSanitizer,
    private eventsService: WhatsAppEventsService,
  ) {}

  ngOnInit() {
    this.loadStatus();
    this.loadMessages();
    this.loadConfig();
    this.subscribeToEvents();
    // Typing in the phone or text box should not fire a request per keystroke.
    this.filterChanges.pipe(debounceTime(300)).subscribe(() => this.reloadMessages());
  }

  ngOnDestroy() {
    this.filterChanges.complete();
    this.events?.unsubscribe();
    this.stopQrPolling();
    this.revokeQr();
  }

  // -- Live status ---------------------------------------------------------

  /**
   * Subscribe to the gateway event stream. The badge then follows WAHA on its
   * own — including the moment a scan completes, which previously required
   * pressing Refresh. Manual Refresh stays as a backstop if the stream drops.
   */
  private subscribeToEvents() {
    this.events?.unsubscribe();
    this.events = this.eventsService.stream$().subscribe({
      next: ev => {
        this.live = true;
        if (ev.type === 'status') this.applyStatus(ev.data);
        else this.onMessageEvent(ev.data);
      },
      error: () => { this.live = false; },
      complete: () => { this.live = false; }
    });
  }

  private applyStatus(s: WhatsAppStatus) {
    this.status = s;
    if (s.status === 'SCAN_QR_CODE') {
      this.startQrPolling();
    } else {
      this.stopQrPolling();
      this.revokeQr();
    }
  }

  loadStatus() {
    this.api.getWhatsAppStatus().subscribe(s => this.applyStatus(s));
  }

  loadMessages() {
    this.reloadMessages();
  }

  /** Text inputs debounce; dropdowns apply immediately. */
  onFilterTyped() { this.filterChanges.next(); }
  onFilterPicked() { this.reloadMessages(); }

  private reloadMessages() {
    this.hiddenNew = 0;
    this.expandedId = null;
    this.logError = '';
    this.api.getMessageLog(this.filter, { limit: this.pageSize }).subscribe({
      next: m => {
        this.messages = m;
        this.hasMore = m.length === this.pageSize;
      },
      error: () => {
        this.messages = [];
        this.hasMore = false;
        this.logError = 'Gagal memuat log pesan. Coba Refresh.';
      },
    });
  }

  loadMore() {
    const oldest = this.messages[this.messages.length - 1];
    if (!oldest || this.loadingMore) return;
    this.loadingMore = true;
    this.api.getMessageLog(this.filter, { before: oldest.id, limit: this.pageSize })
      .subscribe({
        next: m => {
          this.loadingMore = false;
          this.messages = [...this.messages, ...m];
          this.hasMore = m.length === this.pageSize;
        },
        // Keep what is shown and leave "load more" on, so it can be retried.
        error: () => {
          this.loadingMore = false;
          this.logError = 'Gagal memuat pesan berikutnya. Coba lagi.';
        },
      });
  }

  hasActiveFilter(): boolean {
    return Object.values(this.filter).some(v => v !== '');
  }

  clearFilters() {
    this.filter = { ...EMPTY_MESSAGE_FILTER };
    this.reloadMessages();
  }

  toggleError(m: WhatsAppMessage) {
    if (!m.errorDetail) return;
    this.expandedId = this.expandedId === m.id ? null : m.id;
  }

  /**
   * A row arriving live is upserted by id: a brand-new message is prepended, an
   * ack on a row already on screen replaces it in place.
   */
  private onMessageEvent(m: WhatsAppMessage) {
    const known = this.messages.some(x => x.id === m.id);
    if (!this.matchesFilter(m)) {
      // An ack can push a visible row out of the current filter (sent -> read
      // while filtering on "sent"); drop it rather than leave it stale.
      if (known) this.messages = this.messages.filter(x => x.id !== m.id);
      else this.hiddenNew++;
      return;
    }
    this.messages = known
      ? this.messages.map(x => (x.id === m.id ? m : x))
      : [m, ...this.messages];
  }

  /**
   * Mirrors the server-side filter for live rows. Duplicating the rule is
   * deliberate — the alternative is refetching the whole page on every event.
   */
  private matchesFilter(m: WhatsAppMessage): boolean {
    const f = this.filter;
    if (f.direction && m.direction !== f.direction) return false;
    if (f.status && m.status !== f.status) return false;
    if (f.context && m.context !== f.context) return false;
    if (f.contactType && m.contactType !== f.contactType) return false;
    if (f.q && !(m.content ?? '').toLowerCase().includes(f.q.toLowerCase())) return false;
    if (f.phone?.trim()) {
      // Mirrors the server's `phone_number LIKE ? OR contact_name LIKE ?`.
      // Matching the number alone was not enough once the box began searching
      // names: normalizePhoneQuery('Aulia') is '', so the guard short-circuited
      // and EVERY live row passed a filter that was excluding them server-side.
      const frag = normalizePhoneQuery(f.phone);
      const byNumber = !!frag && (m.phoneNumber ?? '').includes(frag);
      const needle = f.phone.trim().toLowerCase();
      const byName = !!needle && (m.contactName ?? '').toLowerCase().includes(needle);
      if (!byNumber && !byName) return false;
    }
    return true;
  }

  start() { this.runAction(this.api.startWhatsApp()); }
  stop() { this.runAction(this.api.stopWhatsApp()); }
  restart() { this.runAction(this.api.restartWhatsApp()); }
  logout() { this.runAction(this.api.logoutWhatsApp()); }

  private runAction(obs: ReturnType<ApiService['startWhatsApp']>) {
    this.busy = true;
    this.actionError = '';
    obs.subscribe({
      next: s => {
        this.busy = false;
        this.applyStatus(s);
      },
      // Say so, and re-read the real state: the badge must not keep showing
      // what the failed action was meant to achieve.
      error: e => {
        this.busy = false;
        this.actionError = e?.error?.error || 'Perintah ke WAHA gagal. Coba lagi.';
        this.loadStatus();
      },
    });
  }

  private startQrPolling() {
    this.loadQr();
    if (this.qrTimer) return;
    this.qrTimer = setInterval(() => this.loadQr(), 5000);
  }

  private stopQrPolling() {
    if (this.qrTimer) {
      clearInterval(this.qrTimer);
      this.qrTimer = null;
    }
  }

  private loadQr() {
    this.api.getWhatsAppQR().subscribe({
      next: blob => {
        this.revokeQr();
        this.qrObjectUrl = URL.createObjectURL(blob);
        this.qrUrl = this.sanitizer.bypassSecurityTrustUrl(this.qrObjectUrl);
      },
      error: () => { /* WAHA down / not scannable — leave QR hidden */ }
    });
  }

  private revokeQr() {
    if (this.qrObjectUrl) {
      URL.revokeObjectURL(this.qrObjectUrl);
      this.qrObjectUrl = null;
    }
    this.qrUrl = null;
  }

  sendTest() {
    if (!this.testPhone || !this.testText) return;
    this.sending = true;
    this.sendNotice = '';
    // The gateway queues the message; the worker sends it under the send
    // policy, so it may wait out quiet hours. "Terkirim" (sent) claimed more
    // than that. A failure keeps the text, so nothing typed is lost, and
    // shows the gateway's reason (an invalid number is not WAHA being down).
    this.api.sendTestMessage(this.testPhone, this.testText).subscribe({
      next: () => {
        this.sending = false;
        this.sendNotice = 'Pesan masuk antrean pengiriman. Statusnya tampil di log pesan.';
        this.testText = '';
        this.loadMessages();
      },
      error: e => {
        this.sending = false;
        this.sendNotice = e?.error?.error || 'Gagal mengirim pesan. Coba lagi.';
      },
    });
  }

  // -- Connection settings -------------------------------------------------

  loadConfig() {
    this.api.getWhatsAppConfig().subscribe({
      next: c => this.applyConfig(c),
      error: () => { this.configError = 'Gagal memuat pengaturan koneksi.'; }
    });
  }

  /**
   * Only values actually stored as overrides go into the boxes; anything coming
   * from the environment is shown as a placeholder instead. That keeps "blank
   * means fall back to env" honest — leaving a field untouched cannot silently
   * pin the current environment value into the database.
   */
  private applyConfig(c: WhatsAppConfig) {
    this.config = c;
    this.form = {
      baseUrl: c.source.baseUrl === 'db' ? c.baseUrl : '',
      sessionName: c.source.sessionName === 'db' ? c.sessionName : '',
      apiKey: '',
      hmacKey: ''
    };
  }

  /**
   * A key can be set without being stored here — the environment may supply it.
   * Saying "tersimpan" in that case would misreport where the value lives.
   */
  secretPlaceholder(isSet: boolean, source?: WhatsAppConfigSource): string {
    if (!isSet) return 'Belum diatur';
    return source === 'db'
      ? 'tersimpan di sini — kosongkan untuk tetap'
      : 'dari environment — isi untuk menimpa';
  }

  testConfig() {
    this.testingConfig = true;
    this.configNotice = '';
    this.configError = '';
    this.api.testWhatsAppConfig(this.form).subscribe({
      next: r => {
        this.testingConfig = false;
        if (!r.ok) {
          this.configError = 'Tidak dapat terhubung: ' + (r.error ?? 'gagal');
          return;
        }
        const name = this.form.sessionName || this.config?.sessionName;
        // With the settings unloaded and the box empty there is no name to
        // quote; it used to read 'Sesi "undefined" ditemukan.'
        this.configNotice = r.sessionExists
          ? (name ? 'Terhubung. Sesi "' + name + '" ditemukan.' : 'Terhubung. Sesi ditemukan.')
          : 'Terhubung, tetapi sesi belum ada — tekan Start untuk membuatnya. (' +
            r.sessionCount + ' sesi di server)';
      },
      error: err => {
        this.testingConfig = false;
        this.configError = err?.error?.error ?? 'Uji koneksi gagal.';
      }
    });
  }

  saveConfig() {
    this.savingConfig = true;
    this.configNotice = '';
    this.configError = '';
    this.api.saveWhatsAppConfig(this.form).subscribe({
      next: c => {
        this.savingConfig = false;
        this.applyConfig(c);
        this.configNotice = 'Pengaturan tersimpan.';
        this.loadStatus();
      },
      error: err => {
        this.savingConfig = false;
        this.configError = err?.error?.error ?? 'Gagal menyimpan pengaturan.';
      }
    });
  }

  resetConfig() {
    if (!confirm('Hapus semua pengaturan tersimpan dan kembali ke nilai environment?')) return;
    this.savingConfig = true;
    this.configNotice = '';
    this.configError = '';
    this.api.resetWhatsAppConfig().subscribe({
      next: c => {
        this.savingConfig = false;
        this.applyConfig(c);
        this.configNotice = 'Kembali ke pengaturan environment.';
        this.loadStatus();
      },
      error: () => {
        this.savingConfig = false;
        this.configError = 'Gagal mengatur ulang pengaturan.';
      }
    });
  }

  badge(): { label: string; cls: string } {
    switch (this.status?.status) {
      case 'WORKING': return { label: '🟢 Terhubung', cls: 'ok' };
      case 'SCAN_QR_CODE': return { label: '🟡 Menunggu Scan QR', cls: 'warn' };
      case 'STARTING': return { label: '🟡 Memulai…', cls: 'warn' };
      default: return { label: '🔴 Terputus', cls: 'down' };
    }
  }
}
