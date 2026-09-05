import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';

interface MaterialFileRow {
  id: number;
  original_name: string;
  mime_type: string;
  size_bytes: number;
}

interface MaterialRow {
  id: number;
  course_id: number;
  sort_order: number;
  title: string;
  description: string;
  is_active: boolean;
  files?: MaterialFileRow[];
}

/**
 * Manager screen for a course's curriculum and its pre-read files.
 *
 * `sort_order` is the meeting number: material N is what meeting N teaches, so
 * the ordering here is what a student sees as "Pertemuan ke-N".
 *
 * A course with no materials is a valid, deliberate state — the personalized
 * programmes (mengemudi, kelas anak) plan per lesson instead, via the note on
 * the schedule. This screen says so rather than looking broken.
 */
@Component({
  selector: 'app-materi',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './materi.component.html',
  styleUrl: './materi.component.css',
})
export class MateriComponent implements OnInit {
  private api = inject(AttendanceService);
  private content = inject(ApiService);

  courses = signal<Course[]>([]);
  materials = signal<MaterialRow[]>([]);
  selectedCourseId = signal<number | null>(null);
  loading = signal(false);
  error = signal('');
  /** Per-material upload spinner, keyed by material id. */
  uploading = signal<number | null>(null);

  isModalOpen = false;
  saving = signal(false);
  editing: MaterialRow | null = null;
  formData: { title: string; description: string; sort_order: number | null } = {
    title: '', description: '', sort_order: null,
  };

  ngOnInit() {
    this.content.getCourses().subscribe(list => {
      this.courses.set(list ?? []);
      if (list?.length && this.selectedCourseId() === null) {
        this.selectCourse(list[0].id);
      }
    });
  }

  courseLabel(c: Course): string {
    return [c.category, c.specifics].filter(Boolean).join(' — ');
  }

  selectCourse(id: number | string) {
    this.selectedCourseId.set(Number(id));
    this.load();
  }

  load() {
    const courseId = this.selectedCourseId();
    if (!courseId) return;
    this.loading.set(true);
    this.error.set('');
    this.api.listMaterials(courseId).subscribe({
      next: (r: any) => {
        this.materials.set(r?.data ?? []);
        this.loading.set(false);
      },
      error: () => {
        this.materials.set([]);
        this.loading.set(false);
        this.error.set('Gagal memuat materi. Muat ulang halaman untuk mencoba lagi.');
      },
    });
  }

  fileUrl(id: number): string {
    return this.api.materialFileUrl(id);
  }

  /** Bytes are meaningless to a human at this size; show KB/MB. */
  fileSize(bytes: number): string {
    if (bytes >= 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + ' MB';
    return Math.max(1, Math.round(bytes / 1024)) + ' KB';
  }

  openAdd() {
    this.editing = null;
    // sort_order left null so the server appends to the end of the course's
    // list rather than colliding with an existing meeting number.
    this.formData = { title: '', description: '', sort_order: null };
    this.error.set('');
    this.isModalOpen = true;
  }

  openEdit(m: MaterialRow) {
    this.editing = m;
    this.formData = { title: m.title, description: m.description, sort_order: m.sort_order };
    this.error.set('');
    this.isModalOpen = true;
  }

  closeModal() {
    this.isModalOpen = false;
  }

  save() {
    const courseId = this.selectedCourseId();
    if (!courseId || !this.formData.title.trim() || this.saving()) return;
    this.saving.set(true);
    this.error.set('');

    const done = {
      next: () => {
        this.saving.set(false);
        this.isModalOpen = false;
        this.load();
      },
      error: (e: any) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Gagal menyimpan materi. Coba lagi.');
      },
    };

    if (this.editing) {
      this.api.updateMaterial(this.editing.id, {
        title: this.formData.title.trim(),
        description: this.formData.description,
        sort_order: this.formData.sort_order ?? undefined,
      }).subscribe(done);
    } else {
      this.api.createMaterial({
        course_id: courseId,
        title: this.formData.title.trim(),
        description: this.formData.description,
        sort_order: this.formData.sort_order ?? undefined,
      }).subscribe(done);
    }
  }

  toggleActive(m: MaterialRow) {
    // Retiring a material does NOT renumber the ones after it: sort_order is
    // the meeting number, and shifting it would rewrite history.
    this.api.updateMaterial(m.id, {
      title: m.title, description: m.description, is_active: !m.is_active,
    }).subscribe({
      next: () => this.load(),
      error: () => this.error.set('Gagal mengubah status materi.'),
    });
  }

  remove(m: MaterialRow) {
    if (!confirm(`Hapus materi "${m.title}"?`)) return;
    this.api.deleteMaterial(m.id).subscribe({
      next: () => this.load(),
      error: () => this.error.set('Gagal menghapus materi.'),
    });
  }

  onFileSelected(event: Event, m: MaterialRow) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    this.uploading.set(m.id);
    this.error.set('');
    this.api.uploadMaterialFile(m.id, file).subscribe({
      next: () => {
        this.uploading.set(null);
        input.value = ''; // let the same file be re-picked after a failure
        this.load();
      },
      error: (e) => {
        this.uploading.set(null);
        input.value = '';
        this.error.set(e?.error?.error || 'Gagal mengunggah berkas.');
      },
    });
  }

  removeFile(f: MaterialFileRow) {
    if (!confirm(`Hapus berkas "${f.original_name}"?`)) return;
    this.api.deleteMaterialFile(f.id).subscribe({
      next: () => this.load(),
      error: () => this.error.set('Gagal menghapus berkas.'),
    });
  }
}
