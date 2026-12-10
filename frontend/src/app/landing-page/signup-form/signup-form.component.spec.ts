import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { Subject, of, throwError } from 'rxjs';
import { SignupFormComponent } from './signup-form.component';
import { LandingCatalogService } from '../landing-catalog.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory } from '../../core/models/course-category.model';
import { LeadSignupResult } from '../../core/models/student-crm.model';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

function cat(over: Partial<CourseCategory>): CourseCategory {
  return {
    id: 1, name: 'Mengemudi', nameEn: 'Driving', icon: 'car', tagline: '', taglineEn: '', imageName: '',
    quotaUnit: 'jam', hoursPerMeeting: 1, sortOrder: 1, isActive: true, ...over,
  };
}

function course(over: Partial<Course>): Course {
  return {
    id: 1, category: 'Mengemudi', programType: 'Reguler', specifics: 'Manual', duration: '',
    durationValue: 10, price: 1000000, registrationFee: 0, remarks: '', imageName: '', ...over,
  };
}

describe('SignupFormComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let catalog: LandingCatalogService;
  let translate: TranslateService;
  let fixture: ComponentFixture<SignupFormComponent>;
  let cmp: SignupFormComponent;

  const LIVE = {
    live: true,
    courses: [
      course({ id: 11, specifics: 'Manual', duration: '10 Pertemuan (10 Jam)' }),
      course({ id: 12, specifics: 'Matic' }),
      course({ id: 21, category: 'Menjahit', specifics: 'Dasar' }),
    ],
  };
  const CATS = [cat({}), cat({ id: 2, name: 'Menjahit', nameEn: 'Sewing', icon: 'scissors', sortOrder: 2 })];

  function setup(catalogue: { live: boolean; courses: Course[] } = LIVE) {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['getCourseCategories', 'getCoursesForLanding', 'getMechanisms', 'submitLeadSignup']);
    api.getCourseCategories.and.returnValue(of(CATS));
    api.getCoursesForLanding.and.returnValue(of(catalogue));
    api.getMechanisms.and.returnValue(of([]));
    TestBed.configureTestingModule({
      imports: [SignupFormComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [LandingCatalogService, { provide: ApiService, useValue: api }],
    });
    catalog = TestBed.inject(LandingCatalogService);
    translate = TestBed.inject(TranslateService);
  }

  function create() {
    fixture = TestBed.createComponent(SignupFormComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  }

  const el = (): HTMLElement => fixture.nativeElement;
  const fill = (name: string, whatsapp: string) => { cmp.name = name; cmp.whatsapp = whatsapp; };

  describe('course picker', () => {
    it('offers the live catalogue grouped like the pricing tabs', () => {
      setup();
      create();
      expect(cmp.courseGroups().map(g => [g.category, g.label, g.courses.map(c => c.id)])).toEqual([
        ['Mengemudi', 'Mengemudi', [11, 12]],
        ['Menjahit', 'Menjahit', [21]],
      ]);
      const groups = el().querySelectorAll('optgroup');
      expect(groups.length).toBe(2);
      expect(groups[0].getAttribute('label')).toBe('Mengemudi');
      expect(el().querySelectorAll('option').length).toBe(4); // "not sure" + 3 courses
    });

    it('relabels the groups when the language switches to English', () => {
      setup();
      create();
      translate.use('en');
      expect(cmp.courseGroups().map(g => g.label)).toEqual(['Driving', 'Sewing']);
    });

    it('starts in English when that is already the language', () => {
      setup();
      translate.use('en');
      create();
      expect(cmp.courseGroups()[0].label).toBe('Driving');
    });

    // With the gateway down the catalogue is the bundled sample, whose ids
    // belong to unrelated real courses: only "not sure yet" is offered.
    it('offers only "not sure yet" while the catalogue is the bundled sample', () => {
      setup({ ...LIVE, live: false });
      create();
      expect(cmp.courseGroups()).toEqual([]);
      expect(el().querySelectorAll('option').length).toBe(1);
    });

    it('labels a course with its duration when it has one', () => {
      setup();
      create();
      expect(cmp.courseOption(LIVE.courses[0])).toBe('Manual · 10 Pertemuan (10 Jam)');
      expect(cmp.courseOption(LIVE.courses[1])).toBe('Matic');
    });
  });

  describe('validation', () => {
    beforeEach(() => {
      setup();
      create();
    });

    it('shows no errors before the first attempt', () => {
      fill('', '');
      expect(cmp.nameError()).toBe('');
      expect(cmp.phoneError()).toBe('');
    });

    it('stops at a bad name and focuses the name field', () => {
      const focus = spyOn(el().querySelector<HTMLInputElement>('#signup-name')!, 'focus');
      fill('', '0812 3456 7890');
      cmp.submit();
      fixture.detectChanges();
      expect(cmp.attempted()).toBeTrue();
      expect(cmp.nameError()).toBe('SIGNUP.ERR_NAME_REQUIRED');
      expect(focus).toHaveBeenCalled();
      expect(api.submitLeadSignup).not.toHaveBeenCalled();
      expect(el().querySelector('#signup-name-error')?.textContent).toContain('SIGNUP.ERR_NAME_REQUIRED');
    });

    it('stops at a bad number and focuses the phone field', () => {
      const focus = spyOn(el().querySelector<HTMLInputElement>('#signup-phone')!, 'focus');
      fill('Budi Santoso', '0401 312');
      cmp.submit();
      fixture.detectChanges();
      expect(cmp.phoneError()).toBe('SIGNUP.ERR_PHONE_INVALID');
      expect(focus).toHaveBeenCalled();
      expect(api.submitLeadSignup).not.toHaveBeenCalled();
      expect(el().querySelector('#signup-phone-error')).not.toBeNull();
    });
  });

  it('validates without a rendered form (no inputs to focus)', () => {
    setup();
    fixture = TestBed.createComponent(SignupFormComponent);
    cmp = fixture.componentInstance;
    fill('', '');
    expect(() => cmp.submit()).not.toThrow();
    fill('Budi', 'x');
    expect(() => cmp.submit()).not.toThrow();
    expect(api.submitLeadSignup).not.toHaveBeenCalled();
  });

  describe('sending', () => {
    beforeEach(() => {
      setup();
      create();
    });

    it('posts the cleaned lead with the chosen course and shows the queued greeting', () => {
      api.submitLeadSignup.and.returnValue(of({ ok: true, messageQueued: true }));
      fill('  Budi   Santoso ', '0812-3456-7890');
      cmp.courseId = 12;
      cmp.website = '';
      cmp.submit();
      fixture.detectChanges();
      expect(api.submitLeadSignup).toHaveBeenCalledOnceWith({
        name: 'Budi Santoso', whatsapp: '0812-3456-7890', courseId: 12, website: '',
      });
      expect(cmp.sending()).toBeFalse();
      expect(cmp.done()).toEqual({ name: 'Budi Santoso', phone: '0812 3456 7890', messageQueued: true });
      expect(el().querySelector('.signup-done')?.textContent).toContain('SIGNUP.DONE_QUEUED');
    });

    it('only promises a greeting when the gateway queued one', () => {
      api.submitLeadSignup.and.returnValue(of(null as unknown as LeadSignupResult));
      fill('Budi', '081234567890');
      cmp.submit();
      fixture.detectChanges();
      expect(api.submitLeadSignup.calls.mostRecent().args[0].courseId).toBe(0);
      expect(cmp.done()?.messageQueued).toBeFalse();
      expect(el().querySelector('.done-text')?.textContent).toContain('SIGNUP.DONE');
      expect(el().querySelector('.done-text')?.textContent).not.toContain('QUEUED');
    });

    it('passes the honeypot through for the gateway to judge', () => {
      api.submitLeadSignup.and.returnValue(of({ ok: true, messageQueued: false }));
      fill('Budi', '081234567890');
      cmp.website = 'http://spam.example';
      cmp.submit();
      expect(api.submitLeadSignup.calls.mostRecent().args[0].website).toBe('http://spam.example');
    });

    it('ignores a second submit while the first is in flight', () => {
      const pending = new Subject<LeadSignupResult>();
      api.submitLeadSignup.and.returnValue(pending);
      fill('Budi', '081234567890');
      cmp.submit();
      fixture.detectChanges();
      expect(cmp.sending()).toBeTrue();
      expect(el().querySelector<HTMLButtonElement>('.signup-submit')!.disabled).toBeTrue();
      cmp.submit();
      expect(api.submitLeadSignup).toHaveBeenCalledTimes(1);
      pending.next({ ok: true, messageQueued: false });
      expect(cmp.sending()).toBeFalse();
    });

    const errors: Array<[string, unknown, string]> = [
      ['rate limited', { status: 429 }, 'SIGNUP.ERROR_RATE'],
      ['offline', { status: 0 }, 'SIGNUP.ERROR_NETWORK'],
      ['rejected with a reason', { status: 422, error: { error: 'Kursus tidak ditemukan.' } }, 'Kursus tidak ditemukan.'],
      ['rejected without a reason', { status: 500, error: {} }, 'SIGNUP.ERROR_GENERIC'],
      ['failed with no body', { status: 502 }, 'SIGNUP.ERROR_GENERIC'],
    ];
    for (const [label, err, shown] of errors) {
      it(`explains a failure: ${label}`, () => {
        api.submitLeadSignup.and.returnValue(throwError(() => err));
        fill('Budi', '081234567890');
        cmp.submit();
        fixture.detectChanges();
        expect(cmp.sending()).toBeFalse();
        expect(cmp.done()).toBeNull();
        expect(cmp.error()).toBe(shown);
        expect(el().querySelector('.form-error')?.textContent).toContain(shown);
      });
    }

    it('"register someone else" clears the person but keeps the course', fakeAsync(() => {
      api.submitLeadSignup.and.returnValue(of({ ok: true, messageQueued: false }));
      fill('Budi', '081234567890');
      cmp.courseId = 21;
      cmp.submit();
      fixture.detectChanges();
      el().querySelector<HTMLButtonElement>('.signup-done button')!.click();
      fixture.detectChanges();
      const focus = spyOn(el().querySelector<HTMLInputElement>('#signup-name')!, 'focus');
      tick();
      expect(cmp.name).toBe('');
      expect(cmp.whatsapp).toBe('');
      expect(cmp.attempted()).toBeFalse();
      expect(cmp.done()).toBeNull();
      expect(cmp.courseId).toBe(21);
      expect(focus).toHaveBeenCalled();
    }));
  });

  // Belt and braces with courseGroups: never a sample id into a real lead.
  it('never sends a sample course id while the catalogue is the bundled sample', () => {
    setup({ ...LIVE, live: false });
    create();
    api.submitLeadSignup.and.returnValue(of({ ok: true, messageQueued: false }));
    fill('Budi', '081234567890');
    cmp.courseId = 11;
    cmp.submit();
    expect(api.submitLeadSignup.calls.mostRecent().args[0].courseId).toBe(0);
  });

  describe('a pricing card choice', () => {
    let scroll: jasmine.Spy;

    beforeEach(() => {
      setup();
      scroll = spyOn(HTMLElement.prototype, 'scrollIntoView');
    });

    it('fills the course, scrolls smoothly to the form and focuses the name', fakeAsync(() => {
      spyOn(window, 'matchMedia').and.returnValue({ matches: false } as MediaQueryList);
      create();
      cmp.error.set('old error');
      const focus = spyOn(el().querySelector<HTMLInputElement>('#signup-name')!, 'focus');
      catalog.chooseCourse(12);
      fixture.detectChanges();
      expect(cmp.courseId).toBe(12);
      expect(cmp.error()).toBe('');
      expect(scroll).toHaveBeenCalledWith({ behavior: 'smooth', block: 'start' });
      tick();
      expect(focus).toHaveBeenCalledWith({ preventScroll: true });
    }));

    it('jumps without animation for reduced-motion visitors and replaces a success message', fakeAsync(() => {
      spyOn(window, 'matchMedia').and.returnValue({ matches: true } as MediaQueryList);
      create();
      cmp.done.set({ name: 'Ani', phone: '0812', messageQueued: false });
      catalog.chooseCourse(21);
      fixture.detectChanges();
      tick();
      expect(cmp.done()).toBeNull();
      expect(scroll).toHaveBeenCalledWith({ behavior: 'auto', block: 'start' });
    }));

    it('still works where matchMedia does not exist', fakeAsync(() => {
      const original = window.matchMedia;
      (window as any).matchMedia = undefined;
      try {
        create();
        catalog.chooseCourse(11);
        fixture.detectChanges();
        tick();
        expect(cmp.courseId).toBe(11);
        expect(scroll).toHaveBeenCalledWith({ behavior: 'smooth', block: 'start' });
      } finally {
        window.matchMedia = original;
      }
    }));

    it('copes with a choice that arrives before the form has rendered', fakeAsync(() => {
      fixture = TestBed.createComponent(SignupFormComponent);
      cmp = fixture.componentInstance;
      (cmp as any).openFor(12);
      tick();
      expect(cmp.courseId).toBe(12);
      expect(scroll).not.toHaveBeenCalled();
    }));
  });
});
