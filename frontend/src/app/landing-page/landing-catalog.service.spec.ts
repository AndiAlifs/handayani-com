import { TestBed } from '@angular/core/testing';
import { Subject } from 'rxjs';
import { LandingCatalogService } from './landing-catalog.service';
import { ApiService } from '../core/services/api.service';
import { Course } from '../core/models/course.model';
import { CourseCategory } from '../core/models/course-category.model';

function cat(over: Partial<CourseCategory>): CourseCategory {
  return {
    id: 1, name: 'Mengemudi', nameEn: '', icon: 'car', tagline: '', taglineEn: '', imageName: '',
    quotaUnit: 'jam', hoursPerMeeting: 1, sortOrder: 1, isActive: true, ...over,
  };
}

function course(over: Partial<Course>): Course {
  return {
    id: 1, category: 'Mengemudi', programType: 'Reguler', specifics: 'Manual', duration: '',
    durationValue: 10, price: 1000000, registrationFee: 0, remarks: '', imageName: '', ...over,
  };
}

describe('LandingCatalogService', () => {
  let cats$: Subject<CourseCategory[]>;
  let courses$: Subject<{ courses: Course[]; live: boolean }>;
  let svc: LandingCatalogService;

  beforeEach(() => {
    cats$ = new Subject();
    courses$ = new Subject();
    const api = jasmine.createSpyObj<ApiService>('ApiService', ['getCourseCategories', 'getCoursesForLanding']);
    api.getCourseCategories.and.returnValue(cats$);
    api.getCoursesForLanding.and.returnValue(courses$);
    TestBed.configureTestingModule({ providers: [LandingCatalogService, { provide: ApiService, useValue: api }] });
    svc = TestBed.inject(LandingCatalogService);
  });

  it('starts empty and not live until the gateway answers', () => {
    expect(svc.courses()).toEqual([]);
    expect(svc.categories()).toEqual([]);
    expect(svc.coursesLive()).toBeFalse();
    expect(svc.visibleCategories()).toEqual([]);
  });

  it('records whether the catalogue is live or the bundled sample', () => {
    courses$.next({ courses: [course({})], live: true });
    expect(svc.coursesLive()).toBeTrue();
    courses$.next({ courses: [course({})], live: false });
    expect(svc.coursesLive()).toBeFalse();
  });

  it('treats a null category list as empty', () => {
    cats$.next(null as unknown as CourseCategory[]);
    expect(svc.categories()).toEqual([]);
  });

  it('lists active categories that have courses, in master order, then orphans', () => {
    cats$.next([
      cat({ id: 1, name: 'Komputer', sortOrder: 1 }),
      cat({ id: 2, name: 'Mengemudi', sortOrder: 2 }),
      cat({ id: 3, name: 'Menjahit', isActive: false }), // retired
      cat({ id: 4, name: 'Bahasa' }), // no courses
    ]);
    courses$.next({
      live: true,
      courses: [
        course({ id: 1, category: 'Mengemudi' }),
        course({ id: 2, category: 'Komputer' }),
        course({ id: 3, category: 'Menjahit' }),
        course({ id: 4, category: 'Tata Rias' }), // no master row yet
        course({ id: 5, category: '' }), // blank never becomes a tab
      ],
    });
    expect(svc.visibleCategories()).toEqual(['Komputer', 'Mengemudi', 'Tata Rias']);
    expect(svc.coursesIn('Mengemudi').map(c => c.id)).toEqual([1]);
  });

  it('names a category in the visitor language, falling back to Indonesian', () => {
    cats$.next([
      cat({ name: 'Mengemudi', nameEn: 'Driving', tagline: 'Aman', taglineEn: 'Safe' }),
      cat({ id: 2, name: 'Menjahit', nameEn: '', tagline: 'Rapi', taglineEn: '' }),
    ]);
    expect(svc.categoryName('Mengemudi', true)).toBe('Driving');
    expect(svc.categoryName('Mengemudi', false)).toBe('Mengemudi');
    expect(svc.categoryName('Menjahit', true)).toBe('Menjahit');
    expect(svc.categoryName('Unknown', true)).toBe('Unknown');

    expect(svc.categoryTagline('Mengemudi', true)).toBe('Safe');
    expect(svc.categoryTagline('Mengemudi', false)).toBe('Aman');
    expect(svc.categoryTagline('Menjahit', true)).toBe('Rapi');
    expect(svc.categoryTagline('Unknown', false)).toBe('');
  });

  it('hands out a new choice object per pick, so the same course twice still lands', () => {
    svc.chooseCourse(7);
    const first = svc.chosenCourse();
    svc.chooseCourse(7);
    expect(svc.chosenCourse()).toEqual({ id: 7 });
    expect(svc.chosenCourse()).not.toBe(first);
  });
});
