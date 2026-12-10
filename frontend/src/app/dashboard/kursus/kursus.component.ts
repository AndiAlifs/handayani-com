import { Component, OnInit, inject, signal } from '@angular/core';
import { oversizeFiles, oversizeMessage, uploadErrorText } from '../../core/utils/upload-limit';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { switchMap, of } from 'rxjs';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory } from '../../core/models/course-category.model';
import {
  courseDurationText, hoursPerMeetingOf, isHoursCategory, quotaForMeetings,
} from '../../core/utils/course-duration';
import { formatHours } from '../../core/utils/format-hours';

/**
 * Manager screen for the course catalogue.
 *
 * Two things here used to be hardcoded and now are not. The category dropdown
 * listed five fixed options, so a category added anywhere else was unreachable
 * from this form. And the duration was a free-text box labelled
 * "Durasi (Pertemuan/Bulan)". Every course is now sold as a number of meetings;
 * for a driving (hours-based) category the form also shows the hours quota
 * that buys, at the category's hours-per-meeting rate.
 */
@Component({
  selector: 'app-kursus',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './kursus.component.html',
  styleUrl: './kursus.component.css'
})
export class KursusComponent implements OnInit {
  private api = inject(ApiService);

  courses = signal<Course[]>([]);
  categories = signal<CourseCategory[]>([]);
  loading = signal(true);
  saving = signal(false);
  error = signal('');
  loadError = signal('');

  isModalOpen = false;
  editingCourse: Course | null = null;
  formData: Partial<Course> = {};

  /** Queued until the course has an id — the upload endpoint needs one. */
  pendingImage: File | null = null;
  pendingImageName = '';

  ngOnInit() {
    this.loadCourses();
    // ForAdmin: no mock fallback. The chosen category is written into the
    // course, and the bundled sample would offer categories (and quota rates)
    // that do not exist.
    this.api.getCourseCategoriesForAdmin().subscribe({
      next: list => this.categories.set(list ?? []),
      error: () => this.loadError.set('Gagal memuat kategori kursus. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  private loadCourses() {
    this.loading.set(true);
    this.api.getCoursesForAdmin().subscribe({
      next: data => {
        this.courses.set(data ?? []);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.loadError.set('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.');
      },
    });
  }

  /**
   * Categories offered in the dropdown: the active ones, plus whatever the
   * course being edited already uses. Without that second part, editing a
   * course in a retired category would silently move it somewhere else on
   * save, because its own value would match no option.
   */
  categoryOptions(): CourseCategory[] {
    const current = this.formData.category;
    return this.categories().filter(c => c.isActive || c.name === current);
  }

  private categoryOf(name: string | undefined): CourseCategory | undefined {
    return this.categories().find(c => c.name === name);
  }

  /**
   * What the meetings typed into the form are worth. For a driving
   * (hours-based) category that is the hours quota at the category's rate,
   * worked out live so the manager sees what the landing page will promise.
   */
  durationHint(): string {
    const cat = this.categoryOf(this.formData.category);
    if (!isHoursCategory(cat)) {
      return 'Jumlah tatap muka yang didapat murid. Kuota murid di kategori ini dihitung per pertemuan.';
    }
    const rate = formatHours(hoursPerMeetingOf(cat), 'id');
    const hours = quotaForMeetings(Number(this.formData.durationValue), cat);
    const worth = hours > 0
      ? `Setara ${formatHours(hours, 'id')} jam kuota (${rate} jam per pertemuan).`
      : `Setiap pertemuan setara ${rate} jam kuota.`;
    return `${worth} Kuota murid dihitung per jam dan dipotong sesuai lama sesi.`;
  }

  /** How a course's duration reads in the table — the same text the gateway
   *  stores — falling back to the stored free text for rows nobody has
   *  re-entered since the numeric field arrived. */
  durationText(course: Course): string {
    return courseDurationText(course.durationValue, this.categoryOf(course.category))
      || course.duration || '—';
  }

  imageUrl(course: Course): string | null {
    return course.imageName ? this.api.courseImageUrl(course) : null;
  }

  formatPrice(price: number): string {
    return new Intl.NumberFormat('id-ID', { style: 'currency', currency: 'IDR', minimumFractionDigits: 0 }).format(price);
  }

  openAddModal() {
    this.editingCourse = null;
    this.error.set('');
    this.clearPendingImage();
    this.formData = {
      category: this.categoryOptions()[0]?.name ?? '',
      programType: 'Reguler',
      durationValue: undefined,
      price: undefined,
      registrationFee: undefined,
    };
    this.isModalOpen = true;
  }

  openEditModal(course: Course) {
    this.editingCourse = course;
    this.error.set('');
    this.clearPendingImage();
    this.formData = { ...course };
    this.isModalOpen = true;
  }

  closeModal() {
    this.isModalOpen = false;
    this.clearPendingImage();
  }

  onImageSelected(event: Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0] ?? null;
    const tooBig = file ? oversizeFiles([file]) : [];
    if (tooBig.length) {
      // Refused on the spot: otherwise the course saved, the whole image
      // uploaded, and only then did the gateway (or nginx's 413) say no.
      input.value = '';
      this.clearPendingImage();
      this.error.set(oversizeMessage(tooBig));
      return;
    }
    this.error.set('');
    this.pendingImage = file;
    this.pendingImageName = file?.name ?? '';
  }

  private clearPendingImage() {
    this.pendingImage = null;
    this.pendingImageName = '';
  }

  saveCourse() {
    if (this.saving()) return;
    this.saving.set(true);
    this.error.set('');

    const payload = {
      ...this.formData,
      category: this.formData.category ?? '',
      durationValue: Number(this.formData.durationValue) || 0,
      price: Number(this.formData.price) || 0,
      registrationFee: Number(this.formData.registrationFee) || 0,
    } as Course;

    const write$ = this.editingCourse
      ? this.api.updateCourse({ ...this.editingCourse, ...payload })
      : this.api.createCourse(payload);

    // The image is uploaded after the write, because a new course has no id
    // until the server assigns one. Chained rather than fired in parallel so
    // a failed upload is reported against a course that definitely exists.
    write$
      .pipe(switchMap(saved =>
        this.pendingImage
          ? this.api.uploadCourseImage(saved.id, this.pendingImage)
          : of(saved),
      ))
      .subscribe({
        next: () => {
          this.saving.set(false);
          this.isModalOpen = false;
          this.clearPendingImage();
          this.loadCourses();
        },
        error: (e) => {
          this.saving.set(false);
          // The course itself may well have saved and only the image failed,
          // so the list is refreshed either way rather than left stale.
          this.loadCourses();
          this.error.set(uploadErrorText(e, 'Kursus belum tersimpan. Periksa koneksi Anda, lalu coba lagi.'));
        },
      });
  }

  deleteCourse(id: number) {
    const name = this.courses().find(c => c.id === id)?.specifics;
    const label = name ? `kursus "${name}"` : 'kursus ini';
    if (!confirm(`Hapus ${label}? Kursus ini hilang dari katalog dan landing page, dan tidak bisa dikembalikan.`)) return;
    this.api.deleteCourse(id).subscribe({
      next: () => this.courses.update(list => list.filter(c => c.id !== id)),
      error: (e) => this.loadError.set(e?.error?.error || 'Kursus belum terhapus. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }
}
