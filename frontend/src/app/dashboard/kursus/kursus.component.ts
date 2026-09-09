import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { switchMap, of } from 'rxjs';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory, QuotaUnit } from '../../core/models/course-category.model';

/**
 * Manager screen for the course catalogue.
 *
 * Two things here used to be hardcoded and now are not. The category dropdown
 * listed five fixed options, so a category added anywhere else was unreachable
 * from this form. And the duration was a free-text box labelled
 * "Durasi (Pertemuan/Bulan)" — one label for two incompatible things, since a
 * driving course sells hours and a class sells meetings. The unit now comes
 * from the category, and the field is labelled and stored accordingly.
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
    this.api.getCourseCategories().subscribe({
      next: list => this.categories.set(list ?? []),
      error: () => this.loadError.set('Gagal memuat kategori kursus.'),
    });
  }

  private loadCourses() {
    this.loading.set(true);
    this.api.getCourses().subscribe({
      next: data => {
        this.courses.set(data ?? []);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.loadError.set('Gagal memuat daftar kursus.');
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

  unitOf(name: string | undefined): QuotaUnit {
    return this.categoryOf(name)?.quotaUnit === 'pertemuan' ? 'pertemuan' : 'jam';
  }

  /** The label for the duration field, which is the whole point of the unit. */
  durationLabel(): string {
    return this.unitOf(this.formData.category) === 'pertemuan'
      ? 'Jumlah Pertemuan'
      : 'Kuota (Jam)';
  }

  durationHint(): string {
    return this.unitOf(this.formData.category) === 'pertemuan'
      ? 'Jumlah tatap muka yang didapat murid. Kuota murid di kategori ini dihitung per pertemuan.'
      : 'Jumlah jam belajar yang didapat murid. Kuota murid di kategori ini dihitung per jam.';
  }

  /** How a course's duration reads in the table, falling back to the stored
   *  free text for rows nobody has re-entered since the numeric field arrived. */
  durationText(course: Course): string {
    if (course.durationValue > 0) {
      return this.unitOf(course.category) === 'pertemuan'
        ? `${course.durationValue} Pertemuan`
        : `${course.durationValue} Jam`;
    }
    return course.duration || '—';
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
          this.error.set(e?.error?.error || 'Gagal menyimpan kursus. Coba lagi.');
        },
      });
  }

  deleteCourse(id: number) {
    if (!confirm('Apakah Anda yakin ingin menghapus kursus ini?')) return;
    this.api.deleteCourse(id).subscribe({
      next: () => this.courses.update(list => list.filter(c => c.id !== id)),
      error: () => this.loadError.set('Gagal menghapus kursus.'),
    });
  }
}
