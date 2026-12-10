import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { AttendanceService } from '../../../core/services/attendance.service';

export type AIConfigSource = 'db' | 'env' | 'default' | 'unset';

export interface AIConfigView {
  chatEnabled: boolean;
  baseUrl: string;
  model: string;
  persona: string;
  contactInfo: string;
  apiKeySet: boolean;
  /** Whether it will actually answer — the switch alone is not enough. */
  ready: boolean;
  defaultBaseUrl: string;
  defaultModel: string;
  defaultPersona: string;
  defaultContactInfo: string;
  source: Record<string, AIConfigSource>;
}

export interface AITestResult {
  question: string;
  reply: string;
  citations: string[];
  grounded: boolean;
}

/**
 * Settings for Yani, the assistant that answers inbound WhatsApp messages.
 *
 * Sits with the notification templates rather than on the WhatsApp screen
 * because the persona is copy: the voice that greets a new student and the
 * voice that answers their question should be edited in the same place, or
 * they drift into two different assistants.
 *
 * The API key is write-only. The form is never sent the current key, so a
 * blank box means "leave unchanged" — otherwise editing the persona would
 * silently delete the key every time.
 */
@Component({
  selector: 'app-asisten-ai',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './asisten-ai.component.html',
  styleUrl: './asisten-ai.component.css',
})
export class AsistenAiComponent implements OnInit {
  private api = inject(AttendanceService);

  cfg = signal<AIConfigView | null>(null);
  loading = signal(true);
  saving = signal(false);
  saved = signal(false);
  error = signal('');
  expanded = signal(false);

  testing = signal(false);
  testResult = signal<AITestResult | null>(null);
  testError = signal('');
  testQuestion = '';

  draftBaseUrl = '';
  draftModel = '';
  draftPersona = '';
  draftContact = '';
  /** Always starts blank; a blank save leaves the stored key alone. */
  draftApiKey = '';

  ngOnInit() {
    this.load();
  }

  load() {
    this.loading.set(true);
    this.api.getAIConfig().subscribe({
      next: (r: any) => {
        this.apply(r?.data);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.error.set('Pengaturan asisten AI tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
      },
    });
  }

  private apply(d: AIConfigView | undefined) {
    if (!d) return;
    this.cfg.set(d);
    // Blank means environment or default: do not pin the live URL on save.
    this.draftBaseUrl = d.source?.['baseUrl'] === 'db' ? d.baseUrl : '';
    this.draftModel = d.model;
    this.draftPersona = d.persona;
    this.draftContact = d.contactInfo;
    this.draftApiKey = '';
  }

  normalizeBaseUrl(s: string): string {
    return s.trim().replace(/\/+$/, '');
  }

  private storedBaseUrl(): string {
    const c = this.cfg();
    return c?.source?.['baseUrl'] === 'db' ? this.normalizeBaseUrl(c.baseUrl) : '';
  }

  baseUrlPayload(): { baseUrl?: string } {
    const draft = this.normalizeBaseUrl(this.draftBaseUrl);
    return draft === this.storedBaseUrl() ? {} : { baseUrl: draft };
  }

  needsNewKey(): boolean {
    const draft = this.normalizeBaseUrl(this.draftBaseUrl);
    return draft !== '' && draft !== this.storedBaseUrl() && this.draftApiKey.trim() === '';
  }

  host(url: string): string {
    try {
      return new URL(url).host;
    } catch {
      return url;
    }
  }

  toggleExpanded() {
    this.expanded.update(v => !v);
  }

  /**
   * The switch is saved on the spot. Turning the assistant OFF is what a
   * manager does when it has said something wrong, and that must not be
   * waiting behind a Save button.
   *
   * `box` is the switch itself: the browser flips it on click, and a failed
   * save changes nothing Angular is bound to, so it is put back here. A
   * successful one updates the status only, leaving any persona or contact
   * edit in progress where it is.
   */
  toggleEnabled(box?: HTMLInputElement) {
    const c = this.cfg();
    if (!c) return;
    this.persist({ chatEnabled: !c.chatEnabled }, box);
  }

  save() {
    this.persist({
      ...this.baseUrlPayload(),
      model: this.draftModel,
      persona: this.draftPersona,
      contactInfo: this.draftContact,
      // Only sent when the box has something in it.
      ...(this.draftApiKey.trim() ? { apiKey: this.draftApiKey.trim() } : {}),
    });
  }

  restoreDefaultPersona() {
    const c = this.cfg();
    if (c) this.draftPersona = c.defaultPersona;
  }

  /** Clears the stored row entirely, including the key. Asked first: the key
   *  is write-only, so whoever clicks this needs it at hand to undo it. */
  resetAll() {
    if (!confirm('Kembalikan semua pengaturan asisten ke bawaan?\n\n' +
      'Kunci API, persona, nomor kantor, model, dan alamat API yang tersimpan akan dihapus. ' +
      'Jika environment tidak menyediakan kunci API, Yani berhenti membalas sampai kunci API diisi lagi.')) return;
    this.saving.set(true);
    this.error.set('');
    this.api.resetAIConfig().subscribe({
      next: (r: any) => {
        this.saving.set(false);
        this.apply(r?.data);
        this.flashSaved();
      },
      error: (e) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Pengaturan belum dikembalikan ke bawaan. Coba lagi.');
      },
    });
  }

  private persist(patch: Record<string, unknown>, box?: HTMLInputElement) {
    if (this.saving()) return;
    const switchOnly = Object.keys(patch).length === 1 && 'chatEnabled' in patch;
    this.saving.set(true);
    this.error.set('');
    this.api.updateAIConfig(patch).subscribe({
      next: (r: any) => {
        this.saving.set(false);
        // The server's answer is the truth: it validates, resolves env
        // fallbacks and decides whether the assistant is actually ready.
        if (switchOnly && r?.data) this.cfg.set(r.data);
        else this.apply(r?.data);
        this.flashSaved();
      },
      error: (e) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Pengaturan asisten belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
        if (box) box.checked = !!this.cfg()?.chatEnabled;
      },
    });
  }

  private flashSaved() {
    this.saved.set(true);
    setTimeout(() => this.saved.set(false), 2500);
  }

  /** Ask the assistant something here, rather than finding out via a student. */
  runTest() {
    this.testing.set(true);
    this.testError.set('');
    this.testResult.set(null);
    this.api.testAIConfig(this.testQuestion.trim()).subscribe({
      next: (r: any) => {
        this.testing.set(false);
        this.testResult.set(r?.data ?? null);
      },
      error: (e) => {
        this.testing.set(false);
        this.testError.set(e?.error?.error || 'Uji coba tidak berhasil. Periksa pengaturan di atas, lalu coba lagi.');
      },
    });
  }

  /** Where a live value came from, since "stored wins" hides it otherwise. */
  sourceLabel(field: string): string {
    switch (this.cfg()?.source?.[field]) {
      case 'db': return 'diatur di sini';
      case 'env': return 'dari environment';
      case 'default': return 'bawaan';
      default: return 'belum diatur';
    }
  }

  statusPill(): { text: string; cls: string } {
    const c = this.cfg();
    if (!c) return { text: '—', cls: 'is-muted' };
    if (!c.apiKeySet) return { text: 'Kunci API belum diatur', cls: 'is-danger' };
    if (!c.chatEnabled) return { text: 'Nonaktif', cls: 'is-muted' };
    return { text: 'Aktif — membalas otomatis', cls: 'is-ok' };
  }
}
