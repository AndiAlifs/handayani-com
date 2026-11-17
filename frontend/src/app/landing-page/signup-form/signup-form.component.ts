import {
  Component,
  ElementRef,
  ViewChild,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { HttpErrorResponse } from '@angular/common/http';
import { map } from 'rxjs/operators';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { IconComponent } from '../../shared/components/icon/icon.component';
import { LandingCatalogService } from '../landing-catalog.service';
import {
  cleanLeadName,
  displayLeadPhone,
  leadNameError,
  leadPhoneError,
} from './lead-signup';

interface CourseGroup {
  category: string;
  label: string;
  courses: Course[];
}

/**
 * The landing page's sign-up form: name, WhatsApp number, and the course the
 * visitor is interested in.
 *
 * Sending it creates a lead in CRM Siswa and, when a manager has turned on
 * "Sapaan Calon Murid" in Notifikasi, has Yani greet them on WhatsApp. Staff
 * follow up from CRM. The success message only promises the greeting when
 * the gateway says one was actually queued.
 *
 * The two office WhatsApp numbers stay beside the form for visitors who would
 * rather chat straight away.
 */
@Component({
  selector: 'app-signup-form',
  standalone: true,
  imports: [FormsModule, TranslateModule, IconComponent],
  templateUrl: './signup-form.component.html',
  styleUrl: './signup-form.component.css',
})
export class SignupFormComponent {
  private api = inject(ApiService);
  private catalog = inject(LandingCatalogService);
  private translate = inject(TranslateService);
  /** Where a pricing card's button scrolls to: the form half, which is the
   *  card's top on desktop and below the pitch on a phone. Carries the
   *  scroll-margin that clears the fixed navbar. */
  @ViewChild('panel') private panel?: ElementRef<HTMLElement>;
  @ViewChild('nameInput') private nameInput?: ElementRef<HTMLInputElement>;
  @ViewChild('phoneInput') private phoneInput?: ElementRef<HTMLInputElement>;

  name = '';
  whatsapp = '';
  /** 0 = "not sure yet". */
  courseId = 0;
  /** Honeypot, hidden from people. */
  website = '';

  /** Set on the first submit, so errors show once the visitor has tried
   *  rather than while they are still typing their first name. */
  attempted = signal(false);
  sending = signal(false);
  error = signal('');
  done = signal<{ name: string; phone: string; messageQueued: boolean } | null>(null);

  constructor() {
    // A pricing card's "Daftar Sekarang": fill in that course and bring the
    // form into view with the cursor in the first empty field.
    effect(() => {
      const choice = this.catalog.chosenCourse();
      if (!choice) return;
      untracked(() => this.openFor(choice.id));
    }, { allowSignalWrites: true });
  }

  private openFor(courseId: number): void {
    this.courseId = courseId;
    this.done.set(null);
    this.error.set('');
    const reduceMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    this.panel?.nativeElement.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'start' });
    // After the next render: the form may only just have replaced the
    // success message. preventScroll so the focus does not cut the smooth
    // scroll short.
    setTimeout(() => this.nameInput?.nativeElement.focus({ preventScroll: true }));
  }

  private english = toSignal(
    this.translate.onLangChange.pipe(map(e => e.lang === 'en')),
    { initialValue: this.translate.currentLang === 'en' },
  );

  /**
   * The course picker's groups: the same categories, order and names as the
   * pricing tabs above it. Computed, so it is rebuilt when the catalogue or
   * the language changes rather than on every change-detection pass.
   *
   * Empty while the catalogue is the bundled sample: only "not sure yet" is
   * offered, so no sample course id can reach a real lead.
   */
  courseGroups = computed<CourseGroup[]>(() => {
    if (!this.catalog.coursesLive()) return [];
    const english = this.english();
    return this.catalog.visibleCategories().map(category => ({
      category,
      label: this.catalog.categoryName(category, english),
      courses: this.catalog.coursesIn(category),
    }));
  });

  courseOption(course: Course): string {
    return course.duration ? `${course.specifics} · ${course.duration}` : course.specifics;
  }

  nameError(): string {
    return this.attempted() ? leadNameError(this.name) : '';
  }

  phoneError(): string {
    return this.attempted() ? leadPhoneError(this.whatsapp) : '';
  }

  submit(): void {
    if (this.sending()) return;
    this.attempted.set(true);
    this.error.set('');
    // Straight to the first field that needs fixing.
    if (leadNameError(this.name)) {
      this.nameInput?.nativeElement.focus();
      return;
    }
    if (leadPhoneError(this.whatsapp)) {
      this.phoneInput?.nativeElement.focus();
      return;
    }

    const name = cleanLeadName(this.name);
    this.sending.set(true);
    this.api.submitLeadSignup({
      name,
      whatsapp: this.whatsapp,
      // Belt and braces with courseGroups: never a sample id.
      courseId: this.catalog.coursesLive() ? Number(this.courseId) || 0 : 0,
      website: this.website,
    }).subscribe({
      next: res => {
        this.sending.set(false);
        this.done.set({ name, phone: displayLeadPhone(this.whatsapp), messageQueued: !!res?.messageQueued });
      },
      error: (e: HttpErrorResponse) => {
        this.sending.set(false);
        this.error.set(this.errorText(e));
      },
    });
  }

  private errorText(e: HttpErrorResponse): string {
    if (e.status === 429) return this.translate.instant('SIGNUP.ERROR_RATE');
    if (e.status === 0) return this.translate.instant('SIGNUP.ERROR_NETWORK');
    // The gateway's own message names the field; it applies the same rules
    // as this form, so this is rare (a course removed since the page loaded).
    return e.error?.error || this.translate.instant('SIGNUP.ERROR_GENERIC');
  }

  /** "Daftarkan orang lain": a clean form, the course choice kept. */
  again(): void {
    this.name = '';
    this.whatsapp = '';
    this.attempted.set(false);
    this.done.set(null);
    setTimeout(() => this.nameInput?.nativeElement.focus());
  }
}
