import { Injectable, computed, inject, signal } from '@angular/core';
import { ApiService } from '../core/services/api.service';
import { Course } from '../core/models/course.model';
import { CourseCategory } from '../core/models/course-category.model';
import { Mechanism } from '../core/models/mechanism.model';

/**
 * The landing page's catalogue, loaded once and shared by the two sections
 * that show it: the pricing tabs and the sign-up form's course picker. Both
 * list the same categories in the same order, so they read one copy rather
 * than each fetching and filtering its own.
 *
 * Provided by LandingPageComponent, not root, so it is fetched fresh on each
 * visit to the page and never outlives it.
 *
 * Also carries the course a visitor chose on a pricing card: that is how a
 * card's "Daftar Sekarang" opens the sign-up form with the course filled in.
 */
@Injectable()
export class LandingCatalogService {
  private api = inject(ApiService);

  readonly courses = signal<Course[]>([]);
  readonly categories = signal<CourseCategory[]>([]);
  /** False while the catalogue is the bundled sample (the gateway is down or
   *  has not answered). Sample ids must never reach a write. */
  readonly coursesLive = signal(false);

  /**
   * Active categories that actually have courses, in the order the master
   * defines, followed by any category name in use without a master row. The
   * gateway's seeder adopts orphans, but a category added between the two
   * requests would otherwise disappear from the page entirely.
   */
  readonly visibleCategories = computed<string[]>(() => {
    const used = new Set(this.courses().map(c => c.category));
    const ordered = this.categories()
      .filter(cat => cat.isActive && used.has(cat.name))
      .map(cat => cat.name);
    const known = new Set(this.categories().map(c => c.name));
    const orphans = [...used].filter(name => name && !known.has(name));
    return [...ordered, ...orphans];
  });

  /** The course picked on a pricing card. A new object per pick, so choosing
   *  the same course twice still reaches the form. */
  readonly chosenCourse = signal<{ id: number } | null>(null);

  /**
   * The official SIM steps. Read here rather than by the SIM section alone
   * because the pricing panel adds their cost to a driving course's total;
   * one request feeds both, and both show the same figure.
   */
  readonly mechanisms = signal<Mechanism[]>([]);

  /** What the agencies charge across every SIM step. */
  readonly simCost = computed(() => this.mechanisms().reduce((sum, m) => sum + (m.cost || 0), 0));

  /**
   * The category that leads to a SIM: the one whose master uses the car icon,
   * else the first on offer. Only its courses get the SIM cost added to their
   * total, and its cheapest course is the hero's "from" price.
   */
  readonly drivingCategory = computed<string>(() => {
    const visible = this.visibleCategories();
    return visible.find(name => this.categoryOf(name)?.icon === 'car') ?? visible[0] ?? '';
  });

  /** The cheapest course in the driving category, or 0 while none is loaded. */
  readonly drivingFromPrice = computed<number>(() => {
    const prices = this.coursesIn(this.drivingCategory()).map(c => c.price).filter(p => p > 0);
    return prices.length ? Math.min(...prices) : 0;
  });

  constructor() {
    this.api.getCourseCategories().subscribe(cats => this.categories.set(cats ?? []));
    this.api.getCoursesForLanding().subscribe(({ courses, live }) => {
      this.courses.set(courses);
      this.coursesLive.set(live);
    });
    this.api.getMechanisms().subscribe(steps => this.mechanisms.set(steps ?? []));
  }

  categoryOf(name: string): CourseCategory | undefined {
    return this.categories().find(c => c.name === name);
  }

  coursesIn(category: string): Course[] {
    return this.courses().filter(c => c.category === category);
  }

  /**
   * Category copy lives in the database, so it cannot go in the i18n files
   * with the rest of the translations — the English name is a column on the
   * master, falling back to the Indonesian when blank.
   */
  categoryName(name: string, english: boolean): string {
    const cat = this.categoryOf(name);
    if (english && cat?.nameEn) return cat.nameEn;
    return cat?.name ?? name;
  }

  categoryTagline(name: string, english: boolean): string {
    const cat = this.categoryOf(name);
    if (!cat) return '';
    if (english && cat.taglineEn) return cat.taglineEn;
    return cat.tagline;
  }

  chooseCourse(id: number): void {
    this.chosenCourse.set({ id });
  }
}
