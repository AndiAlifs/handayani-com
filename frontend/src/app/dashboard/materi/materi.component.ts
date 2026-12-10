import { Component, OnInit, inject, signal } from '@angular/core';
import { MAX_UPLOAD_BYTES, oversizeFiles, oversizeMessage, uploadErrorText } from '../../core/utils/upload-limit';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { concat, of } from 'rxjs';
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

  /**
   * Files picked in the modal, queued until the material has an id.
   *
   * The upload endpoint is POST /materials/:id/files, so a brand-new
   * material has nowhere to put a file until it has been created. Uploading
   * used to be possible only from a saved material's row in the table, which
   * is why adding a pre-read read as impossible: the modal that asks for the
   * material never mentioned files at all.
   */
  pendingFiles: File[] = [];

  ngOnInit() {
    // No mock fallback: a material is created against the selected course's
    // id, and the bundled courses reuse ids for different real courses.
    this.content.getCoursesForAdmin().subscribe({
      next: list => {
        this.courses.set(list ?? []);
        if (list?.length && this.selectedCourseId() === null) {
          this.selectCourse(list[0].id);
        }
      },
      error: () => this.error.set('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.'),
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
    this.pendingFiles = [];
    this.error.set('');
    this.isModalOpen = true;
  }

  openEdit(m: MaterialRow) {
    this.editing = m;
    this.formData = { title: m.title, description: m.description, sort_order: m.sort_order };
    this.pendingFiles = [];
    this.error.set('');
    this.isModalOpen = true;
  }

  closeModal() {
    this.isModalOpen = false;
    this.pendingFiles = [];
  }

  /** Picks the pre-read files to attach once the material is saved. */
  onModalFilesSelected(event: Event) {
    const input = event.target as HTMLInputElement;
    const picked = Array.from(input.files ?? []);
    const tooBig = oversizeFiles(picked);
    // Over-limit files are left out up front, not discovered after the save.
    this.pendingFiles = picked.filter(f => f.size <= MAX_UPLOAD_BYTES);
    this.error.set(tooBig.length ? oversizeMessage(tooBig) : '');
  }

  removePendingFile(index: number) {
    this.pendingFiles = this.pendingFiles.filter((_, i) => i !== index);
  }

  save() {
    const courseId = this.selectedCourseId();
    if (!courseId || !this.formData.title.trim() || this.saving()) return;
    this.saving.set(true);
    this.error.set('');

    const write$ = this.editing
      ? this.api.updateMaterial(this.editing.id, {
          title: this.formData.title.trim(),
          description: this.formData.description,
          sort_order: this.formData.sort_order ?? undefined,
        })
      : this.api.createMaterial({
          course_id: courseId,
          title: this.formData.title.trim(),
          description: this.formData.description,
          sort_order: this.formData.sort_order ?? undefined,
        });

    write$.subscribe({
      next: (r: any) => {
        const id = r?.data?.id ?? this.editing?.id;
        if (!id || !this.pendingFiles.length) {
          this.finishSave();
          return;
        }
        this.uploadPending(id);
      },
      error: (e: any) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Materi belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  /**
   * Uploads the queued files one after another rather than all at once.
   *
   * Sequential because each upload is capped at 10 MB and the endpoint reads
   * the whole body: firing several in parallel from a phone on a slow
   * connection is how they all time out together.
   */
  private uploadPending(materialId: number) {
    const uploads = this.pendingFiles.map(f => this.api.uploadMaterialFile(materialId, f));
    concat(...uploads, of(null)).subscribe({
      complete: () => this.finishSave(),
      error: (e: any) => {
        this.saving.set(false);
        this.pendingFiles = [];
        // The material itself saved; only a file failed. Reloading shows what
        // did land, and the row's own upload button covers the retry.
        this.load();
        this.error.set(
          uploadErrorText(e, 'Materi sudah tersimpan, tetapi berkasnya belum terunggah. Unggah lagi dari kolom Berkas pre-read di daftar.'),
        );
      },
    });
  }

  private finishSave() {
    this.saving.set(false);
    this.isModalOpen = false;
    this.pendingFiles = [];
    this.load();
  }

  toggleActive(m: MaterialRow) {
    // Retiring a material does NOT renumber the ones after it: sort_order is
    // the meeting number, and shifting it would rewrite history. The flag is
    // sent alone, so the switch cannot put back wording edited since the
    // list loaded.
    this.api.updateMaterial(m.id, { is_active: !m.is_active }).subscribe({
      next: () => this.load(),
      error: () => this.error.set('Status materi belum berubah. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }

  remove(m: MaterialRow) {
    if (!confirm(`Hapus materi "${m.title}"? Murid tidak akan melihatnya lagi. Sesi yang sudah memakai materi ini tetap tercatat.`)) return;
    this.api.deleteMaterial(m.id).subscribe({
      next: () => this.load(),
      error: () => this.error.set('Materi belum terhapus. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }

  onFileSelected(event: Event, m: MaterialRow) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    const tooBig = oversizeFiles([file]);
    if (tooBig.length) {
      input.value = '';
      this.error.set(oversizeMessage(tooBig));
      return;
    }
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
        this.error.set(uploadErrorText(e, 'Berkas belum terunggah. Periksa koneksi Anda, lalu coba lagi.'));
      },
    });
  }

  removeFile(f: MaterialFileRow) {
    if (!confirm(`Hapus berkas "${f.original_name}"? Murid tidak bisa membukanya lagi, dan berkas ini tidak bisa dikembalikan.`)) return;
    this.api.deleteMaterialFile(f.id).subscribe({
      next: () => this.load(),
      error: () => this.error.set('Berkas belum terhapus. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }
}
