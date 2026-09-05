import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';

interface StudentRow {
  id: number;
  name: string;
  whatsapp: string;
  total_quota_hours: number;
  remaining_quota_hours: number;
  is_active: boolean;
  gender: string;
  meeting_point?: string;
  /** Drives which curriculum and pre-read files the student sees. Optional: a
   *  personalized course simply has no curriculum authored against it. */
  course_id?: number | null;
  instructor?: { id: number; full_name?: string; username?: string };
}

interface InstructorOpt {
  id: number;
  full_name?: string;
  username?: string;
}

/**
 * Manager-only screen to add and list the learners that get a QR + WhatsApp
 * login. Creating one here also mints its public token/QR server-side, so the
 * new student can immediately sign in at /murid with their WhatsApp number.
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
  loading = signal(true);
  isModalOpen = false;
  saving = signal(false);
  error = signal('');
  /** Page-level load failure. Distinct from error(), which is the modal's. */
  loadError = signal('');

  formData: any = {};

  ngOnInit() {
    this.loadInstructors();
    this.loadStudents();
    // ApiService falls back to bundled mock courses when the gateway is down,
    // which is the intended graceful-degradation behaviour for content reads.
    this.content.getCourses().subscribe(list => this.courses.set(list ?? []));
  }

  courseLabel(c: Course): string {
    return [c.category, c.specifics].filter(Boolean).join(' — ');
  }

  courseName(s: StudentRow): string {
    const found = this.courses().find(c => c.id === s.course_id);
    return found ? this.courseLabel(found) : '—';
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

  openAddModal() {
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

  closeModal() {
    this.isModalOpen = false;
  }

  saveStudent() {
    this.saving.set(true);
    this.error.set('');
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
}
