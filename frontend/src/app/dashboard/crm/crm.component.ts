import { Component, OnInit, inject, signal } from '@angular/core';
import { BUSINESS_TIME_ZONE } from '../../core/utils/business-time';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ApiService } from '../../core/services/api.service';
import { StudentCrm, StudentStatus } from '../../core/models/student-crm.model';
import { Session } from '../../core/models/session.model';
import { Course } from '../../core/models/course.model';

/**
 * CRM pipeline: leads, active students, completions.
 *
 * Every button on this screen used to be inert — "Follow Up", "Detail Sesi"
 * and "Tambah Siswa Baru" had no click handler, and ApiService had no CRM
 * write methods at all, though the gateway has had all four routes since the
 * FastAPI migration. This wires them up.
 */
@Component({
  selector: 'app-crm',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './crm.component.html',
  styleUrl: './crm.component.css'
})
export class CrmComponent implements OnInit {
  private api = inject(ApiService);

  students = signal<StudentCrm[]>([]);
  courses = signal<Course[]>([]);
  sessions = signal<Session[]>([]);
  loading = signal(true);
  saving = signal(false);
  error = signal('');
  loadError = signal('');

  isModalOpen = false;
  editing: StudentCrm | null = null;
  /** The card as the follow-up opened it, to send only what was changed. */
  private opened: Partial<StudentCrm> = {};
  formData: Partial<StudentCrm> = {};

  /** Session history panel, opened by "Detail Sesi". */
  detailStudent = signal<StudentCrm | null>(null);

  ngOnInit() {
    this.load();
    this.api.getCoursesForAdmin().subscribe({
      next: list => this.courses.set(list ?? []),
      error: () => this.loadError.set('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.'),
    });
    this.api.getSessionsForAdmin().subscribe({
      next: list => this.sessions.set(list ?? []),
      error: () => this.loadError.set('Gagal memuat riwayat sesi. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  private load() {
    this.loading.set(true);
    this.api.getStudentsCrmForAdmin().subscribe({
      next: data => {
        this.students.set(data ?? []);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.loadError.set('Gagal memuat data CRM. Muat ulang halaman untuk mencoba lagi.');
      },
    });
  }

  getStudentsByStatus(status: StudentStatus): StudentCrm[] {
    return this.students().filter(s => s.status === status);
  }

  formatDate(dateStr: Date | string | undefined): string {
    if (!dateStr) return '—';
    const d = new Date(dateStr);
    if (Number.isNaN(d.getTime())) return '—';
    return d.toLocaleDateString('id-ID', { day: 'numeric', month: 'short', year: 'numeric', timeZone: BUSINESS_TIME_ZONE });
  }

  courseLabel(c: Course): string {
    return [c.category, c.specifics].filter(Boolean).join(' — ');
  }

  // ── Add / follow up ──────────────────────────
  openAdd() {
    this.editing = null;
    this.error.set('');
    this.formData = {
      name: '', phone: '', courseId: undefined, courseName: '',
      status: 'lead', progressScore: 0, notes: '',
    };
    this.isModalOpen = true;
  }

  /**
   * "Follow Up" — the whole point of the pipeline. Moving a lead between
   * columns, recording what was said, and updating progress are the three
   * things a follow-up call produces, so they are one modal rather than three.
   */
  openFollowUp(student: StudentCrm) {
    this.editing = student;
    this.error.set('');
    this.formData = { ...student };
    this.opened = { ...student };
    this.isModalOpen = true;
  }

  closeModal() {
    this.isModalOpen = false;
  }

  /** Keeps courseName in step with courseId. The column is denormalized —
   *  it is what the card shows and what the KB sync reads. */
  onCourseChange() {
    const course = this.courses().find(c => c.id === Number(this.formData.courseId));
    this.formData.courseName = course ? this.courseLabel(course) : '';
  }

  save() {
    if (this.saving() || !this.formData.name?.trim()) return;
    this.saving.set(true);
    this.error.set('');

    const payload: Partial<StudentCrm> = {
      ...this.formData,
      name: this.formData.name!.trim(),
      courseId: this.formData.courseId ? Number(this.formData.courseId) : 0,
      progressScore: Number(this.formData.progressScore) || 0,
    };

    const done = {
      next: () => {
        this.saving.set(false);
        this.isModalOpen = false;
        this.load();
      },
      error: (e: any) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Data murid belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      },
    };

    if (this.editing) {
      // Only the fields changed here. The whole card as the board loaded it
      // would erase what a repeat website sign-up appended to the notes, or
      // the course it filled in, since the board was read.
      const changes: Partial<StudentCrm> = {};
      const fields = ['name', 'phone', 'courseId', 'courseName', 'status', 'progressScore', 'notes'] as const;
      for (const f of fields) {
        if (payload[f] !== this.opened[f]) (changes as any)[f] = payload[f];
      }
      if (!Object.keys(changes).length) {
        this.saving.set(false);
        this.isModalOpen = false;
        return;
      }
      this.api.updateStudentCrm({ ...changes, id: this.editing.id }).subscribe(done);
    } else {
      this.api.createStudentCrm(payload).subscribe(done);
    }
  }

  remove(student: StudentCrm) {
    if (!confirm(`Hapus "${student.name}" dari CRM? Catatan tindak lanjutnya ikut terhapus dan tidak bisa dikembalikan.`)) return;
    this.api.deleteStudentCrm(student.id).subscribe({
      next: () => this.load(),
      error: (e) => this.loadError.set(e?.error?.error || 'Data murid belum terhapus. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }

  // ── Session history ──────────────────────────
  /**
   * "Detail Sesi" — the sessions recorded against this student.
   *
   * Matched on the CRM id, which is what sessions.student_id holds for the
   * CRM/AI sessions screen. A student with none is a normal state (a lead who
   * has not started), so the panel says so rather than looking broken.
   */
  openDetail(student: StudentCrm) {
    this.detailStudent.set(student);
  }

  closeDetail() {
    this.detailStudent.set(null);
  }

  /** The session status in words, for the history table. */
  sessionStatusLabel(status: Session['status']): string {
    switch (status) {
      case 'scheduled': return 'Akan datang';
      case 'completed': return 'Selesai';
      case 'cancelled': return 'Dibatalkan';
      default: return status;
    }
  }

  detailSessions(): Session[] {
    const student = this.detailStudent();
    if (!student) return [];
    return this.sessions().filter(s => s.studentId === student.id);
  }

  /** The model types these as Date, but the wire carries an ISO string —
   *  hence the union rather than a cast at every call site. */
  formatDateTime(value: Date | string | undefined): string {
    if (!value) return '—';
    const d = new Date(value);
    if (Number.isNaN(d.getTime())) return String(value);
    return d.toLocaleString('id-ID', {
      day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: BUSINESS_TIME_ZONE,
    });
  }
}
