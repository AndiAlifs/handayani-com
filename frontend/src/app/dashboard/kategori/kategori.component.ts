import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ApiService } from '../../core/services/api.service';
import { CourseCategory, QuotaUnit } from '../../core/models/course-category.model';
import { Course } from '../../core/models/course.model';
import { IconComponent, IconName } from '../../shared/components/icon/icon.component';
import { hoursPerMeetingOf } from '../../core/utils/course-duration';
import { formatHours } from '../../core/utils/format-hours';

/** The icon keys a category may use. Mirrors allowedCategoryIcons on the
 *  gateway, which rejects anything else — an unknown key renders nothing. */
const ICON_CHOICES: IconName[] = [
  'car', 'scissors', 'laptop', 'languages', 'book',
  'award', 'users', 'sparkles', 'star', 'shield-check', 'clock', 'calendar',
];

/**
 * Manager screen for the course category master.
 *
 * This is what the landing page reads for each category's icon, tagline, tab
 * order and image. Before it existed those lived in three hardcoded maps in
 * course-pricing.component.ts keyed by the category name, so a category added
 * through the admin panel rendered with a book icon, a generic tagline and a
 * photograph of a car.
 *
 * The quota unit is the consequential field: it decides whether every enrolled
 * student's balance in this category counts hours or meetings. The gateway
 * refuses to change it while anyone is enrolled, and this screen says so
 * before the manager tries.
 */
@Component({
  selector: 'app-kategori',
  standalone: true,
  imports: [CommonModule, FormsModule, IconComponent],
  templateUrl: './kategori.component.html',
  styleUrl: './kategori.component.css',
})
export class KategoriComponent implements OnInit {
  private api = inject(ApiService);

  categories = signal<CourseCategory[]>([]);
  courses = signal<Course[]>([]);
  loading = signal(true);
  saving = signal(false);
  error = signal('');
  loadError = signal('');

  readonly iconChoices = ICON_CHOICES;

  isModalOpen = false;
  editing: CourseCategory | null = null;
  formData: Partial<CourseCategory> = {};

  ngOnInit() {
    this.load();
    // Used only to show how many courses sit in each category, which is what
    // makes "you cannot delete this yet" understandable before it is refused.
    this.api.getCoursesForAdmin().subscribe({
      next: list => this.courses.set(list ?? []),
      error: () => this.loadError.set('Gagal memuat jumlah kursus per kategori. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  load() {
    this.loading.set(true);
    this.loadError.set('');
    this.api.getCourseCategoriesForAdmin().subscribe({
      next: list => {
        this.categories.set(list ?? []);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.loadError.set('Gagal memuat kategori. Muat ulang halaman untuk mencoba lagi.');
      },
    });
  }

  courseCount(cat: CourseCategory): number {
    return this.courses().filter(c => c.category === cat.name).length;
  }

  iconOf(cat: CourseCategory): IconName {
    return (ICON_CHOICES.includes(cat.icon as IconName) ? cat.icon : 'book') as IconName;
  }

  /** The icon shown beside the picker. Narrowed here rather than in the
   *  template, where formData.icon is a plain string. */
  previewIcon(): IconName {
    const icon = this.formData.icon as IconName;
    return ICON_CHOICES.includes(icon) ? icon : 'book';
  }

  /** Hours per meeting as written in Indonesian ("1", "1,5"). */
  rateText(cat: Partial<CourseCategory>): string {
    return formatHours(hoursPerMeetingOf(cat as CourseCategory), 'id');
  }

  /** The worked example under the hours-per-meeting field: 10 meetings. */
  exampleHours(): string {
    return formatHours(10 * hoursPerMeetingOf(this.formData as CourseCategory), 'id');
  }

  unitLabel(unit: QuotaUnit | undefined): string {
    return unit === 'pertemuan' ? 'Pertemuan' : 'Jam';
  }

  /**
   * Whether the category being edited already has courses, which turns the
   * unit hint into a warning. Not a lock: the gateway allows the change while
   * no student is active (it re-renders the courses' duration text) and
   * answers 409 when one is. Locking on courses alone was stricter than that,
   * and left adopted categories stuck on the wrong unit with no way to fix
   * them from this screen.
   */
  hasCourses(): boolean {
    return !!this.editing && this.courseCount(this.editing) > 0;
  }

  openAdd() {
    this.editing = null;
    this.error.set('');
    this.formData = {
      name: '', nameEn: '', icon: 'book', tagline: '', taglineEn: '',
      imageName: '', quotaUnit: 'pertemuan', hoursPerMeeting: 1, isActive: true,
      sortOrder: this.categories().length + 1,
    };
    this.isModalOpen = true;
  }

  openEdit(cat: CourseCategory) {
    this.editing = cat;
    this.error.set('');
    this.formData = { ...cat };
    this.isModalOpen = true;
  }

  closeModal() {
    this.isModalOpen = false;
  }

  save() {
    if (this.saving() || !this.formData.name?.trim()) return;
    this.saving.set(true);
    this.error.set('');

    const done = {
      next: () => {
        this.saving.set(false);
        this.isModalOpen = false;
        this.load();
        // A rename cascades into courses.category server-side, so the local
        // course list is stale the moment it succeeds.
        this.api.getCoursesForAdmin().subscribe({
          next: list => this.courses.set(list ?? []),
          error: () => this.loadError.set('Gagal memuat jumlah kursus per kategori. Muat ulang halaman untuk mencoba lagi.'),
        });
      },
      error: (e: any) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Kategori belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      },
    };

    const payload = { ...this.formData, name: this.formData.name!.trim() };
    if (this.editing) {
      this.api.updateCourseCategory({ ...payload, id: this.editing.id } as CourseCategory).subscribe(done);
    } else {
      this.api.createCourseCategory(payload).subscribe(done);
    }
  }

  /** Retire without deleting. The gateway refuses a delete while courses
   *  reference the name, and this is the alternative it points at.
   *  Sends the flag alone: the whole row as this list loaded it would put
   *  back a rename another manager saved since, and a rename cascades into
   *  every course in the category. */
  toggleActive(cat: CourseCategory) {
    this.api.updateCourseCategory({ id: cat.id, isActive: !cat.isActive }).subscribe({
      next: () => this.load(),
      error: (e) => this.loadError.set(e?.error?.error || 'Status kategori belum berubah. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }

  remove(cat: CourseCategory) {
    const used = this.courseCount(cat);
    if (used > 0) {
      this.loadError.set(
        `"${cat.name}" masih dipakai ${used} kursus. Pindahkan kursusnya ke kategori lain dulu, ` +
        `atau pilih Sembunyikan agar kategori ini tidak tampil di landing page.`,
      );
      return;
    }
    if (!confirm(`Hapus kategori "${cat.name}"? Kategori ini tidak bisa dikembalikan.`)) return;
    this.api.deleteCourseCategory(cat.id).subscribe({
      next: () => this.load(),
      error: (e) => this.loadError.set(e?.error?.error || 'Kategori belum terhapus. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }
}
