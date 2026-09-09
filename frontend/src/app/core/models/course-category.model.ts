/**
 * A course category, as managed on /dashboard/kategori.
 *
 * This exists because the landing page used to derive a category's icon,
 * tagline and image from three hardcoded maps in
 * course-pricing.component.ts, keyed by the category name. A category added
 * through the admin panel rendered with a book icon, a generic tagline and a
 * photograph of a car. Those maps read this instead.
 *
 * `name` is the join key into `Course.category` — courses carry the category
 * NAME, not an id.
 */
export type QuotaUnit = 'jam' | 'pertemuan';

export interface CourseCategory {
  id: number;
  name: string;
  /** Blank falls back to `name`. Category copy lives in the database, so it
   *  cannot go in the i18n files with the rest of the translations. */
  nameEn: string;
  /** An IconName key from the shared icon component. */
  icon: string;
  tagline: string;
  taglineEn: string;
  /** Filename under assets/images/courses/, used when a course has no upload. */
  imageName: string;
  /**
   * What this category's students' quota is counted in. Driving bills the
   * clock; a class bills the session. Effectively immutable once anyone is
   * enrolled — the backend refuses to change it, because it would reinterpret
   * every balance in the category.
   */
  quotaUnit: QuotaUnit;
  sortOrder: number;
  isActive: boolean;
}
