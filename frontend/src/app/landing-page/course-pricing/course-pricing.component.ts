import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory } from '../../core/models/course-category.model';
import { IconComponent, IconName } from '../../shared/components/icon/icon.component';
import { RevealDirective } from '../../shared/directives/reveal.directive';

/** Bundled artwork, used when neither the course nor its category names an
 *  image. Keyed by category so the fallback is still recognisable. */
const BUNDLED_IMAGE_FALLBACK = 'assets/images/courses/manual.png';

/**
 * The bundled driving artwork comes in three transmissions, but a category
 * names one image. Before the category master the page picked the matic and
 * hybrid photos from the course name, and the seeded categories promise to
 * reproduce that page — so the shipped manual.png gives way to its sibling
 * when the course says which car it is. Bundled art only: an upload or any
 * other category image is used as-is.
 */
function bundledDrivingVariant(categoryImage: string, specifics: string | undefined): string {
  if (categoryImage !== 'manual.png') return categoryImage;
  const name = (specifics ?? '').toLowerCase();
  if (name.includes('manual')) return 'manual.png';
  if (name.includes('matic')) return 'matic.png';
  if (name.includes('hybrid')) return 'hybrid.png';
  return categoryImage;
}

@Component({
  selector: 'app-course-pricing',
  standalone: true,
  imports: [CommonModule, TranslateModule, IconComponent, RevealDirective],
  templateUrl: './course-pricing.component.html',
  styleUrl: './course-pricing.component.css',
})
export class CoursePricingComponent implements OnInit {
  private api = inject(ApiService);
  private translate = inject(TranslateService);

  courses = signal<Course[]>([]);
  categories = signal<CourseCategory[]>([]);
  activeCategory = signal('');

  ngOnInit(): void {
    // Categories first: they carry the tab order, so building the tabs from
    // the course list would order them by whatever the catalogue happened to
    // return. Courses in a category with no master row are still shown — the
    // gateway's seeder adopts orphans, but a category added between the two
    // requests would otherwise disappear from the page entirely.
    this.api.getCourseCategories().subscribe(cats => {
      this.categories.set(cats ?? []);
      this.syncActiveCategory();
    });
    this.api.getCourses().subscribe(courses => {
      this.courses.set(courses ?? []);
      this.syncActiveCategory();
    });
  }

  /** The tabs: active categories that actually have courses, in the order the
   *  master defines, followed by any category name in use without a row. */
  visibleCategories(): string[] {
    const used = new Set(this.courses().map(c => c.category));
    const ordered = this.categories()
      .filter(cat => cat.isActive && used.has(cat.name))
      .map(cat => cat.name);
    const known = new Set(this.categories().map(c => c.name));
    const orphans = [...used].filter(name => name && !known.has(name));
    return [...ordered, ...orphans];
  }

  private syncActiveCategory(): void {
    const available = this.visibleCategories();
    if (!available.length) return;
    if (!available.includes(this.activeCategory())) {
      this.activeCategory.set(available[0]);
    }
  }

  filteredCourses(): Course[] {
    return this.courses().filter(c => c.category === this.activeCategory());
  }

  setCategory(cat: string): void {
    this.activeCategory.set(cat);
  }

  private categoryOf(name: string): CourseCategory | undefined {
    return this.categories().find(c => c.name === name);
  }

  private isEnglish(): boolean {
    return this.translate.currentLang === 'en';
  }

  /**
   * Category copy lives in the database, so it cannot go in the i18n files
   * with the rest of the translations — the English name and tagline are
   * columns on the master, falling back to the Indonesian when blank.
   */
  categoryName(name: string): string {
    const cat = this.categoryOf(name);
    if (this.isEnglish() && cat?.nameEn) return cat.nameEn;
    return cat?.name ?? name;
  }

  categoryTagline(name: string): string {
    const cat = this.categoryOf(name);
    if (!cat) return '';
    if (this.isEnglish() && cat.taglineEn) return cat.taglineEn;
    return cat.tagline;
  }

  /** The icon for a category, from the master. An unrecognised key would
   *  render nothing, so it falls back rather than leaving a gap in the tab. */
  categoryIcon(name: string): IconName {
    const icon = this.categoryOf(name)?.icon as IconName | undefined;
    return icon || 'book';
  }

  /**
   * Three tiers: the course's own upload, then its category's image, then the
   * bundled asset. A catalogue with no uploads at all still renders, which is
   * what makes the upload optional rather than a new requirement.
   */
  courseImage(course: Course): string {
    if (course.imageName) return this.api.courseImageUrl(course);
    const categoryImage = this.categoryOf(course.category)?.imageName;
    if (categoryImage) {
      return `assets/images/courses/${bundledDrivingVariant(categoryImage, course.specifics)}`;
    }
    return BUNDLED_IMAGE_FALLBACK;
  }

  formatPrice(price: number): string {
    return new Intl.NumberFormat(this.isEnglish() ? 'en-US' : 'id-ID', {
      style: 'currency',
      currency: 'IDR',
      minimumFractionDigits: 0,
    }).format(price);
  }

  /** WhatsApp enquiry text, in the visitor's language. */
  enquiryUrl(course: Course): string {
    const text = this.translate.instant('COURSES.ENQUIRY', { course: course.specifics });
    return `https://wa.me/6282191927620?text=${encodeURIComponent(text)}`;
  }
}
