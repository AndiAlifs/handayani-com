import { Component, computed, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { LandingCatalogService } from '../landing-catalog.service';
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
export class CoursePricingComponent {
  private api = inject(ApiService);
  private translate = inject(TranslateService);
  private catalog = inject(LandingCatalogService);

  /** The tabs, in the master's order. Shared with the sign-up form. */
  visibleCategories = this.catalog.visibleCategories;

  /** The tab the visitor clicked; '' until they click one. */
  private selectedCategory = signal('');

  /** The tab shown: the visitor's pick while it is still on offer, else the
   *  first. Derived rather than synced, so it is right whichever of the two
   *  catalogue requests lands first. */
  activeCategory = computed(() => {
    const available = this.visibleCategories();
    const picked = this.selectedCategory();
    return available.includes(picked) ? picked : (available[0] ?? '');
  });

  filteredCourses(): Course[] {
    return this.catalog.coursesIn(this.activeCategory());
  }

  setCategory(cat: string): void {
    this.selectedCategory.set(cat);
  }

  private isEnglish(): boolean {
    return this.translate.currentLang === 'en';
  }

  categoryName(name: string): string {
    return this.catalog.categoryName(name, this.isEnglish());
  }

  categoryTagline(name: string): string {
    return this.catalog.categoryTagline(name, this.isEnglish());
  }

  /** The icon for a category, from the master. An unrecognised key would
   *  render nothing, so it falls back rather than leaving a gap in the tab. */
  categoryIcon(name: string): IconName {
    const icon = this.catalog.categoryOf(name)?.icon as IconName | undefined;
    return icon || 'book';
  }

  /**
   * Three tiers: the course's own upload, then its category's image, then the
   * bundled asset. A catalogue with no uploads at all still renders, which is
   * what makes the upload optional rather than a new requirement.
   */
  courseImage(course: Course): string {
    if (course.imageName) return this.api.courseImageUrl(course);
    const categoryImage = this.catalog.categoryOf(course.category)?.imageName;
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

  /**
   * "Daftar Sekarang": opens the sign-up form with this course chosen, so the
   * enquiry lands in CRM instead of a phone nobody logs.
   *
   * With the gateway down the page is showing the sample catalogue and the
   * form cannot be sent, so the button does what it always did before the
   * form existed: a WhatsApp chat with the course already named.
   */
  signUp(course: Course): void {
    if (this.catalog.coursesLive()) {
      this.catalog.chooseCourse(course.id);
      return;
    }
    const text = this.translate.instant('COURSES.ENQUIRY', { course: course.specifics });
    window.open(`https://wa.me/6282191927620?text=${encodeURIComponent(text)}`, '_blank', 'noopener');
  }
}
