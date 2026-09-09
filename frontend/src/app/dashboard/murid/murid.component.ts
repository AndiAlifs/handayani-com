import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { switchMap, of } from 'rxjs';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory, QuotaUnit } from '../../core/models/course-category.model';

interface StudentRow {
  id: number;
  name: string;
  whatsapp: string;
  total_quota_hours: number;
  remaining_quota_hours: number;
  is_active: boolean;
  gender: string;
  meeting_point?: string;
  /** Drives which curriculum and pre-read files the student sees, and — via
   *  its category — whether their quota counts hours or meetings. */
  course_id?: number | null;
  instructor?: { id: number; full_name?: string; username?: string };
}

interface InstructorOpt {
  id: number;
  full_name?: string;
  username?: string;
  /** Courses this instructor teaches. Empty means unrestricted. */
  course_ids?: number[];
}

/**
 * Manager-only screen to add, edit and list the learners that get a QR +
 * WhatsApp login. Creating one here also mints its public token/QR
 * server-side, so the new student can immediately sign in at /murid with
 * their WhatsApp number.
 *
 * The form asks for the course BEFORE the instructor, because the course
 * decides two things about the fields below it: which instructors can teach
 * it, and whether the quota is counted in hours or in meetings.
 */
@Component({
  selector: 'app-murid',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './murid.component.html',
  styleUrl: './murid.component.css',
})
export class MuridComponent implements OnInit {
  private api = inject(AttendanceService);
  private content = inject(ApiService);

  students = signal<StudentRow[]>([]);
  instructors = signal<InstructorOpt[]>([]);
  courses = signal<Course[]>([]);
  categories = signal<CourseCategory[]>([]);
  loading = signal(true);
  isModalOpen = false;
  saving = signal(false);
  error = signal('');
  /** Page-level load failure. Distinct from error(), which is the modal's. */
  loadError = signal('');

  /** null while adding; the row being edited otherwise. */
  editing: StudentRow | null = null;
  formData: any = {};

  ngOnInit() {
    this.loadInstructors();
    this.loadStudents();
    // ApiService falls back to bundled mock courses when the gateway is down,
    // which is the intended graceful-degradation behaviour for content reads.
    this.content.getCourses().subscribe(list => this.courses.set(list ?? []));
    this.content.getCourseCategories().subscribe(list => this.categories.set(list ?? []));
  }

  courseLabel(c: Course): string {
    return [c.category, c.specifics].filter(Boolean).join(' — ');
  }

  courseName(s: StudentRow): string {
    const found = this.courses().find(c => c.id === s.course_id);
    return found ? this.courseLabel(found) : '—';
  }

  // ── Quota units ──────────────────────────────
  /** The unit a course's students are billed in, via its category. */
  unitForCourse(courseId: number | null | undefined): QuotaUnit {
    if (!courseId) return 'jam';
    const course = this.courses().find(c => c.id === courseId);
    const category = this.categories().find(cat => cat.name === course?.category);
    return category?.quotaUnit === 'pertemuan' ? 'pertemuan' : 'jam';
  }

  unitWord(unit: QuotaUnit): string {
    return unit === 'pertemuan' ? 'pertemuan' : 'jam';
  }

  /** The quota column, in whatever the student's course actually sells. */
  quotaText(s: StudentRow): string {
    const unit = this.unitWord(this.unitForCourse(s.course_id));
    return `${s.remaining_quota_hours} / ${s.total_quota_hours} ${unit}`;
  }

  /** Label for the quota field, which is the whole point of the unit. */
  quotaLabel(): string {
    return this.unitForCourse(this.formData.course_id) === 'pertemuan'
      ? 'Kuota (jumlah pertemuan)'
      : 'Kuota (jam)';
  }

  quotaHint(): string {
    return this.unitForCourse(this.formData.course_id) === 'pertemuan'
      ? 'Setiap sesi yang ditutup instruktur memotong 1 pertemuan, berapa pun lamanya.'
      : 'Kuota terpotong sesuai lama sesi, dihitung dari check-in sampai check-out.';
  }

  /** A meetings quota is a whole number; hours can be half. */
  quotaStep(): number {
    return this.unitForCourse(this.formData.course_id) === 'pertemuan' ? 1 : 0.5;
  }

  private loadStudents() {
    this.loading.set(true);
    this.api.getStudents().subscribe({
      next: (r: any) => {
        this.students.set(r?.data ?? []);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
  }

  /**
   * "Tambah Murid" is disabled while the instructor list is empty, so a silent
   * failure here left the manager staring at the screen's only action greyed
   * out with no way to tell a failed request from a genuinely empty roster.
   * Both cases now say which one it is.
   */
  private loadInstructors() {
    this.api.getAdminInstructors().subscribe({
      next: (r: any) => {
        const list = r?.data ?? [];
        this.instructors.set(list);
        this.loadError.set(
          list.length ? '' : 'Belum ada instruktur. Tambahkan instruktur dulu sebelum menambah murid.',
        );
      },
      error: () =>
        this.loadError.set('Gagal memuat daftar instruktur. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  instructorName(s: StudentRow): string {
    return s.instructor?.full_name || s.instructor?.username || '—';
  }

  instructorLabel(ins: InstructorOpt): string {
    return ins.full_name || ins.username || `#${ins.id}`;
  }

  /**
   * Instructors offered for the chosen course (item 6).
   *
   * An instructor with NO mapping counts as available for everything, rather
   * than for nothing. Otherwise turning this feature on would have emptied
   * the picker for every course until somebody had mapped all of them by
   * hand, and the screen's only action is already gated on this list.
   */
  instructorsForCourse(): InstructorOpt[] {
    const courseId = this.formData.course_id;
    if (!courseId) return this.instructors();
    return this.instructors().filter(
      ins => !ins.course_ids?.length || ins.course_ids.includes(Number(courseId)),
    );
  }

  /**
   * Called when the course changes. Clears an instructor who does not teach
   * the newly chosen course — leaving them selected would submit a pairing
   * the picker was explicitly filtering out.
   */
  onCourseChange() {
    const allowed = this.instructorsForCourse();
    if (!allowed.some(ins => ins.id === Number(this.formData.instructor_id))) {
      this.formData.instructor_id = allowed[0]?.id;
    }
  }

  openAddModal() {
    this.editing = null;
    this.error.set('');
    this.formData = {
      gender: 'male',
      total_quota_hours: 24,
      instructor_id: this.instructors()[0]?.id,
      // Explicitly null, not left undefined: the template's placeholder option
      // is [ngValue]="null", and undefined matches no option at all — which
      // rendered the course select blank instead of "Tanpa kursus".
      course_id: null,
    };
    this.isModalOpen = true;
  }

  openEditModal(s: StudentRow) {
    this.editing = s;
    this.error.set('');
    this.formData = {
      name: s.name,
      whatsapp: s.whatsapp,
      gender: s.gender,
      meeting_point: s.meeting_point ?? '',
      instructor_id: s.instructor?.id,
      course_id: s.course_id ?? null,
      // Remaining, not total: this is the balance a manager corrects. Total
      // follows it up automatically when it is raised above it.
      remaining_quota_hours: s.remaining_quota_hours,
    };
    this.isModalOpen = true;
  }

  closeModal() {
    this.isModalOpen = false;
  }

  saveStudent() {
    if (this.saving()) return;
    this.saving.set(true);
    this.error.set('');

    if (this.editing) {
      this.updateExisting();
      return;
    }

    const payload = {
      name: this.formData.name,
      instructor_id: Number(this.formData.instructor_id),
      total_quota_hours: Number(this.formData.total_quota_hours),
      whatsapp: this.formData.whatsapp,
      gender: this.formData.gender,
      meeting_point: this.formData.meeting_point || '',
      // null, not 0 or undefined: the column is nullable and "no course" is a
      // legitimate state for a personalized programme.
      course_id: this.formData.course_id ? Number(this.formData.course_id) : null,
    };
    this.api.createStudent(payload).subscribe({
      next: () => {
        this.saving.set(false);
        this.isModalOpen = false;
        this.loadStudents();
      },
      error: (e) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Gagal menyimpan murid. Coba lagi.');
      },
    });
  }

  /**
   * The profile and the quota are two endpoints, because quota is a ledger:
   * AdminUpdateStudent deliberately does not touch the balance, and
   * adjust-quota keeps total in step and reactivates an archived student
   * whose balance is topped up.
   *
   * Chained rather than parallel so the quota call cannot land against a
   * student whose profile update just failed.
   */
  private updateExisting() {
    const id = this.editing!.id;
    const profile = {
      name: this.formData.name,
      whatsapp: this.formData.whatsapp,
      gender: this.formData.gender,
      meeting_point: this.formData.meeting_point || '',
      instructor_id: Number(this.formData.instructor_id),
      course_id: this.formData.course_id ? Number(this.formData.course_id) : null,
    };
    const newQuota = Number(this.formData.remaining_quota_hours);
    const quotaChanged =
      !Number.isNaN(newQuota) && newQuota !== this.editing!.remaining_quota_hours;

    this.api.updateStudent(id, profile)
      .pipe(switchMap(() => (quotaChanged ? this.api.adjustStudentQuota(id, newQuota) : of(null))))
      .subscribe({
        next: () => {
          this.saving.set(false);
          this.isModalOpen = false;
          this.loadStudents();
        },
        error: (e) => {
          this.saving.set(false);
          // The profile may have saved and only the quota failed, so the list
          // is refreshed either way rather than left showing stale values.
          this.loadStudents();
          this.error.set(e?.error?.error || 'Gagal memperbarui murid. Coba lagi.');
        },
      });
  }

  /**
   * Archive rather than delete. A student's sessions are a taught-hours ledger
   * that payroll and their own history both read, so there is no delete here
   * at all — only a flag that stops new sessions being opened.
   */
  archiveStudent(s: StudentRow) {
    if (!confirm(`Nonaktifkan "${s.name}"? Sesi baru tidak bisa dibuka untuk murid ini.`)) return;
    this.api.archiveStudent(s.id).subscribe({
      next: () => this.loadStudents(),
      error: (e) => this.loadError.set(e?.error?.error || 'Gagal menonaktifkan murid.'),
    });
  }

  /** Restoring is a quota top-up: adjust-quota reactivates a student whose
   *  balance goes above zero, which is the only way back from archived. */
  reactivateStudent(s: StudentRow) {
    const unit = this.unitWord(this.unitForCourse(s.course_id));
    const raw = prompt(`Aktifkan kembali "${s.name}" dengan sisa kuota berapa ${unit}?`, '1');
    if (raw === null) return;
    const value = Number(raw);
    if (Number.isNaN(value) || value <= 0) {
      this.loadError.set('Masukkan angka kuota lebih besar dari 0.');
      return;
    }
    this.api.adjustStudentQuota(s.id, value).subscribe({
      next: () => this.loadStudents(),
      error: (e) => this.loadError.set(e?.error?.error || 'Gagal mengaktifkan murid.'),
    });
  }
}
