import { Component, OnInit, inject, signal, computed } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import {
  PublicStudentService, StudentPage, StudentPageGated, StudentPageResponse,
  StudentPageSession, isGated,
} from './public-student.service';
import { formatHours } from '../../core/utils/format-hours';

const CACHE_PREFIX = 'hdy_student_page_';

/**
 * The student's own page: QR first, then quota, next lesson and history.
 *
 * Public — no auth, no dashboard shell. The only substitute for live data is
 * this student's own previously-fetched payload, clearly labelled; there is no
 * mock fallback, because fabricated quota numbers would be worse than an error.
 */
@Component({
  selector: 'app-student-page',
  standalone: true,
  imports: [CommonModule, FormsModule, TranslateModule],
  templateUrl: './student-page.component.html',
  styleUrl: './student-page.component.css',
})
export class StudentPageComponent implements OnInit {
  private route = inject(ActivatedRoute);
  private api = inject(PublicStudentService);
  private translate = inject(TranslateService);

  token = '';
  page = signal<StudentPage | null>(null);
  gated = signal<StudentPageGated | null>(null);
  error = signal('');
  loading = signal(true);
  /** True when page() came from localStorage because the network failed. */
  stale = signal(false);
  last4 = '';
  unlocking = signal(false);

  /** In-flight guard: opening a session twice would be two real records. */
  starting = signal(false);
  /** Which session's rating form is open, and its current values. */
  ratingFor = signal<number | null>(null);
  rating = 0;
  ratingComment = '';
  submittingRating = signal(false);
  ratingError = signal('');

  qrUrl = computed(() => this.api.qrUrl(this.token));

  /** The 1-5 scale, for the star row. */
  readonly stars = [1, 2, 3, 4, 5];

  fileUrl(fileId: number): string {
    return this.api.materialFileUrl(this.token, fileId);
  }

  /** Sessions the student could still rate — finished, and not yet rated. */
  canRate(s: StudentPageSession): boolean {
    return !!s.check_out_time && !s.feedback;
  }

  openRating(sessionId: number) {
    this.ratingFor.set(sessionId);
    this.rating = 0;
    this.ratingComment = '';
    this.ratingError.set('');
  }

  closeRating() {
    this.ratingFor.set(null);
  }

  submitRating(sessionId: number) {
    if (this.rating < 1 || this.submittingRating()) return;
    this.submittingRating.set(true);
    this.ratingError.set('');
    this.api.submitFeedback(this.token, sessionId, this.rating, this.ratingComment.trim()).subscribe({
      next: (p) => {
        this.submittingRating.set(false);
        this.ratingFor.set(null);
        this.applyPage(p);
      },
      error: (e) => {
        this.submittingRating.set(false);
        if (e?.status === 401) {
          // The 12-hour unlock ran out while the form was open. Retrying can
          // only fail again: reload, which brings the gate back.
          this.ratingFor.set(null);
          this.load();
          return;
        }
        if (e?.status === 409) {
          // Already rated, most likely from another tab or a double submit.
          // Reload, so the history shows that rating and the form stops
          // offering a send that can only be refused again.
          this.ratingError.set('already_rated');
          this.load();
          return;
        }
        this.ratingError.set('rating_failed');
      },
    });
  }

  /**
   * Opens the student's own session. The server re-checks everything; the
   * button state only avoids offering an action that is known to fail.
   */
  startSession() {
    if (this.starting()) return;
    this.starting.set(true);
    this.error.set('');
    this.api.startSession(this.token).subscribe({
      next: (p) => {
        this.starting.set(false);
        this.applyPage(p);
      },
      error: (e) => {
        this.starting.set(false);
        if (e?.status === 401) {
          // The unlock expired: reload, which shows the gate.
          this.load();
          return;
        }
        // The server's message is specific and actionable ("instruktur sedang
        // mengajar murid lain"), so show it rather than a generic string.
        this.error.set(e?.error?.error || 'start_failed');
      },
    });
  }

  /** Indonesian writes decimals with a comma, so "6.5 jam" read wrong. */
  hours(value: number | null | undefined): string {
    return formatHours(value, this.translate.currentLang);
  }

  /**
   * The word after the number: "jam" or "pertemuan", translated.
   *
   * Driving students are billed by the clock and class students by the
   * session, so a single hardcoded "jam" was wrong for everyone in the second
   * group. Defaults to hours when the field is absent, which is what a page
   * cached before the unit existed already meant.
   */
  quotaUnitKey(): string {
    return this.page()?.quota_unit === 'pertemuan'
      ? 'STUDENT_PAGE.MEETINGS_UNIT'
      : 'STUDENT_PAGE.HOURS';
  }

  quotaUnitLabel(): string {
    return this.translate.instant(this.quotaUnitKey());
  }

  ngOnInit() {
    this.token = this.route.snapshot.paramMap.get('token') ?? '';
    this.load();
  }

  load() {
    this.loading.set(true);
    this.error.set('');
    this.api.load(this.token).subscribe({
      next: (r: StudentPageResponse) => {
        this.loading.set(false);
        if (isGated(r)) {
          this.gated.set(r);
          this.page.set(null);
        } else {
          this.gated.set(null);
          this.applyPage(r);
        }
      },
      error: (e) => {
        this.loading.set(false);
        // A dead or rotated link is not a connectivity problem. Telling a
        // student to check their connection when their link is simply invalid
        // sends them to fiddle with wifi instead of asking the office for a
        // new link. Only fall back to the cache when the server was actually
        // unreachable — a 404 means this page no longer exists.
        if (e?.status === 404) {
          this.page.set(null);
          // The office retires a link when it has leaked, so what this
          // device kept of it (name, QR, quota) must go with it.
          this.dropCache();
          this.error.set('not_found');
          return;
        }
        const cached = this.readCache();
        if (cached) {
          this.page.set(cached);
          this.stale.set(true);
        } else {
          this.error.set('load_failed');
        }
      },
    });
  }

  unlock() {
    this.unlocking.set(true);
    this.error.set('');
    this.api.unlock(this.token, this.last4.trim()).subscribe({
      next: (p) => {
        this.unlocking.set(false);
        this.gated.set(null);
        this.applyPage(p);
      },
      error: (e) => {
        this.unlocking.set(false);
        // Only a 401 (or a 400 for a malformed entry) means the digits were
        // wrong. Everything else used to say so too, and a student with the
        // right number kept re-typing it against a retired link or an outage.
        switch (e?.status) {
          case 429:
            this.error.set('too_many_attempts');
            break;
          case 400:
          case 401:
            this.error.set('wrong_number');
            break;
          case 404:
            this.gated.set(null);
            this.dropCache();
            this.error.set('not_found');
            break;
          default:
            this.error.set('unlock_failed');
        }
      },
    });
  }

  private applyPage(p: StudentPage) {
    this.page.set(p);
    this.stale.set(false);
    try {
      localStorage.setItem(CACHE_PREFIX + this.token, JSON.stringify(p));
    } catch {
      // Private browsing or blocked storage: the page still works online.
    }
  }

  private dropCache() {
    try {
      localStorage.removeItem(CACHE_PREFIX + this.token);
    } catch {
      // Blocked storage holds nothing to drop.
    }
  }

  private readCache(): StudentPage | null {
    try {
      const raw = localStorage.getItem(CACHE_PREFIX + this.token);
      return raw ? (JSON.parse(raw) as StudentPage) : null;
    } catch {
      return null;
    }
  }
}
