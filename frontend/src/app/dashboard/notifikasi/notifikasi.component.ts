import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { AttendanceService } from '../../core/services/attendance.service';
import { BatasKirimComponent } from './batas-kirim/batas-kirim.component';
import { AsistenAiComponent } from './asisten-ai/asisten-ai.component';

export interface NotificationSetting {
  type: string;
  label: string;
  description: string;
  /** 'lead' is a website sign-up: a CRM prospect, not yet a student. */
  audience: 'student' | 'instructor' | 'lead';
  trigger: 'event' | 'schedule';
  placeholders: string[];
  usesLeadTime: boolean;
  defaultLeadMinutes: number;
  sendsQr: boolean;
  defaultTemplate: string;
  enabled: boolean;
  templateText: string;
  leadTimeMinutes: number;
}

/**
 * Manager screen for every WhatsApp message the system can send.
 *
 * The catalogue is server-side: this screen renders what the gateway says it
 * knows how to send, so a type cannot appear here without a sender behind it.
 * Audience is fixed per type and shown as a badge rather than a dropdown —
 * retargeting a template written with {murid} at instructors would produce
 * nonsense, and the placeholder list is tailored to the audience.
 *
 * Everything ships disabled. A manager turns each one on deliberately, so
 * installing this never starts messaging real people.
 */
@Component({
  selector: 'app-notifikasi',
  standalone: true,
  imports: [CommonModule, FormsModule, BatasKirimComponent, AsistenAiComponent],
  templateUrl: './notifikasi.component.html',
  styleUrl: './notifikasi.component.css',
})
export class NotifikasiComponent implements OnInit {
  private api = inject(AttendanceService);

  items = signal<NotificationSetting[]>([]);
  loading = signal(true);
  error = signal('');
  /** Type currently open in the editor; only one at a time. */
  editing = signal<string | null>(null);
  /** Per-row saving state, so one save does not disable every switch. */
  saving = signal<string | null>(null);
  savedType = signal<string | null>(null);

  draftTemplate = '';
  draftLead = 0;

  ngOnInit() {
    this.load();
  }

  load() {
    this.loading.set(true);
    this.api.listNotifications().subscribe({
      next: (r: any) => {
        this.items.set(r?.data ?? []);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.error.set('Daftar notifikasi tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
      },
    });
  }

  audienceLabel(a: string): string {
    switch (a) {
      case 'instructor': return 'Instruktur';
      case 'lead': return 'Calon murid';
      default: return 'Murid';
    }
  }

  triggerLabel(t: string): string {
    return t === 'schedule' ? 'Terjadwal' : 'Otomatis saat kejadian';
  }

  /**
   * The lead-time field means different things per kind, so it is labelled per
   * kind rather than generically: minutes before a lesson, an hours threshold
   * for the quota warning, and a time of day for the daily schedule.
   */
  leadLabel(item: NotificationSetting): string {
    switch (item.type) {
      case 'quota_low': return 'Ambang sisa kuota (jam)';
      case 'daily_schedule': return 'Jam kirim';
      default: return 'Kirim berapa menit sebelumnya';
    }
  }

  /** daily_schedule stores minutes past midnight; show it as HH:MM. */
  leadDisplay(item: NotificationSetting): string {
    if (item.type !== 'daily_schedule') return String(item.leadTimeMinutes);
    const h = Math.floor(item.leadTimeMinutes / 60);
    const m = item.leadTimeMinutes % 60;
    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`;
  }

  leadSuffix(item: NotificationSetting): string {
    switch (item.type) {
      case 'quota_low': return 'jam';
      case 'daily_schedule': return '';
      default: return 'menit';
    }
  }

  isTimeField(item: NotificationSetting): boolean {
    return item.type === 'daily_schedule';
  }

  openEditor(item: NotificationSetting) {
    this.editing.set(item.type);
    this.draftTemplate = item.templateText;
    this.draftLead = item.leadTimeMinutes;
    this.error.set('');
  }

  closeEditor() {
    this.editing.set(null);
  }

  /** The time input round-trips through minutes-past-midnight. */
  onTimeChange(value: string) {
    const [h, m] = (value || '00:00').split(':').map(Number);
    this.draftLead = (h || 0) * 60 + (m || 0);
  }

  timeValue(): string {
    const h = Math.floor(this.draftLead / 60);
    const m = this.draftLead % 60;
    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`;
  }

  /** Toggling is saved immediately — a switch that needs a separate Save is a
   *  switch people leave in the wrong position. */
  /**
   * `box` is the switch itself. The browser flips it on click, and
   * [checked] only re-renders when item.enabled changes — so a click that is
   * refused or a save that fails left the switch showing a state the server
   * never stored. It is put back here, as Asisten AI and Batas Kirim do.
   */
  toggle(item: NotificationSetting, box?: HTMLInputElement) {
    const restore = () => { if (box) box.checked = item.enabled; };
    if (this.saving()) {
      restore();
      return;
    }
    this.persist(item, { enabled: !item.enabled }, undefined, restore);
  }

  saveDraft(item: NotificationSetting) {
    this.persist(item, {
      templateText: this.draftTemplate,
      leadTimeMinutes: item.usesLeadTime ? this.draftLead : undefined,
    }, () => this.editing.set(null));
  }

  /** Restores the shipped wording; the server treats a blank save as "reset". */
  resetTemplate(item: NotificationSetting) {
    this.draftTemplate = item.defaultTemplate;
  }

  insertPlaceholder(token: string) {
    this.draftTemplate = (this.draftTemplate ?? '') + token;
  }

  private persist(
    item: NotificationSetting,
    patch: { enabled?: boolean; templateText?: string; leadTimeMinutes?: number },
    done?: () => void,
    failed?: () => void,
  ) {
    if (this.saving()) return;
    this.saving.set(item.type);
    this.error.set('');
    this.api.updateNotification(item.type, patch).subscribe({
      next: (r: any) => {
        this.saving.set(null);
        // Replace just this row from the server's answer, so the displayed
        // state is what was actually stored rather than what was typed.
        const updated: NotificationSetting = r?.data;
        if (updated) {
          this.items.set(this.items().map(x => (x.type === updated.type ? updated : x)));
        }
        this.savedType.set(item.type);
        setTimeout(() => this.savedType.set(null), 2500);
        done?.();
      },
      error: (e) => {
        this.saving.set(null);
        this.error.set(e?.error?.error || 'Perubahan notifikasi belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
        failed?.();
      },
    });
  }
}
