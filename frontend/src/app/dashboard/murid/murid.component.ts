import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { switchMap, of } from 'rxjs';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory, QuotaUnit } from '../../core/models/course-category.model';
import { hoursPerMeetingOf, isHoursCategory, quotaForMeetings } from '../../core/utils/course-duration';
import { formatHours } from '../../core/utils/format-hours';
import { BUSINESS_TIME_ZONE, businessDayKey } from '../../core/utils/business-time';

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

/** One taught (or still open) session, from /admin/students/:id/sessions. */
interface SessionRow {
  id: number;
  check_in_time: string;
  check_out_time: string | null;
  /** In the student's quota unit, despite the name — see quotaunits.go. */
  deducted_hours: number;
  meeting_number: number;
  instructor_id: number;
  /** Who the student was assigned to when it opened; differs from
   *  instructor_id exactly when a substitute taught. */
  assigned_instructor_id: number | null;
  material_note?: string;
}

interface InstructorLoadRow {
  instructor_id: number;
  full_name: string;
  username: string;
  active_students: number;
  sessions_this_month: number;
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
  /** A failed course or category load. Separate from loadError, which the
   *  instructor load sets and clears on its own and so used to wipe this. */
  catalogError = signal('');
  /** A failed student list. Its own signal: loadError belongs to the
   *  instructor load, which sets and clears it independently. */
  studentsError = signal('');

  /** null while adding; the row being edited otherwise. */
  editing: StudentRow | null = null;
  formData: any = {};

  /** Session history panel, opened by "Riwayat". */
  historyStudent = signal<StudentRow | null>(null);
  historyRows = signal<SessionRow[]>([]);
  historyTotals = signal({ sessions: 0, deducted: 0 });
  historyLoading = signal(false);
  historyError = signal('');

  /** Instructor workload, loaded the first time the panel is opened. */
  showLoad = signal(false);
  instructorLoad = signal<InstructorLoadRow[]>([]);
  loadLoading = signal(false);
  /** The panel's own failure, shown inside it and cleared by a successful
   *  retry — not the page-level loadError, which nothing here would clear. */
  loadPanelError = signal('');

  downloadingRoster = signal(false);

  ngOnInit() {
    this.loadInstructors();
    this.loadStudents();
    // No mock fallback: the course picker writes course_id, and the bundled
    // courses reuse ids 1–13 for different courses. The categories decide the
    // quota unit shown and entered, so they come from the gateway too.
    this.content.getCoursesForAdmin().subscribe({
      next: list => this.courses.set(list ?? []),
      error: () => this.catalogError.set('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.'),
    });
    this.content.getCourseCategoriesForAdmin().subscribe({
      next: list => this.categories.set(list ?? []),
      error: () => this.catalogError.set('Gagal memuat kategori kursus. Muat ulang halaman untuk mencoba lagi.'),
    });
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
    return this.categoryForCourse(courseId)?.quotaUnit === 'pertemuan' ? 'pertemuan' : 'jam';
  }

  private courseById(courseId: number | null | undefined): Course | undefined {
    return courseId ? this.courses().find(c => c.id === Number(courseId)) : undefined;
  }

  private categoryForCourse(courseId: number | null | undefined): CourseCategory | undefined {
    const course = this.courseById(courseId);
    return this.categories().find(cat => cat.name === course?.category);
  }

  /** The quota a course grants a new student: its meetings, converted to
   *  hours for a driving course. 0 for a course with no number entered. */
  private courseQuota(courseId: number | null | undefined): number {
    const course = this.courseById(courseId);
    return course ? quotaForMeetings(course.durationValue, this.categoryForCourse(courseId)) : 0;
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
    const courseId = this.formData.course_id;
    const rule = this.unitForCourse(courseId) === 'pertemuan'
      ? 'Setiap sesi yang ditutup instruktur memotong 1 pertemuan, berapa pun lamanya.'
      : 'Kuota terpotong sesuai lama sesi, dihitung dari sesi dibuka sampai ditutup.';
    const course = this.courseById(courseId);
    if (!course || !(course.durationValue > 0)) return rule;
    const cat = this.categoryForCourse(courseId);
    const source = isHoursCategory(cat)
      ? `Dari kursus: ${course.durationValue} pertemuan × ${formatHours(hoursPerMeetingOf(cat), 'id')} jam.`
      : `Dari kursus: ${course.durationValue} pertemuan.`;
    return `${source} ${rule}`;
  }

  /** A meetings quota is a whole number; hours can be half. */
  quotaStep(): number {
    return this.unitForCourse(this.formData.course_id) === 'pertemuan' ? 1 : 0.5;
  }

  private loadStudents() {
    this.invalidateLoad();
    this.loading.set(true);
    this.api.getStudents().subscribe({
      next: (r: any) => {
        this.students.set(r?.data ?? []);
        this.studentsError.set('');
        this.loading.set(false);
      },
      // Without this a failed read showed "Belum ada murid", and a manager
      // could set about re-entering students who were all still there.
      error: (e) => {
        this.loading.set(false);
        this.studentsError.set(e?.error?.error || 'Gagal memuat daftar murid. Muat ulang halaman untuk mencoba lagi.');
      },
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
    // Adding only: the course sets the quota a new student starts with — 10
    // meetings of driving at one hour each is 10 jam. The manager can still
    // change it. Never on edit, where the field is a balance already in use.
    if (!this.editing) {
      const quota = this.courseQuota(this.formData.course_id);
      if (quota > 0) this.formData.total_quota_hours = quota;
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
        this.error.set(e?.error?.error || 'Data murid belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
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
      // 0, not null: the gateway reads null as "field not sent" and would keep
      // the old course, so "Tanpa kursus" could never be saved.
      course_id: this.formData.course_id ? Number(this.formData.course_id) : 0,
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
          this.error.set(e?.error?.error || 'Perubahan data murid belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
        },
      });
  }

  /**
   * Archive rather than delete. A student's sessions are a taught-hours ledger
   * that payroll and their own history both read, so there is no delete here
   * at all — only a flag that stops new sessions being opened.
   */
  archiveStudent(s: StudentRow) {
    if (!confirm(`Nonaktifkan "${s.name}"? Sesi baru tidak bisa dibuka untuk murid ini. Anda bisa mengaktifkannya lagi kapan saja.`)) return;
    this.api.archiveStudent(s.id).subscribe({
      next: () => this.loadStudents(),
      error: (e) => this.loadError.set(e?.error?.error || 'Murid belum dinonaktifkan. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }

  // ── Session history ──────────────────────────
  /**
   * "Riwayat": every session the student has had, newest first, with what
   * each one cost them. The gateway has served this since NYAMPE; nothing on
   * this screen read it, so a manager answering "why is my quota lower than I
   * expected?" had no way to see the sessions behind the number.
   */
  openHistory(s: StudentRow) {
    this.historyStudent.set(s);
    this.historyRows.set([]);
    this.historyError.set('');
    this.historyLoading.set(true);
    this.api.getStudentSessions(s.id).subscribe({
      next: (r: any) => {
        this.historyRows.set(r?.data ?? []);
        this.historyTotals.set({ sessions: r?.total_sessions ?? 0, deducted: r?.total_hours ?? 0 });
        this.historyLoading.set(false);
      },
      error: (e) => {
        this.historyLoading.set(false);
        this.historyError.set(e?.error?.error || 'Gagal memuat riwayat sesi. Tutup jendela ini, lalu buka Riwayat lagi.');
      },
    });
  }

  closeHistory() {
    this.historyStudent.set(null);
  }

  /** The unit of the student whose history is open. */
  historyUnit(): string {
    return this.unitWord(this.unitForCourse(this.historyStudent()?.course_id));
  }

  instructorNameById(id: number | null | undefined): string {
    const ins = this.instructors().find(i => i.id === id);
    return ins ? this.instructorLabel(ins) : '—';
  }

  isSubstitute(row: SessionRow): boolean {
    return row.assigned_instructor_id != null && row.assigned_instructor_id !== row.instructor_id;
  }

  dateTimeText(value: string | null | undefined): string {
    if (!value) return '—';
    const d = new Date(value);
    if (Number.isNaN(d.getTime())) return value;
    return d.toLocaleString('id-ID', {
      weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit',
      timeZone: BUSINESS_TIME_ZONE,
    });
  }

  /** Clock length of a closed session — "1 jam 35 menit". Open sessions say so. */
  sessionLength(row: SessionRow): string {
    if (!row.check_out_time) return 'Berlangsung';
    const minutes = Math.max(0, Math.round(
      (new Date(row.check_out_time).getTime() - new Date(row.check_in_time).getTime()) / 60_000,
    ));
    const h = Math.floor(minutes / 60);
    const m = minutes % 60;
    return h ? `${h} jam ${m} menit` : `${m} menit`;
  }

  /** Quota amounts in Indonesian decimals: "1,5", not "1.5". */
  amountText(value: number): string {
    return formatHours(value, 'id');
  }

  // ── Instructor workload ──────────────────────
  /** Who is carrying how many active students, and how much they taught this
   *  month — the numbers a manager needs before reassigning anyone. */
  toggleLoad() {
    const open = !this.showLoad();
    this.showLoad.set(open);
    if (open && !this.instructorLoad().length) this.fetchLoad();
  }

  private fetchLoad() {
    if (this.loadLoading()) return;
    this.loadLoading.set(true);
    this.loadPanelError.set('');
    this.api.getInstructorLoad().subscribe({
      next: (r: any) => {
        this.instructorLoad.set(r?.data ?? []);
        this.loadLoading.set(false);
      },
      error: (e) => {
        this.loadLoading.set(false);
        this.loadPanelError.set(e?.error?.error || 'Gagal memuat beban instruktur. Tutup panel ini, lalu buka lagi.');
      },
    });
  }

  /** After a student is added, moved or archived the counts are stale: drop
   *  them, and fetch again straight away if the panel is open. */
  private invalidateLoad() {
    this.instructorLoad.set([]);
    if (this.showLoad()) this.fetchLoad();
  }

  // ── Roster export ────────────────────────────
  /** The Excel roster, grouped by instructor. A Blob download, because the
   *  endpoint needs the Authorization header a plain link would not carry. */
  downloadRoster() {
    if (this.downloadingRoster()) return;
    this.downloadingRoster.set(true);
    this.api.downloadStudentRoster().subscribe({
      next: (blob: Blob) => {
        this.downloadingRoster.set(false);
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        // The WITA date: toISOString is UTC (yesterday until 08:00 WITA), and
        // the browser's own calendar is a day behind on WIB before 01:00 WITA.
        const day = businessDayKey(new Date());
        a.download = `roster-murid-${day}.xlsx`;
        a.click();
        // Deferred: revoking in the same tick can cancel the download.
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      },
      error: () => {
        this.downloadingRoster.set(false);
        this.loadError.set('Daftar murid belum terunduh. Periksa koneksi Anda, lalu coba lagi.');
      },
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
      error: (e) => this.loadError.set(e?.error?.error || 'Murid belum diaktifkan. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }
}
