import { Component, OnInit, inject, signal, computed } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import {
  PublicStudentService, StudentPage, StudentPageGated, StudentPageResponse, isGated,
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

  qrUrl = computed(() => this.api.qrUrl(this.token));

  /** Indonesian writes decimals with a comma, so "6.5 jam" read wrong. */
  hours(value: number | null | undefined): string {
    return formatHours(value, this.translate.currentLang);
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
        this.error.set(e?.status === 429 ? 'too_many_attempts' : 'wrong_number');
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

  private readCache(): StudentPage | null {
    try {
      const raw = localStorage.getItem(CACHE_PREFIX + this.token);
      return raw ? (JSON.parse(raw) as StudentPage) : null;
    } catch {
      return null;
    }
  }
}
