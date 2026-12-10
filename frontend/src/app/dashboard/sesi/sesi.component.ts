import { Component, OnInit } from '@angular/core';
import { BUSINESS_TIME_ZONE } from '../../core/utils/business-time';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ApiService } from '../../core/services/api.service';
import { Session, SessionStatus } from '../../core/models/session.model';
import { StudentCrm } from '../../core/models/student-crm.model';
import { Instructor } from '../../core/models/instructor.model';
import { Course } from '../../core/models/course.model';
import { AuthService } from '../../core/services/auth.service';

/** The session form's model. Times are `datetime-local` strings. */
interface SessionForm {
  studentId: number | null;
  instructorId: number | null;
  courseId: number | null;
  start: string;
  end: string;
  status: SessionStatus;
  sessionNumber: number;
  totalSessions: number;
}

@Component({
  selector: 'app-sesi',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './sesi.component.html',
  styleUrl: './sesi.component.css'
})
export class SesiComponent implements OnInit {
  sessions: Session[] = [];
  selectedSession: Session | null = null;
  newNotes = '';
  isAnalyzing = false;
  /** Why the last analysis did not save; shown above the modal footer. */
  analyzeError = '';

  // ── Create / edit (manager only) ─────────────
  // The gateway has had POST/PUT/DELETE /api/sessions since the FastAPI
  // migration, but this screen could only read and analyze — so the CRM's
  // "Detail Sesi" pointed staff here to record a session they had no way to
  // record.
  isFormOpen = false;
  editingSession: Session | null = null;
  form: SessionForm = this.blankForm();
  saving = false;
  formError = '';
  pageError = '';
  students: StudentCrm[] = [];
  instructors: Instructor[] = [];
  courses: Course[] = [];

  constructor(
    private api: ApiService,
    public authService: AuthService
  ) {}

  ngOnInit() {
    this.load();
    if (this.authService.isManager()) {
      // No mock fallback for the pickers: their ids are written into the
      // session, and the bundled rows reuse ids of real students and courses.
      this.api.getStudentsCrmForAdmin().subscribe({
        next: list => (this.students = list ?? []),
        error: () => (this.pageError = 'Gagal memuat daftar murid CRM untuk formulir sesi. Muat ulang halaman untuk mencoba lagi.'),
      });
      this.api.getCoursesForAdmin().subscribe({
        next: list => (this.courses = list ?? []),
        error: () => (this.pageError = 'Gagal memuat daftar kursus untuk formulir sesi. Muat ulang halaman untuk mencoba lagi.'),
      });
      this.api.getInstructorSchedules().subscribe({
        next: list => (this.instructors = list ?? []),
        error: () => (this.instructors = []),
      });
    }
  }

  /**
   * Managers read without the mock fallback: their cards carry Ubah/Hapus,
   * which act by id, and the bundled sessions share ids 1–3 with real ones.
   * Instructors only read here, so they keep the offline fallback.
   */
  private load() {
    const read$ = this.authService.isManager() ? this.api.getSessionsForAdmin() : this.api.getSessions();
    read$.subscribe({
      next: data => {
        // If instructor, filter by their ID (mock ID 2 for demo purposes,
        // or filter based on auth user name matching instructor name)
        const user = this.authService.currentUser();
        if (user?.role === 'instructor') {
          this.sessions = data.filter(s => s.instructorName === user.name);
        } else {
          this.sessions = data; // Admin sees all
        }
      },
      error: () => (this.pageError = 'Gagal memuat sesi. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  getSessionsByStatus(status: SessionStatus): Session[] {
    return this.sessions.filter(s => s.status === status);
  }

  selectSession(session: Session) {
    this.selectedSession = session;
    this.newNotes = session.rawNotes || '';
  }

  closeModal() {
    this.selectedSession = null;
    this.newNotes = '';
  }

  formatDate(dateStr: Date | string): string {
    return new Date(dateStr).toLocaleDateString('id-ID', {
      weekday: 'long',
      day: 'numeric',
      month: 'long',
      year: 'numeric',
      timeZone: BUSINESS_TIME_ZONE,
    });
  }

  formatTime(dateStr: Date | string): string {
    return new Date(dateStr).toLocaleTimeString('id-ID', {
      hour: '2-digit',
      minute: '2-digit',
      timeZone: BUSINESS_TIME_ZONE,
    });
  }

  private blankForm(): SessionForm {
    return {
      studentId: null, instructorId: null, courseId: null,
      start: '', end: '', status: 'scheduled',
      sessionNumber: 1, totalSessions: 10,
    };
  }

  /** "2026-10-28T09:00:00" → "2026-10-28T09:00", the datetime-local shape. */
  private toLocalInput(value: Date | string | undefined): string {
    return value ? String(value).slice(0, 16) : '';
  }

  openAdd() {
    this.editingSession = null;
    this.formError = '';
    this.form = this.blankForm();
    this.isFormOpen = true;
  }

  /**
   * The row is read again before the form opens. The list may be minutes old,
   * and an instructor submitting notes in the meantime marks the session
   * completed — editing from the stale copy would put it back to scheduled.
   */
  openEdit(stale: Session) {
    this.formError = '';
    this.api.getSessionsForAdmin().subscribe({
      next: list => {
        this.sessions = list ?? [];
        const fresh = this.sessions.find(s => s.id === stale.id);
        if (!fresh) {
          this.pageError = 'Sesi ini sudah tidak ada. Daftar sudah dimuat ulang.';
          return;
        }
        this.fillForm(fresh);
      },
      error: () => (this.pageError = 'Data terbaru sesi ini belum bisa dimuat. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }

  private fillForm(session: Session) {
    this.editingSession = session;
    this.form = {
      studentId: session.studentId,
      instructorId: session.instructorId,
      courseId: session.courseId,
      start: this.toLocalInput(session.startTime),
      end: this.toLocalInput(session.endTime),
      status: session.status,
      sessionNumber: session.sessionNumber,
      totalSessions: session.totalSessions,
    };
    this.isFormOpen = true;
  }

  closeForm() {
    this.isFormOpen = false;
  }

  /** Picking the student fills in the course they enquired about, which is
   *  almost always the course the session is for. */
  onStudentChange() {
    const student = this.students.find(s => s.id === Number(this.form.studentId));
    if (student?.courseId && !this.form.courseId) {
      this.form.courseId = student.courseId;
    }
  }

  saveSession() {
    if (this.saving) return;
    const f = this.form;
    if (!f.start || !f.end || f.end <= f.start) {
      this.formError = 'Waktu selesai harus setelah waktu mulai.';
      return;
    }
    const student = this.students.find(s => s.id === Number(f.studentId));
    const instructor = this.instructors.find(i => i.id === Number(f.instructorId));
    const course = this.courses.find(c => c.id === Number(f.courseId));
    if (!student || !instructor || !course) {
      this.formError = 'Pilih murid, instruktur, dan kursus.';
      return;
    }

    // The names are denormalized columns the cards and the KB sync read, so
    // they are sent alongside the ids rather than resolved server-side.
    const payload: Partial<Session> = {
      studentId: student.id,
      studentName: student.name,
      instructorId: instructor.id,
      instructorName: instructor.name,
      courseId: course.id,
      courseName: [course.category, course.specifics].filter(Boolean).join(' — '),
      startTime: `${f.start}:00` as any,
      endTime: `${f.end}:00` as any,
      status: f.status,
      sessionNumber: Number(f.sessionNumber) || 1,
      totalSessions: Number(f.totalSessions) || 1,
    };

    this.saving = true;
    this.formError = '';
    const write$ = this.editingSession
      ? this.api.updateSession(this.editingSession.id, payload)
      : this.api.createSession(payload);
    write$.subscribe({
      next: () => {
        this.saving = false;
        this.isFormOpen = false;
        this.load();
      },
      error: (e) => {
        this.saving = false;
        this.formError = e?.error?.error || 'Sesi belum tersimpan. Periksa koneksi Anda, lalu coba lagi.';
      },
    });
  }

  deleteSession(session: Session) {
    if (!confirm(`Hapus sesi ke-${session.sessionNumber} milik "${session.studentName}"? Catatan dan analisis AI-nya ikut terhapus dan tidak bisa dikembalikan.`)) return;
    this.pageError = '';
    this.api.deleteSession(session.id).subscribe({
      next: () => (this.sessions = this.sessions.filter(s => s.id !== session.id)),
      error: (e) => (this.pageError = e?.error?.error || 'Sesi belum terhapus. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }

  submitNotes() {
    if (!this.selectedSession || !this.newNotes.trim()) return;

    this.isAnalyzing = true;
    this.analyzeError = '';
    this.api.analyzeSession(this.selectedSession, this.newNotes).subscribe({
      next: updated => {
        const idx = this.sessions.findIndex(s => s.id === updated.id);
        if (idx !== -1) this.sessions[idx] = updated;
        this.selectedSession = updated;
        this.newNotes = updated.rawNotes || '';
        this.isAnalyzing = false;
      },
      // The notes stay in the box so nothing typed is lost. The gateway
      // answers { error }, the AI service (a 403) { detail }.
      error: e => {
        this.isAnalyzing = false;
        this.analyzeError = e?.error?.error || e?.error?.detail || 'Catatan belum berhasil dianalisis. Catatan Anda masih ada di kotak ini, jadi Anda bisa mencoba lagi.';
      },
    });
  }
}
