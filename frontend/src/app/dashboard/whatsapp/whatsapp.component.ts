import { Component, OnInit, OnDestroy } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { DomSanitizer, SafeUrl } from '@angular/platform-browser';
import { Subscription } from 'rxjs';
import { ApiService } from '../../core/services/api.service';
import { WhatsAppEventsService } from '../../core/services/whatsapp-events.service';
import {
  WhatsAppStatus,
  WhatsAppMessage,
  WhatsAppConfig,
  WhatsAppConfigInput,
  WhatsAppConfigSource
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

  testPhone = '';
  testText = '';
  sending = false;
  sendNotice = '';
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
    private eventsService: WhatsAppEventsService
  ) {}

  ngOnInit() {
    this.loadStatus();
    this.loadMessages();
    this.loadConfig();
    this.subscribeToEvents();
  }

  ngOnDestroy() {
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
    this.events = this.eventsService.status$().subscribe({
      next: s => {
        this.live = true;
        this.applyStatus(s);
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
    this.api.getMessageLog().subscribe(m => (this.messages = m));
  }

  start() { this.runAction(this.api.startWhatsApp()); }
  stop() { this.runAction(this.api.stopWhatsApp()); }
  restart() { this.runAction(this.api.restartWhatsApp()); }
  logout() { this.runAction(this.api.logoutWhatsApp()); }

  private runAction(obs: ReturnType<ApiService['startWhatsApp']>) {
    this.busy = true;
    obs.subscribe(s => {
      this.busy = false;
      this.applyStatus(s);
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
    this.api.sendTestMessage(this.testPhone, this.testText).subscribe(res => {
      this.sending = false;
      this.sendNotice = res ? 'Pesan terkirim.' : 'Gagal mengirim — periksa koneksi WAHA.';
      this.testText = '';
      this.loadMessages();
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
        this.configNotice = r.sessionExists
          ? 'Terhubung. Sesi "' + name + '" ditemukan.'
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
