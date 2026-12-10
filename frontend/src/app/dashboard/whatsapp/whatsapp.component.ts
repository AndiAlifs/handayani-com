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
  MESSAGE_STATUSES,
  messageStatusLabel,
  messageContextLabel,
  CONTACT_TYPES,
  CONTACT_TYPE_LABELS,
  WhatsAppContactType,
  normalizePhoneQuery
} from '../../core/models/whatsapp.model';
import { idDateTime } from '../../core/utils/id-date';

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
  /** Pending automatic reconnect after the stream dropped. */
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private reconnectAttempts = 0;
  /** Set when the stream dropped: the first event after reconnecting re-reads
   *  the message log, which missed whatever arrived while it was down. */
  private resyncOnNextEvent = false;
  private destroyed = false;

  // Message log: filters, paging, and the live-but-hidden counter.
  filter: WhatsAppMessageFilter = { ...EMPTY_MESSAGE_FILTER };
  readonly contexts = MESSAGE_CONTEXTS;
  readonly statuses = MESSAGE_STATUSES;
  readonly statusLabel = messageStatusLabel;
  readonly contextLabel = messageContextLabel;
  readonly idDateTime = idDateTime;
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
    this.destroyed = true;
    this.clearReconnect();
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
    this.clearReconnect();
    this.events?.unsubscribe();
    this.events = this.eventsService.stream$().subscribe({
      next: ev => {
        this.live = true;
        this.reconnectAttempts = 0;
        if (this.resyncOnNextEvent) {
          this.resyncOnNextEvent = false;
          this.reloadMessages();
        }
        if (ev.type === 'status') this.applyStatus(ev.data);
        else this.onMessageEvent(ev.data);
      },
      error: () => this.onStreamLost(),
      complete: () => this.onStreamLost(),
    });
  }

  /**
   * The stream drops on a gateway restart, a proxy idle timeout or a network
   * blip. It used to stay down until the page was reopened, with the badge
   * frozen on whatever WAHA last said (a finished QR scan kept showing the
   * QR). Reconnect with backoff (1 s, 2 s, 4 s … capped at 30 s) and re-read
   * the status, which may have changed meanwhile.
   */
  private onStreamLost() {
    this.live = false;
    this.resyncOnNextEvent = true;
    if (this.destroyed || this.reconnectTimer) return;
    const delay = Math.min(30000, 1000 * 2 ** this.reconnectAttempts);
    this.reconnectAttempts++;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.loadStatus();
      this.subscribeToEvents();
    }, delay);
  }

  private clearReconnect() {
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  /** The Refresh button: re-read the status, and reconnect at once if the
   *  stream is down rather than waiting out the backoff. */
  refresh() {
    this.loadStatus();
    if (!this.live) {
      this.reconnectAttempts = 0;
      this.subscribeToEvents();
    }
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

  /** Set when the status read failed; the last known status stays shown. */
  statusError = '';

  loadStatus() {
    this.api.getWhatsAppStatus().subscribe({
      next: s => {
        this.statusError = '';
        this.applyStatus(s);
      },
      error: () => {
        this.statusError = 'Status WhatsApp tidak bisa dibaca dari server. Yang tampil di atas adalah status terakhir yang diketahui.';
      },
    });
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
        this.logError = 'Riwayat pesan tidak bisa dimuat. Periksa koneksi Anda, lalu muat ulang halaman ini.';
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
          this.logError = 'Pesan berikutnya tidak bisa dimuat. Pilih Muat lebih banyak untuk mencoba lagi.';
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
        this.actionError = e?.error?.error || 'WAHA tidak menjalankan perintah ini. Periksa status koneksi di atas, lalu coba lagi.';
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
        this.sendNotice = 'Pesan masuk antrean pengiriman. Statusnya tampil di riwayat pesan.';
        this.testText = '';
        this.loadMessages();
      },
      error: e => {
        this.sending = false;
        this.sendNotice = e?.error?.error || 'Pesan tidak bisa dikirim. Periksa nomornya, lalu coba lagi.';
      },
    });
  }

  // -- Connection settings -------------------------------------------------

  loadConfig() {
    this.api.getWhatsAppConfig().subscribe({
      next: c => this.applyConfig(c),
      error: () => { this.configError = 'Pengaturan koneksi tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.'; }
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
      ? 'Tersimpan di sini — biarkan kosong agar tidak berubah'
      : 'Dari environment — isi untuk menggantinya';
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
          : 'Terhubung, tetapi sesi ini belum ada. Pilih Mulai untuk membuatnya. (' +
            r.sessionCount + ' sesi di server)';
      },
      error: err => {
        this.testingConfig = false;
        this.configError = err?.error?.error ?? 'Uji koneksi tidak berhasil. Periksa host dan kunci, lalu coba lagi.';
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
        this.configError = err?.error?.error ?? 'Pengaturan belum tersimpan. Periksa isiannya, lalu coba lagi.';
      }
    });
  }

  resetConfig() {
    if (!confirm('Hapus semua pengaturan koneksi yang tersimpan di sini? Koneksi akan kembali memakai nilai environment.')) return;
    this.savingConfig = true;
    this.configNotice = '';
    this.configError = '';
    this.api.resetWhatsAppConfig().subscribe({
      next: c => {
        this.savingConfig = false;
        this.applyConfig(c);
        this.configNotice = 'Koneksi kembali memakai pengaturan environment.';
        this.loadStatus();
      },
      error: () => {
        this.savingConfig = false;
        this.configError = 'Pengaturan belum dikembalikan ke environment. Coba lagi.';
      }
    });
  }

  badge(): { label: string; cls: string } {
    // Never read yet (the gateway was down from the start): say so rather
    // than claim the session is disconnected.
    if (!this.status) return { label: '⚪ Status belum diketahui', cls: 'unknown' };
    switch (this.status.status) {
      case 'WORKING': return { label: '🟢 Terhubung', cls: 'ok' };
      case 'SCAN_QR_CODE': return { label: '🟡 Menunggu pindai QR', cls: 'warn' };
      case 'STARTING': return { label: '🟡 Memulai…', cls: 'warn' };
      default: return { label: '🔴 Terputus', cls: 'down' };
    }
  }
}
