import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { CoursePricingComponent, remarksIncludeSim } from './course-pricing.component';
import { Mechanism } from '../../core/models/mechanism.model';
import { LandingCatalogService } from '../landing-catalog.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory } from '../../core/models/course-category.model';

class FakeLoader implements TranslateLoader {
  getTranslation(lang: string) {
    return of(lang === 'en' ? { COURSES: { ENQUIRY: 'Hi, I want {{course}}' } } : { COURSES: { ENQUIRY: 'Halo, saya mau {{course}}' } });
  }
}

function cat(over: Partial<CourseCategory>): CourseCategory {
  return {
    id: 1, name: 'Mengemudi', nameEn: 'Driving', icon: 'car', tagline: 'Aman', taglineEn: 'Safe', imageName: 'manual.png',
    quotaUnit: 'jam', hoursPerMeeting: 1, sortOrder: 1, isActive: true, ...over,
  };
}

function course(over: Partial<Course>): Course {
  return {
    id: 1, category: 'Mengemudi', programType: 'Reguler', specifics: 'Manual 10x', duration: '10 Pertemuan',
    durationValue: 10, price: 1500000, registrationFee: 100000, remarks: '', imageName: '', ...over,
  };
}

describe('CoursePricingComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<CoursePricingComponent>;
  let cmp: CoursePricingComponent;
  let catalog: LandingCatalogService;
  let translate: TranslateService;

  const CATS = [
    cat({}),
    cat({ id: 2, name: 'Menjahit', nameEn: '', icon: 'scissors', tagline: 'Rapi', taglineEn: '', imageName: 'jahit.png', sortOrder: 2 }),
    cat({ id: 3, name: 'Bahasa', nameEn: 'Languages', icon: '', imageName: '', sortOrder: 3 }),
  ];
  const COURSES = [
    course({ id: 1, specifics: 'Manual 10x', remarks: 'Termasuk SIM' }),
    course({ id: 2, specifics: 'Matic 8x' }),
    course({ id: 3, specifics: 'Hybrid 8x' }),
    course({ id: 4, specifics: 'Paket Ekspres' }),
    course({ id: 5, category: 'Menjahit', specifics: 'Dasar' }),
    course({ id: 6, category: 'Bahasa', specifics: 'Inggris', imageName: 'up-77.jpg' }),
    course({ id: 7, category: 'Bahasa', specifics: 'Jepang' }),
    course({ id: 8, category: 'Lainnya', specifics: 'Tanpa master' }),
  ];

  const MECHS: Mechanism[] = [
    { id: 1, requirementName: 'Sertifikat', issuingBody: 'LPK', cost: 0, notes: '' },
    { id: 2, requirementName: 'Tes Psikologi', issuingBody: 'Psikolog', cost: 150000, notes: '' },
    { id: 3, requirementName: 'PNBP', issuingBody: 'Polres', cost: 270000, notes: '' },
  ];

  function setup(live = true) {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['getCourseCategories', 'getCoursesForLanding', 'getMechanisms', 'courseImageUrl']);
    api.getMechanisms.and.returnValue(of(MECHS));
    api.getCourseCategories.and.returnValue(of(CATS));
    api.getCoursesForLanding.and.returnValue(of({ courses: COURSES, live }));
    api.courseImageUrl.and.callFake((c: Course) => `/gw/api/courses/${c.id}/image?v=${c.imageName}`);
    TestBed.configureTestingModule({
      imports: [CoursePricingComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [LandingCatalogService, { provide: ApiService, useValue: api }],
    });
    catalog = TestBed.inject(LandingCatalogService);
    translate = TestBed.inject(TranslateService);
    translate.use('id');
    fixture = TestBed.createComponent(CoursePricingComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  }

  const el = (): HTMLElement => fixture.nativeElement;

  it('renders a tab per visible category and the first one active', () => {
    setup();
    const tabs = Array.from(el().querySelectorAll('.category-tab')).map(t => t.textContent!.trim());
    expect(tabs).toEqual(['Mengemudi', 'Menjahit', 'Bahasa', 'Lainnya']);
    expect(cmp.activeCategory()).toBe('Mengemudi');
    expect(el().querySelectorAll('.course-card').length).toBe(4);
    expect(el().querySelector('.card-remarks')?.textContent).toContain('Termasuk SIM');
  });

  it('switches tabs on click and falls back to the first when the pick disappears', () => {
    setup();
    (el().querySelectorAll<HTMLElement>('.category-tab')[1]).click();
    fixture.detectChanges();
    expect(cmp.activeCategory()).toBe('Menjahit');
    expect(cmp.filteredCourses().map(c => c.id)).toEqual([5]);

    cmp.setCategory('Retired');
    expect(cmp.activeCategory()).toBe('Mengemudi');
  });

  it('shows nothing active with an empty catalogue', () => {
    setup();
    catalog.courses.set([]);
    expect(cmp.activeCategory()).toBe('');
    expect(cmp.filteredCourses()).toEqual([]);
  });

  it('names categories and taglines in the active language', () => {
    setup();
    expect(cmp.categoryName('Mengemudi')).toBe('Mengemudi');
    expect(cmp.categoryTagline('Mengemudi')).toBe('Aman');
    translate.use('en');
    expect(cmp.categoryName('Mengemudi')).toBe('Driving');
    expect(cmp.categoryTagline('Mengemudi')).toBe('Safe');
    expect(cmp.categoryName('Menjahit')).toBe('Menjahit'); // no English name
  });

  it('uses the master icon, falling back to a book', () => {
    setup();
    expect(cmp.categoryIcon('Mengemudi')).toBe('car');
    expect(cmp.categoryIcon('Lainnya')).toBe('book');
  });

  describe('courseImage', () => {
    beforeEach(() => setup());

    it('prefers the course upload', () => {
      expect(cmp.courseImage(COURSES[5])).toBe('/gw/api/courses/6/image?v=up-77.jpg');
    });

    it('picks the bundled driving variant from the course name', () => {
      expect(cmp.courseImage(COURSES[0])).toBe('assets/images/courses/manual.png');
      expect(cmp.courseImage(COURSES[1])).toBe('assets/images/courses/matic.png');
      expect(cmp.courseImage(COURSES[2])).toBe('assets/images/courses/hybrid.png');
      expect(cmp.courseImage(COURSES[3])).toBe('assets/images/courses/manual.png');
      expect(cmp.courseImage({ ...COURSES[1], specifics: undefined as unknown as string })).toBe('assets/images/courses/manual.png');
    });

    it('uses any other category image as-is', () => {
      expect(cmp.courseImage(COURSES[4])).toBe('assets/images/courses/jahit.png');
    });

    it('falls back to the bundled artwork without any image', () => {
      expect(cmp.courseImage(COURSES[6])).toBe('assets/images/courses/manual.png');
      expect(cmp.courseImage(COURSES[7])).toBe('assets/images/courses/manual.png');
    });
  });

  it('formats prices as rupiah in either language', () => {
    setup();
    const id = cmp.formatPrice(1500000);
    expect(id).toContain('1.500.000');
    translate.use('en');
    expect(cmp.formatPrice(1500000)).toContain('1,500,000');
  });

  describe('Daftar Sekarang', () => {
    it('opens the sign-up form with the course when the catalogue is live', () => {
      setup(true);
      const open = spyOn(window, 'open');
      cmp.signUp(COURSES[1]);
      expect(catalog.chosenCourse()).toEqual({ id: 2 });
      expect(open).not.toHaveBeenCalled();
    });

    // The sample catalogue cannot feed a real lead, so the button falls back
    // to a WhatsApp chat naming the course.
    it('opens WhatsApp with the course named when the catalogue is the sample', () => {
      setup(false);
      const open = spyOn(window, 'open');
      cmp.signUp(COURSES[1]);
      expect(catalog.chosenCourse()).toBeNull();
      expect(open).toHaveBeenCalledWith(
        `https://wa.me/6282191927620?text=${encodeURIComponent('Halo, saya mau Matic 8x')}`, '_blank', 'noopener');
    });
  });

  describe('program filter', () => {
    it('is hidden when a category sells one program type', () => {
      setup();
      expect(cmp.programTypes()).toEqual(['Reguler']);
      expect(el().querySelector('.program-filter')).toBeNull();
    });

    it('filters the list by program and resets when the category changes', () => {
      setup();
      catalog.courses.set([
        course({ id: 1, programType: 'Reguler' }),
        course({ id: 2, programType: 'Weekend' }),
        course({ id: 3, programType: 'Reguler' }),
        course({ id: 5, category: 'Menjahit', programType: 'Reguler' }),
      ]);
      fixture.detectChanges();
      const chips = Array.from(el().querySelectorAll<HTMLButtonElement>('.program-chip'));
      expect(chips.map(c => c.textContent!.trim())).toEqual(['COURSES.ALL', 'Reguler', 'Weekend']);
      chips[2].click();
      fixture.detectChanges();
      expect(cmp.activeProgram()).toBe('Weekend');
      expect(cmp.filteredCourses().map(c => c.id)).toEqual([2]);
      expect(chips[2].getAttribute('aria-pressed')).toBe('true');

      cmp.setCategory('Menjahit');
      expect(cmp.activeProgram()).toBe('');
      cmp.setCategory('Mengemudi');
      expect(cmp.filteredCourses().map(c => c.id)).toEqual([1, 2, 3]);
    });
  });

  describe('estimate', () => {
    it('starts on the first course and follows the row picked', () => {
      setup();
      expect(cmp.selectedCourse()?.id).toBe(1);
      el().querySelectorAll<HTMLButtonElement>('.course-pick')[2].click();
      fixture.detectChanges();
      expect(cmp.selectedCourse()?.id).toBe(3);
      expect(el().querySelectorAll('.course-card')[2].classList).toContain('selected');
      expect(el().querySelector('.total-cta')!.id).toBe('cta-course-3');
    });

    it('falls back to the first listed course when the pick leaves the list', () => {
      setup();
      cmp.selectCourse(COURSES[2]);
      cmp.setCategory('Bahasa');
      expect(cmp.selectedCourse()?.id).toBe(6);
    });

    it('adds the SIM steps to a driving course unless its remarks say the SIM is included', () => {
      setup();
      // Course 1's remark ("Termasuk SIM") says the SIM is in the price.
      expect(cmp.withSim()).toBeFalse();
      expect(cmp.total()).toBe(1600000);

      // Course 2: 1.500.000 + 100.000 + SIM 420.000
      cmp.selectCourse(COURSES[1]);
      expect(cmp.withSim()).toBeTrue();
      expect(cmp.total()).toBe(2020000);

      cmp.selectCourse(course({ id: 1, remarks: 'Termasuk pengurusan SIM A' }));
      catalog.courses.set([course({ id: 1, remarks: 'Termasuk pengurusan SIM A' })]);
      expect(cmp.withSim()).toBeFalse();
      expect(cmp.total()).toBe(1600000);
    });

    it('lets the visitor switch the SIM line, for that course only', () => {
      setup();
      cmp.selectCourse(COURSES[1]);
      fixture.detectChanges();
      const box = el().querySelector<HTMLInputElement>('.sim-toggle input')!;
      expect(box.checked).toBeTrue();
      box.checked = false;
      box.dispatchEvent(new Event('change'));
      expect(cmp.withSim()).toBeFalse();
      expect(cmp.total()).toBe(1600000);

      cmp.selectCourse(COURSES[2]);
      expect(cmp.withSim()).toBeTrue(); // a new course starts from its default
      cmp.selectCourse(COURSES[1]);
      expect(cmp.withSim()).toBeFalse(); // and the choice is remembered for its course
    });

    it('never adds SIM costs outside the driving category or with no SIM steps loaded', () => {
      setup();
      cmp.setCategory('Menjahit');
      fixture.detectChanges();
      expect(cmp.withSim()).toBeFalse();
      expect(el().querySelector('.sim-line')).toBeNull();
      cmp.setWithSim(true);
      expect(cmp.total()).toBe(1600000);

      cmp.setCategory('Mengemudi');
      catalog.mechanisms.set([]);
      expect(cmp.isDriving(COURSES[0])).toBeFalse();
      expect(cmp.total()).toBe(1600000);
    });

    it('is empty with no courses', () => {
      setup();
      catalog.courses.set([]);
      fixture.detectChanges();
      expect(cmp.selectedCourse()).toBeNull();
      expect(cmp.total()).toBe(0);
      expect(cmp.withSim()).toBeFalse();
      cmp.setWithSim(true); // nothing to apply it to
      expect(el().querySelector('.total-panel')).toBeNull();
    });
  });

  it('reads "SIM included" only from a positive remark', () => {
    expect(remarksIncludeSim('Termasuk pengurusan SIM A')).toBeTrue();
    expect(remarksIncludeSim('Belum termasuk SIM & Sertifikat')).toBeFalse();
    expect(remarksIncludeSim('Termasuk bahan praktik')).toBeFalse();
    expect(remarksIncludeSim('')).toBeFalse();
    expect(remarksIncludeSim(undefined)).toBeFalse();
  });
});
