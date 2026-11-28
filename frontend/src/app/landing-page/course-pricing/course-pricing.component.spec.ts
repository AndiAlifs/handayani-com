import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { CoursePricingComponent } from './course-pricing.component';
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

  function setup(live = true) {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['getCourseCategories', 'getCoursesForLanding', 'courseImageUrl']);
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
});
