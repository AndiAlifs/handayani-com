import { Component, OnDestroy, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { AttendanceService } from '../../../core/services/attendance.service';
import { CONTACT_TYPE_LABELS, WhatsAppContactType } from '../../../core/models/whatsapp.model';

export interface SendPolicy {
  paused: boolean;
  maxPerMinute: number;
  maxPerHour: number;
  maxPerDay: number;
  minGapSeconds: number;
  jitterSeconds: number;
  maxPerContactPerDay: number;
  quietHoursEnabled: boolean;
  quietStartMinutes: number;
  quietEndMinutes: number;
}

export interface SendPolicyStatus extends SendPolicy {
  defaults: SendPolicy;
  queued: number;
  oldestQueuedAt: string | null;
  sentLastMinute: number;
  sentLastHour: number;
  sentToday: number;
  failedToday: number;
  blockedToday: number;
  optOutCount: number;
  hold: string;
  holdUntil: string | null;
  lastSentAt: string | null;
  quietHoursActive: boolean;
}

export interface OptOut {
  id: number;
  phoneNumber: string;
  contactType: string;
  contactName: string;
  source: string;
  note: string;
  createdAt: string;
}

/**
 * The outbound throttle: how fast the system is allowed to send on WhatsApp.
 *
 * This exists because WAHA drives an unofficial WhatsApp client. The account
 * gets banned for looking automated — bursts, machine-even spacing, messaging
 * at 03:00, and above all messaging people who then block or report — none of
 * which is visible from any other screen. So the panel shows the live queue
 * next to the limits: a manager who cannot tell whether messages are merely
 * held will assume the system is broken and raise every number, which is the
 * one change that actually costs the account.
 */
@Component({
  selector: 'app-batas-kirim',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './batas-kirim.component.html',
  styleUrl: './batas-kirim.component.css',
})
export class BatasKirimComponent implements OnInit, OnDestroy {
  private api = inject(AttendanceService);

  status = signal<SendPolicyStatus | null>(null);
  optOuts = signal<OptOut[]>([]);
  /** Kept apart from `error`: a failed list read must not read as "nobody
   *  has unsubscribed", and must not hide a save error either. */
  optOutsError = signal('');
  loading = signal(true);
  saving = signal(false);
  saved = signal(false);
  error = signal('');
  expanded = signal(false);

  /** Editable copy; the server's answer replaces it after every save. */
  draft: SendPolicy | null = null;
  newOptOutPhone = '';

  /** Poll so a hold clearing (or a queue draining) is visible without a reload. */
  private poll?: ReturnType<typeof setInterval>;

  ngOnInit() {
    this.load();
    this.loadOptOuts();
    this.poll = setInterval(() => this.refreshStatus(), 20000);
  }

  ngOnDestroy() {
    if (this.poll) clearInterval(this.poll);
  }

  load() {
    this.loading.set(true);
    this.api.getSendPolicy().subscribe({
      next: (r: any) => {
        this.apply(r?.data);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.error.set('Batas pengiriman tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
      },
    });
  }

  /** Status-only refresh: must not clobber numbers the manager is editing. */
  private refreshStatus() {
    if (this.saving()) return;
    this.api.getSendPolicy().subscribe({
      next: (r: any) => {
        const d: SendPolicyStatus = r?.data;
        if (d) this.status.set(d);
      },
      error: () => {},
    });
  }

  private apply(d: SendPolicyStatus | undefined) {
    if (!d) return;
    this.status.set(d);
    this.draft = {
      paused: d.paused,
      maxPerMinute: d.maxPerMinute,
      maxPerHour: d.maxPerHour,
      maxPerDay: d.maxPerDay,
      minGapSeconds: d.minGapSeconds,
      jitterSeconds: d.jitterSeconds,
      maxPerContactPerDay: d.maxPerContactPerDay,
      quietHoursEnabled: d.quietHoursEnabled,
      quietStartMinutes: d.quietStartMinutes,
      quietEndMinutes: d.quietEndMinutes,
    };
  }

  /** The status after a pause save, with the draft left as the manager has it. */
  private applyPause(d: SendPolicyStatus | undefined) {
    if (!d) return;
    this.status.set(d);
    if (this.draft) this.draft = { ...this.draft, paused: d.paused };
    else this.apply(d);
  }

  loadOptOuts() {
    this.api.listOptOuts().subscribe({
      next: (r: any) => {
        this.optOuts.set(r?.data ?? []);
        this.optOutsError.set('');
      },
      error: () => this.optOutsError.set('Daftar berhenti berlangganan tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  toggleExpanded() {
    this.expanded.update(v => !v);
  }

  /**
   * Pause is saved on the spot: during an incident nobody wants to hunt for
   * Save. `box` is the switch itself: the browser flips it on click, and a
   * failed save changes nothing Angular is bound to, so it is put back here.
   */
  togglePause(box?: HTMLInputElement) {
    const s = this.status();
    if (!s) return;
    this.persist({ paused: !s.paused }, box);
  }

  save() {
    if (!this.draft) return;
    this.persist({ ...this.draft });
  }

  restoreDefaults() {
    const d = this.status()?.defaults;
    if (!d || !this.draft) return;
    this.draft = { ...this.draft, ...d, paused: this.draft.paused };
  }

  private persist(patch: Partial<SendPolicy>, box?: HTMLInputElement) {
    const pauseOnly = Object.keys(patch).length === 1 && 'paused' in patch;
    this.saving.set(true);
    this.error.set('');
    this.api.updateSendPolicy(patch).subscribe({
      next: () => {
        this.saving.set(false);
        this.saved.set(true);
        setTimeout(() => this.saved.set(false), 2500);
        // Re-read rather than trusting the patch: the server owns validation
        // and the live counters, and only its answer reflects both.
        // The pause switch saves one field: the re-read must not discard
        // numbers the manager has typed but not saved yet.
        this.api.getSendPolicy().subscribe({
          next: (r: any) => pauseOnly ? this.applyPause(r?.data) : this.apply(r?.data),
        });
      },
      error: (e) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Batas pengiriman belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
        if (box) box.checked = !this.status()?.paused;
      },
    });
  }

  // ── Quiet hours round-trip through minutes past midnight ──────────────
  quietTime(which: 'start' | 'end'): string {
    const m = which === 'start' ? this.draft?.quietStartMinutes : this.draft?.quietEndMinutes;
    return this.minutesToHHMM(m ?? 0);
  }

  onQuietTimeChange(which: 'start' | 'end', value: string) {
    if (!this.draft) return;
    const [h, m] = (value || '00:00').split(':').map(Number);
    const total = (h || 0) * 60 + (m || 0);
    if (which === 'start') this.draft.quietStartMinutes = total;
    else this.draft.quietEndMinutes = total;
  }

  minutesToHHMM(total: number): string {
    const h = Math.floor(total / 60);
    const m = total % 60;
    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`;
  }

  /**
   * The effective throughput the current numbers allow, which is the figure a
   * manager actually reasons about. Whichever of the pacing gap and the
   * per-minute cap is tighter wins, so showing only one would mislead.
   */
  effectiveRate(): string {
    const d = this.draft;
    if (!d) return '';
    const avgGap = d.minGapSeconds + d.jitterSeconds / 2;
    const byGap = avgGap > 0 ? 60 / avgGap : Infinity;
    const perMin = Math.min(byGap, d.maxPerMinute);
    return `${perMin.toFixed(1)} pesan per menit`;
  }

  /** Plain Indonesian for a hold reason; the raw key would read as an error. */
  holdLabel(hold: string): string {
    switch (hold) {
      case 'paused': return 'Dijeda manual';
      case 'quiet_hours': return 'Jam senyap';
      case 'rate_minute': return 'Batas per menit tercapai';
      case 'rate_hour': return 'Batas per jam tercapai';
      case 'rate_day': return 'Batas harian tercapai';
      case 'min_gap': return 'Menunggu jeda antar pesan';
      case 'contact_daily_cap': return 'Batas per kontak tercapai';
      default: return hold;
    }
  }

  /**
   * When the hold lifts, rendered in the SERVER's timezone rather than the
   * browser's.
   *
   * Not a nicety: the gateway runs in WITA (UTC+8) and a Kendari office laptop
   * is often set to WIB (UTC+7), so `toLocaleTimeString` reported a quiet
   * window configured as 07:00 as ending at "06.00" — the one number on this
   * panel that has to match what the manager typed. The offset the server
   * sends in the timestamp is the authority, so read the wall clock in that
   * offset instead of converting away from it.
   */
  holdUntilText(): string {
    const at = this.status()?.holdUntil;
    if (!at) return '';
    const time = this.wallClockInOwnOffset(at);
    if (!time) return '';
    const today = this.wallClockInOwnOffset(new Date().toISOString().replace('Z', '+00:00'), at);
    return time.day === today?.day ? `sampai ${time.hhmm}` : `sampai ${time.hhmm} besok`;
  }

  /**
   * Reads an ISO timestamp as a wall clock in the offset it carries.
   *
   * Shifting by the offset and then reading the UTC parts is the trick: it
   * gives the local time at the origin without needing a timezone database in
   * the browser. offsetFrom lets a second timestamp borrow the first's offset,
   * which is how "is that today or tomorrow?" gets asked in the server's day
   * rather than the viewer's.
   */
  private wallClockInOwnOffset(iso: string, offsetFrom?: string):
    { hhmm: string; day: string } | null {
    const ms = Date.parse(iso);
    if (isNaN(ms)) return null;
    const m = (offsetFrom ?? iso).match(/([+-])(\d{2}):?(\d{2})$/);
    const offsetMinutes = m ? (m[1] === '-' ? -1 : 1) * (+m[2] * 60 + +m[3]) : 0;
    const shifted = new Date(ms + offsetMinutes * 60000);
    const hh = String(shifted.getUTCHours()).padStart(2, '0');
    const mm = String(shifted.getUTCMinutes()).padStart(2, '0');
    return { hhmm: `${hh}:${mm}`, day: shifted.toISOString().slice(0, 10) };
  }

  sourceLabel(source: string): string {
    return source === 'keyword' ? 'Balas STOP' : 'Ditambah admin';
  }

  contactLabel(o: OptOut): string {
    if (o.contactName) return o.contactName;
    return CONTACT_TYPE_LABELS[o.contactType as WhatsAppContactType] ?? o.contactType;
  }

  addOptOut() {
    const phone = this.newOptOutPhone.trim();
    if (!phone) return;
    this.saving.set(true);
    this.api.createOptOut({ phone }).subscribe({
      next: () => {
        this.saving.set(false);
        this.newOptOutPhone = '';
        this.loadOptOuts();
        this.refreshStatus();
      },
      error: (e) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Nomor belum ditambahkan. Periksa formatnya, lalu coba lagi.');
      },
    });
  }

  /** Asked first: the number asked not to be messaged, and one misclick
   *  would put it back on every automated send. */
  removeOptOut(o: OptOut) {
    if (!confirm(`Aktifkan lagi notifikasi ke ${this.contactLabel(o)} (${o.phoneNumber})?\n\n` +
      'Nomor ini pernah meminta berhenti menerima pesan.')) return;
    this.api.deleteOptOut(o.id).subscribe({
      next: () => {
        this.optOuts.set(this.optOuts().filter(x => x.id !== o.id));
        this.refreshStatus();
      },
      error: (e) => this.error.set(e?.error?.error || 'Nomor belum diaktifkan lagi. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }
}
