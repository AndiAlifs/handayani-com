import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory, QuotaUnit } from '../../core/models/course-category.model';
import { hoursPerMeetingOf } from '../../core/utils/course-duration';
import { formatHours } from '../../core/utils/format-hours';
import { businessDayKey } from '../../core/utils/business-time';

interface PersonRef {
  id: number;
  full_name?: string;
  username?: string;
}

interface StudentRow {
  id: number;
  name: string;
  instructor_id: number;
  instructor?: PersonRef;
  /** Both balances are in the student's quota unit despite the column name —
   *  hours for a driving course, meetings for a class. */
  total_quota_hours: number;
  remaining_quota_hours: number;
  is_active: boolean;
  course_id?: number | null;
}

type PlanStatus = 'planned' | 'completed' | 'cancelled';

interface PlanRow {
  id: number;
  instructor_id: number;
  student_id: number;
  /** A full timestamp on the wire; only the calendar date is meaningful. */
  scheduled_date: string;
  start_time: string;
  end_time: string;
  status: PlanStatus;
}

interface TimeFields {
  start_time: string;
  end_time: string;
}

interface BulkPayload {
  student_id: number;
  days_of_week: number[];
  start_time: string;
  end_time: string;
  from_date: string;
  to_date: string;
}

/** A 409 from the bulk endpoint, kept with the exact request that caused it
 *  so "Lewati yang bentrok" confirms what the manager was actually shown. */
interface BulkConflict {
  payload: BulkPayload;
  dates: string[];
  /** The subset where only the instructor is busy, with another student.
   *  The preview cannot see those — it reads this student's lessons only —
   *  so they first appear here. */
  instructorDates: string[];
  wouldCreate: number;
}

interface BulkPreview {
  unit: QuotaUnit;
  /** What one lesson of the chosen slot costs; 0 while the times are unset. */
  perLesson: number;
  available: number;
  maxByQuota: number;
  dates: number;
  conflicts: number;
  willCreate: number;
  trimmed: number;
  /** Quota will cut this block short, or nothing at all fits. */
  overQuota: boolean;
}

interface Preset {
  hours: number;
  label: string;
}

interface Notice {
  text: string;
  tone: 'ok' | 'warn';
}

/** 1 = Senin … 7 = Minggu, the numbering AdminBulkCreateLearningPlan takes. */
const DAY_OPTIONS = [
  { value: 1, label: 'Sen' }, { value: 2, label: 'Sel' }, { value: 3, label: 'Rab' },
  { value: 4, label: 'Kam' }, { value: 5, label: 'Jum' }, { value: 6, label: 'Sab' },
  { value: 7, label: 'Min' },
];

/**
 * The plans endpoint defaults to the current month. A student's package spans
 * months on both sides of today, and their plan count is bounded by their
 * quota, so the whole history is read in one request instead.
 */
const FAR_PAST = '2000-01-01';
const FAR_FUTURE = '2100-12-31';

/** The gateway refuses a recurring range longer than this. */
const MAX_BULK_RANGE_DAYS = 730;

/** Minutes since midnight from "HH:MM", or null when it does not parse. */
function toMinutes(t: string | null | undefined): number | null {
  const m = /^(\d{1,2}):(\d{2})/.exec(t ?? '');
  if (!m) return null;
  const h = Number(m[1]);
  const min = Number(m[2]);
  if (h > 23 || min > 59) return null;
  return h * 60 + min;
}

function toHHMM(minutes: number): string {
  return `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`;
}

/** Non-positive for an unset, unparseable or inverted range. */
function durationMinutes(start: string, end: string): number {
  const s = toMinutes(start);
  const e = toMinutes(end);
  if (s === null || e === null) return 0;
  return e - s;
}

function round2(v: number): number {
  return Math.round(v * 100) / 100;
}

/**
 * What one scheduled lesson reserves, in the student's unit. Mirrors
 * PlanCommitmentFor (core/handlers/quotaunits.go): one meeting under
 * 'pertemuan' whatever its length, its length in hours under 'jam', and
 * nothing for a bad time range. Disagreeing with it would make the banner
 * promise sessions the gateway then trims.
 */
function lessonCost(unit: QuotaUnit, start: string, end: string): number {
  const mins = durationMinutes(start, end);
  if (mins <= 0) return 0;
  return unit === 'pertemuan' ? 1 : round2(mins / 60);
}

/** Mirrors lessonsThatFit (core/handlers/quotarules.go), epsilon included:
 *  4.5 / 1.5 must be 3 lessons, not the 2 a float rounding error floors to. */
function lessonsThatFit(available: number, perLesson: number): number {
  if (perLesson <= 0 || available <= 0) return 0;
  return Math.floor(available / perLesson + 1e-9);
}

/** YYYY-MM-DD of a calendar date built by parseDateKey (no zone involved). */
function localDateKey(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function parseDateKey(key: string): Date {
  return new Date(Number(key.slice(0, 4)), Number(key.slice(5, 7)) - 1, Number(key.slice(8, 10)));
}

/**
 * The plan's calendar date, read straight from the string. The gateway stores
 * local midnight and serialises it with its own offset, so going through Date
 * would move a lesson to another day for a viewer in a different zone.
 */
function dateKeyOf(p: PlanRow): string {
  return (p.scheduled_date ?? '').slice(0, 10);
}

/** Mirrors lessonsOverlap (core/handlers/quotarules.go): any shared minute
 *  clashes, ends are exclusive, an unparseable time never clashes. */
function lessonsOverlap(aStart: string, aEnd: string, bStart: string, bEnd: string): boolean {
  const as = toMinutes(aStart), ae = toMinutes(aEnd), bs = toMinutes(bStart), be = toMinutes(bEnd);
  if (as === null || ae === null || bs === null || be === null) return false;
  return as < be && bs < ae;
}

function daysBetween(from: string, to: string): number {
  const utc = (v: string) => Date.UTC(+v.slice(0, 4), +v.slice(5, 7) - 1, +v.slice(8, 10));
  return Math.round((utc(to) - utc(from)) / 86_400_000);
}

/**
 * Manager screen for a student's lesson calendar (learning plans): one lesson
 * at a time, or a recurring block over a date range.
 *
 * The gateway has served these endpoints since NYAMPE, but no screen called
 * them, so lessons could only be booked from the instructor's own app.
 *
 * Everything here is costed in the student's quota unit, which comes from
 * their course's category: under 'pertemuan' a lesson costs one meeting
 * whatever its length, under 'jam' it costs its length. The gateway enforces
 * the same rule on create and trims a recurring block to fit, so the numbers
 * this screen shows are the numbers the gateway will apply.
 */
@Component({
  selector: 'app-jadwal-belajar',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './jadwal-belajar.component.html',
  styleUrl: './jadwal-belajar.component.css',
})
export class JadwalBelajarComponent implements OnInit {
  private api = inject(AttendanceService);
  private content = inject(ApiService);

  readonly dayOptions = DAY_OPTIONS;

  // ── Roster ───────────────────────────────────
  students = signal<StudentRow[]>([]);
  instructors = signal<PersonRef[]>([]);
  courses = signal<Course[]>([]);
  categories = signal<CourseCategory[]>([]);
  loadingStudents = signal(true);
  loadError = signal('');
  /** A failed course or category load. Separate from loadError, which the
   *  roster load clears, and refetched by reload(). */
  catalogError = signal('');

  // ── Picker ───────────────────────────────────
  instructorFilter = signal<number | null>(null);
  studentQuery = signal('');
  selectedStudentId = signal<number | null>(null);

  // ── Plans ────────────────────────────────────
  plans = signal<PlanRow[]>([]);
  loadingPlans = signal(false);
  plansError = signal('');
  tab = signal<'upcoming' | 'past'>('upcoming');
  /** The row whose delete is in flight, so a double click cannot send two. */
  busyPlanId = signal<number | null>(null);
  notice = signal<Notice | null>(null);
  /** Refreshed on every load, so a page left open past midnight re-sorts. */
  // WITA, like every plan's own date (dateKeyOf): the browser's calendar put
  // "today" a day behind on a WIB laptop for the first hour of each WITA day.
  today = signal(businessDayKey(new Date()));

  // ── Single lesson modal ──────────────────────
  isPlanModalOpen = false;
  /** null while adding; the row being edited otherwise. */
  editingPlan: PlanRow | null = null;
  planForm = { scheduled_date: '', start_time: '', end_time: '', status: 'planned' as PlanStatus };
  planError = signal('');
  savingPlan = signal(false);

  // ── Recurring modal ──────────────────────────
  isBulkModalOpen = false;
  bulkForm = { days: [] as number[], start_time: '', end_time: '', from_date: '', to_date: '' };
  bulkError = signal('');
  savingBulk = signal(false);
  bulkConflict = signal<BulkConflict | null>(null);

  filteredStudents = computed(() => {
    const ins = this.instructorFilter();
    const q = this.studentQuery().trim().toLowerCase();
    const selected = this.selectedStudentId();
    const list = this.students().filter(s =>
      (ins === null || s.instructor_id === ins) && (!q || s.name.toLowerCase().includes(q)));
    // The chosen student stays in the list while the manager types a new
    // search; otherwise the select would go blank under a table that still
    // shows their lessons.
    if (selected !== null && !list.some(s => s.id === selected)) {
      const current = this.students().find(s => s.id === selected);
      if (current) list.push(current);
    }
    // Active students first: archived ones are only here for their history.
    return list.sort((a, b) =>
      Number(b.is_active) - Number(a.is_active) || a.name.localeCompare(b.name, 'id'));
  });

  selectedStudent = computed(() =>
    this.students().find(s => s.id === this.selectedStudentId()) ?? null);

  private selectedCategory = computed(() => this.categoryForCourse(this.selectedStudent()?.course_id));

  selectedUnit = computed<QuotaUnit>(() => this.unitForCourse(this.selectedStudent()?.course_id));

  /**
   * Quota already promised to lessons from today on. The gateway subtracts
   * exactly this before allowing a new lesson (availableQuotaHoursFor), so a
   * banner built on remaining_quota_hours alone would over-promise.
   */
  committed = computed(() => {
    const unit = this.selectedUnit();
    const today = this.today();
    return round2(this.plans()
      .filter(p => p.status === 'planned' && dateKeyOf(p) >= today)
      .reduce((total, p) => total + lessonCost(unit, p.start_time, p.end_time), 0));
  });

  available = computed(() => {
    const s = this.selectedStudent();
    if (!s) return 0;
    return Math.max(0, round2(s.remaining_quota_hours - this.committed()));
  });

  upcomingPlans = computed(() => {
    const today = this.today();
    return this.plans()
      .filter(p => dateKeyOf(p) >= today)
      .sort((a, b) => dateKeyOf(a).localeCompare(dateKeyOf(b)) || a.start_time.localeCompare(b.start_time));
  });

  /** Most recent first: the lesson a manager checks is usually the last one. */
  pastPlans = computed(() => {
    const today = this.today();
    return this.plans()
      .filter(p => dateKeyOf(p) < today)
      .sort((a, b) => dateKeyOf(b).localeCompare(dateKeyOf(a)) || b.start_time.localeCompare(a.start_time));
  });

  visiblePlans = computed(() => (this.tab() === 'upcoming' ? this.upcomingPlans() : this.pastPlans()));

  /**
   * The length buttons. 1 and 2 hours always; an hours-based category whose
   * meeting is some other length also gets "1 pertemuan", so a driving lesson
   * can be booked at exactly what the course sells.
   */
  presets = computed<Preset[]>(() => {
    const list: Preset[] = [{ hours: 1, label: '1 jam' }, { hours: 2, label: '2 jam' }];
    if (this.selectedUnit() === 'jam') {
      const hpm = hoursPerMeetingOf(this.selectedCategory());
      if (!list.some(p => p.hours === hpm)) {
        list.push({ hours: hpm, label: `1 pertemuan (${formatHours(hpm, 'id')} jam)` });
      }
    }
    return list;
  });

  /**
   * Adding is blocked while the plans are loading or failed to load: the quota
   * banner is computed from them, and an empty list would read as "nothing
   * booked yet" and overstate what is left.
   */
  canSchedule = computed(() => {
    const s = this.selectedStudent();
    return !!s && s.is_active && !this.loadingPlans() && !this.plansError();
  });

  ngOnInit(): void {
    this.loadRoster();
    this.loadCatalog();
  }

  /** No mock fallback: these decide each student's quota unit, and a bundled
   *  course under a reused id would label a real student's balance wrongly. */
  private loadCatalog(): void {
    this.catalogError.set('');
    this.content.getCoursesForAdmin().subscribe({
      next: list => this.courses.set(list ?? []),
      error: () => this.catalogError.set('Gagal memuat daftar kursus, jadi satuan kuota bisa salah. Muat ulang halaman untuk mencoba lagi.'),
    });
    this.content.getCourseCategoriesForAdmin().subscribe({
      next: list => this.categories.set(list ?? []),
      error: () => this.catalogError.set('Gagal memuat kategori kursus, jadi satuan kuota bisa salah. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  // ── Loading ──────────────────────────────────

  private loadRoster(): void {
    this.loadingStudents.set(true);
    this.loadError.set('');
    this.api.getStudents().subscribe({
      next: r => {
        this.students.set(r?.data ?? []);
        this.loadingStudents.set(false);
      },
      error: e => {
        this.loadingStudents.set(false);
        this.loadError.set(e?.error?.error || 'Gagal memuat daftar murid. Muat ulang halaman untuk mencoba lagi.');
      },
    });
    // Only the filter and the per-lesson instructor column read this; a
    // failure leaves names falling back to the student's own instructor.
    this.api.getAdminInstructors().subscribe({
      next: r => this.instructors.set(r?.data ?? []),
      error: () => this.instructors.set([]),
    });
  }

  loadPlans(): void {
    const id = this.selectedStudentId();
    if (!id) {
      this.plans.set([]);
      this.loadingPlans.set(false);
      return;
    }
    this.today.set(businessDayKey(new Date()));
    this.loadingPlans.set(true);
    this.plansError.set('');
    this.api.getLearningPlans({ student_id: id, start_date: FAR_PAST, end_date: FAR_FUTURE }).subscribe({
      next: r => {
        // A slow answer for a student the manager has since moved away from
        // must not land under the new one's name.
        if (this.selectedStudentId() !== id) return;
        this.plans.set(r?.data ?? []);
        this.loadingPlans.set(false);
      },
      error: e => {
        if (this.selectedStudentId() !== id) return;
        this.plans.set([]);
        this.loadingPlans.set(false);
        this.plansError.set(e?.error?.error || 'Gagal memuat jadwal murid. Pilih Muat ulang untuk mencoba lagi.');
      },
    });
  }

  reload(): void {
    this.notice.set(null);
    this.loadRoster();
    this.loadPlans();
    // It used to clear the catalogue's failure message without fetching it
    // again, so the quota units stayed wrong with nothing saying so.
    this.loadCatalog();
  }

  // ── Picker ───────────────────────────────────

  onInstructorFilter(id: number | null): void {
    this.instructorFilter.set(id);
    const s = this.selectedStudent();
    if (s && id !== null && s.instructor_id !== id) this.selectStudent(null);
  }

  selectStudent(id: number | null): void {
    this.selectedStudentId.set(id);
    this.notice.set(null);
    this.plansError.set('');
    this.tab.set('upcoming');
    this.plans.set([]);
    this.loadPlans();
  }

  studentOptionLabel(s: StudentRow): string {
    const unit = this.unitForCourse(s.course_id);
    const archived = s.is_active ? '' : ' (nonaktif)';
    return `${s.name} — ${this.studentInstructorName(s)} · sisa ${this.qty(s.remaining_quota_hours, unit)}${archived}`;
  }

  /** Why the add buttons are disabled, when a student is chosen but cannot
   *  be booked. Empty when they can, or when nobody is chosen yet. */
  scheduleBlockReason(): string {
    const s = this.selectedStudent();
    if (!s) return '';
    if (!s.is_active) return 'Murid ini nonaktif. Aktifkan kembali di menu Murid untuk menambah jadwal.';
    if (this.plansError()) return 'Jadwal murid gagal dimuat, jadi sisa kuotanya belum bisa dihitung. Pilih Muat ulang dulu.';
    return '';
  }

  // ── Quota units ──────────────────────────────

  /** The unit a course's students are billed in, via its category — the same
   *  lookup as murid.component.ts. No course, or an unknown one, is hours. */
  unitForCourse(courseId: number | null | undefined): QuotaUnit {
    if (!courseId) return 'jam';
    return this.categoryForCourse(courseId)?.quotaUnit === 'pertemuan' ? 'pertemuan' : 'jam';
  }

  private categoryForCourse(courseId: number | null | undefined): CourseCategory | undefined {
    const course = courseId ? this.courses().find(c => c.id === Number(courseId)) : undefined;
    return course ? this.categories().find(cat => cat.name === course.category) : undefined;
  }

  courseName(s: StudentRow): string {
    const course = s.course_id ? this.courses().find(c => c.id === Number(s.course_id)) : undefined;
    return course ? [course.category, course.specifics].filter(Boolean).join(' — ') : 'Tanpa kursus';
  }

  /** "6,5 jam", "8 pertemuan". */
  qty(value: number, unit: QuotaUnit): string {
    return `${formatHours(value, 'id') || '0'} ${unit}`;
  }

  /** What a row reserves now. Only an upcoming planned lesson holds quota;
   *  a past one was either taught (the session deducted it) or missed. */
  rowCost(p: PlanRow): string {
    if (p.status !== 'planned' || dateKeyOf(p) < this.today()) return '—';
    const unit = this.selectedUnit();
    return this.qty(lessonCost(unit, p.start_time, p.end_time), unit);
  }

  // ── Display helpers ──────────────────────────

  dateText(p: PlanRow): string {
    const key = dateKeyOf(p);
    if (!key) return '—';
    return parseDateKey(key).toLocaleDateString('id-ID', { day: 'numeric', month: 'short', year: 'numeric' });
  }

  dayName(p: PlanRow): string {
    const key = dateKeyOf(p);
    return key ? parseDateKey(key).toLocaleDateString('id-ID', { weekday: 'long' }) : '—';
  }

  /** "Sen, 3 Nov 2026" for a YYYY-MM-DD key, as the 409 lists them. */
  shortDate(key: string): string {
    return parseDateKey(key).toLocaleDateString('id-ID', {
      weekday: 'short', day: 'numeric', month: 'short', year: 'numeric',
    });
  }

  timeText(p: PlanRow): string {
    return `${(p.start_time ?? '').slice(0, 5)}–${(p.end_time ?? '').slice(0, 5)}`;
  }

  /**
   * Status as the manager needs to read it. A lesson still 'planned' after its
   * date had no session opened that day — starting one marks the day's plan
   * completed — so it was missed, not merely scheduled.
   */
  statusLabel(p: PlanRow): string {
    if (p.status === 'completed') return 'Selesai';
    if (p.status === 'cancelled') return 'Dibatalkan';
    const key = dateKeyOf(p);
    const today = this.today();
    if (key < today) return 'Terlewat';
    if (key === today) return 'Hari ini';
    return 'Terjadwal';
  }

  statusTone(p: PlanRow): 'is-ok' | 'is-warn' | 'is-info' | 'is-muted' {
    if (p.status === 'completed') return 'is-ok';
    if (p.status === 'cancelled') return 'is-muted';
    return dateKeyOf(p) < this.today() ? 'is-warn' : 'is-info';
  }

  personLabel(u: PersonRef | undefined): string {
    return u?.full_name || u?.username || (u ? `#${u.id}` : '—');
  }

  studentInstructorName(s: StudentRow): string {
    const fromRoster = this.instructors().find(i => i.id === s.instructor_id);
    return this.personLabel(fromRoster ?? s.instructor);
  }

  /** Who the lesson is filed against. Can differ from the student's current
   *  instructor: a reassignment moves only future planned lessons. */
  planInstructorName(p: PlanRow): string {
    const found = this.instructors().find(i => i.id === p.instructor_id);
    if (found) return this.personLabel(found);
    const s = this.selectedStudent();
    if (s?.instructor && s.instructor.id === p.instructor_id) return this.personLabel(s.instructor);
    return p.instructor_id ? `#${p.instructor_id}` : '—';
  }

  // ── Time fields (shared by both modals) ──────

  /** "1 jam 30 menit"; empty until both times are set. */
  durationText(form: TimeFields): string {
    if (!form.start_time || !form.end_time) return '';
    const mins = durationMinutes(form.start_time, form.end_time);
    if (mins <= 0) return 'Jam selesai harus setelah jam mulai';
    const h = Math.floor(mins / 60);
    const m = mins % 60;
    if (!m) return `${h} jam`;
    if (!h) return `${m} menit`;
    return `${h} jam ${m} menit`;
  }

  durationInvalid(form: TimeFields): boolean {
    return !!form.start_time && !!form.end_time && durationMinutes(form.start_time, form.end_time) <= 0;
  }

  presetActive(form: TimeFields, hours: number): boolean {
    return durationMinutes(form.start_time, form.end_time) === Math.round(hours * 60);
  }

  applyPlanPreset(hours: number): void {
    this.planError.set(this.applyPreset(this.planForm, hours));
  }

  applyBulkPreset(hours: number): void {
    this.bulkError.set(this.applyPreset(this.bulkForm, hours));
  }

  /** Fills the end time from the start. Returns an error message, or ''. */
  private applyPreset(form: TimeFields, hours: number): string {
    const start = toMinutes(form.start_time);
    if (start === null) return 'Isi jam mulai dulu.';
    const end = start + Math.round(hours * 60);
    // The gateway compares "HH:MM" strings within one day, so a lesson past
    // midnight would come back as "jam selesai harus setelah jam mulai".
    if (end >= 24 * 60) return 'Sesi melewati tengah malam. Pilih jam mulai yang lebih awal.';
    form.end_time = toHHMM(end);
    return '';
  }

  // ── Single lesson ────────────────────────────

  openCreate(): void {
    if (!this.canSchedule()) return;
    this.editingPlan = null;
    this.planForm = { scheduled_date: '', start_time: '', end_time: '', status: 'planned' };
    this.planError.set('');
    this.isPlanModalOpen = true;
  }

  openEdit(p: PlanRow): void {
    this.editingPlan = p;
    this.planForm = {
      scheduled_date: dateKeyOf(p),
      start_time: (p.start_time ?? '').slice(0, 5),
      end_time: (p.end_time ?? '').slice(0, 5),
      status: p.status,
    };
    this.planError.set('');
    this.isPlanModalOpen = true;
  }

  /** Not while a save is in flight: its answer — a quota or clash refusal
   *  — would land on a closed form, and the manager would take the silence
   *  for a booking. */
  closePlanModal(): void {
    if (this.savingPlan()) return;
    this.isPlanModalOpen = false;
  }

  /**
   * What the form's lesson would reserve against what is still free, or null
   * when it reserves nothing.
   *
   * Mirrors the gateway on both paths. Create checks every 'planned' lesson;
   * edit (AdminUpdateLearningPlan) checks an upcoming planned lesson against
   * what is free plus what the lesson already held — so this is a preview of
   * the gateway's answer, not the only guard.
   */
  planQuota(): { need: number; avail: number; over: boolean } | null {
    if (!this.selectedStudent()) return null;
    const f = this.planForm;
    const unit = this.selectedUnit();
    const today = this.today();
    const need = lessonCost(unit, f.start_time, f.end_time);
    if (need <= 0 || f.status !== 'planned') return null;

    let avail = this.available();
    const p = this.editingPlan;
    if (p) {
      if (!f.scheduled_date || f.scheduled_date < today) return null;
      if (p.status === 'planned' && dateKeyOf(p) >= today) {
        avail = round2(avail + lessonCost(unit, p.start_time, p.end_time));
      }
    }
    return { need, avail, over: need > avail + 1e-9 };
  }

  savePlan(): void {
    if (this.savingPlan()) return;
    const student = this.selectedStudent();
    if (!student) return;
    const f = this.planForm;
    if (!f.scheduled_date || !f.start_time || !f.end_time) {
      this.planError.set('Isi tanggal, jam mulai, dan jam selesai.');
      return;
    }
    if (durationMinutes(f.start_time, f.end_time) <= 0) {
      this.planError.set('Jam selesai harus setelah jam mulai.');
      return;
    }

    const unit = this.selectedUnit();
    if (this.editingPlan) {
      const q = this.planQuota();
      if (q?.over) {
        this.planError.set(
          `Kuota murid tidak cukup: jadwal ini memakai ${this.qty(q.need, unit)}, ` +
          `yang masih bisa dijadwalkan ${this.qty(q.avail, unit)}.`,
        );
        return;
      }
    }

    this.savingPlan.set(true);
    this.planError.set('');
    const done = (text: string) => ({
      next: () => {
        this.savingPlan.set(false);
        this.isPlanModalOpen = false;
        this.notice.set({ text, tone: 'ok' as const });
        this.loadPlans();
      },
      error: (e: any) => {
        this.savingPlan.set(false);
        // The gateway reports the shortfall in the student's unit, under
        // field names that still say "hours".
        if (e?.status === 409 && e?.error?.available_hours !== undefined) {
          this.planError.set(
            `Kuota murid tidak cukup untuk jadwal ini: butuh ${this.qty(Number(e.error.requested_hours) || 0, unit)}, ` +
            `yang masih bisa dijadwalkan ${this.qty(Number(e.error.available_hours) || 0, unit)}.`,
          );
          return;
        }
        this.planError.set(e?.error?.error || 'Jadwal belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      },
    });

    if (this.editingPlan) {
      this.api.updateLearningPlan(this.editingPlan.id, {
        scheduled_date: f.scheduled_date,
        start_time: f.start_time,
        end_time: f.end_time,
        status: f.status,
      }).subscribe(done('Jadwal berhasil diperbarui.'));
    } else {
      // Always 'planned': a lesson created as completed or cancelled skips the
      // gateway's quota check and stands for nothing that happened.
      this.api.createLearningPlan({
        student_id: student.id,
        scheduled_date: f.scheduled_date,
        start_time: f.start_time,
        end_time: f.end_time,
        status: 'planned',
      }).subscribe(done('Jadwal berhasil dibuat.'));
    }
  }

  deletePlan(p: PlanRow): void {
    if (this.busyPlanId()) return;
    const when = `${this.dayName(p)}, ${this.dateText(p)} ${this.timeText(p)}`;
    const note = p.status === 'completed'
      ? ' Sesi yang sudah berjalan tetap tercatat; hanya jadwalnya yang dihapus.'
      : '';
    if (!confirm(`Hapus jadwal ${when}?${note}`)) return;
    this.busyPlanId.set(p.id);
    this.plansError.set('');
    this.api.deleteLearningPlan(p.id).subscribe({
      next: () => {
        this.busyPlanId.set(null);
        this.plans.update(list => list.filter(x => x.id !== p.id));
        this.notice.set({ text: 'Jadwal dihapus.', tone: 'ok' });
      },
      error: e => {
        this.busyPlanId.set(null);
        // In the notice, not plansError: loadPlans() below clears plansError
        // straight away, so the reason was never shown — and plansError also
        // blocks scheduling as if the list itself had failed to load.
        this.notice.set({ text: e?.error?.error || 'Jadwal belum terhapus. Periksa koneksi Anda, lalu coba lagi.', tone: 'warn' });
        // Someone else may have removed it first; re-read either way.
        this.loadPlans();
      },
    });
  }

  // ── Recurring ────────────────────────────────

  openBulk(): void {
    if (!this.canSchedule()) return;
    this.bulkForm = { days: [], start_time: '', end_time: '', from_date: this.today(), to_date: '' };
    this.bulkError.set('');
    this.bulkConflict.set(null);
    this.isBulkModalOpen = true;
  }

  closeBulkModal(): void {
    if (this.savingBulk()) return;
    this.isBulkModalOpen = false;
    this.bulkConflict.set(null);
  }

  toggleDay(value: number): void {
    const days = this.bulkForm.days;
    this.bulkForm.days = days.includes(value)
      ? days.filter(d => d !== value)
      : [...days, value].sort((a, b) => a - b);
  }

  private bulkPayload(): BulkPayload {
    const f = this.bulkForm;
    return {
      student_id: this.selectedStudentId() ?? 0,
      days_of_week: [...f.days],
      start_time: f.start_time,
      end_time: f.end_time,
      from_date: f.from_date,
      to_date: f.to_date,
    };
  }

  /** The dates the chosen days fall on within the range, as the gateway
   *  enumerates them. Empty while the form is incomplete or out of range. */
  private bulkDates(): string[] {
    const f = this.bulkForm;
    if (!f.days.length || !f.from_date || !f.to_date || f.to_date < f.from_date) return [];
    if (daysBetween(f.from_date, f.to_date) > MAX_BULK_RANGE_DAYS) return [];
    const out: string[] = [];
    const cur = parseDateKey(f.from_date);
    const end = parseDateKey(f.to_date);
    while (cur <= end) {
      const jsDay = cur.getDay();
      if (f.days.includes(jsDay === 0 ? 7 : jsDay)) out.push(localDateKey(cur));
      cur.setDate(cur.getDate() + 1);
    }
    return out;
  }

  /**
   * The quota banner's numbers, in the order the gateway applies them: drop
   * dates where the slot overlaps a lesson already booked that day (cancelled
   * ones free their slot — the gateway's clash rule), then keep only as many
   * as the free quota pays for, earliest first.
   */
  bulkPreview(): BulkPreview | null {
    if (!this.selectedStudent()) return null;
    const f = this.bulkForm;
    const unit = this.selectedUnit();
    const perLesson = lessonCost(unit, f.start_time, f.end_time);
    const available = this.available();
    // A meeting costs one whatever the slot, so its maximum is known before
    // the times are filled in.
    const maxByQuota = lessonsThatFit(available, unit === 'pertemuan' ? 1 : perLesson);

    const dates = this.bulkDates();
    const byDay = new Map<string, PlanRow[]>();
    for (const p of this.plans()) {
      if (p.status === 'cancelled') continue;
      const day = dateKeyOf(p);
      byDay.set(day, [...(byDay.get(day) ?? []), p]);
    }
    const conflicts = dates.filter(d => (byDay.get(d) ?? [])
      .some(p => lessonsOverlap(f.start_time, f.end_time, p.start_time, p.end_time))).length;
    const fresh = dates.length - conflicts;
    // Before the times are set an hours-based maximum is unknown, not zero,
    // so nothing counts as trimmed yet — the banner would otherwise turn red
    // the moment days and dates are picked.
    const costKnown = unit === 'pertemuan' || perLesson > 0;
    const willCreate = costKnown ? Math.min(fresh, maxByQuota) : fresh;
    const trimmed = fresh - willCreate;
    return {
      unit, perLesson, available, maxByQuota,
      dates: dates.length, conflicts, willCreate, trimmed,
      overQuota: available <= 0 || trimmed > 0 || (costKnown && maxByQuota === 0),
    };
  }

  /** The 409 being shown, only while the form still matches the request that
   *  produced it — after an edit the force retry would confirm something else. */
  currentConflict(): BulkConflict | null {
    const c = this.bulkConflict();
    if (!c) return null;
    return JSON.stringify(c.payload) === JSON.stringify(this.bulkPayload()) ? c : null;
  }

  /** would_create is counted before the quota trim, so say when it will shrink. */
  conflictQuotaNote(c: BulkConflict): string {
    const pv = this.bulkPreview();
    if (!pv || pv.maxByQuota >= c.wouldCreate) return '';
    return ` Kuota hanya cukup untuk ${pv.maxByQuota} di antaranya.`;
  }

  saveBulk(): void {
    if (this.savingBulk()) return;
    const f = this.bulkForm;
    if (!f.days.length) { this.bulkError.set('Pilih minimal satu hari.'); return; }
    if (!f.start_time || !f.end_time) { this.bulkError.set('Jam mulai dan jam selesai wajib diisi.'); return; }
    if (durationMinutes(f.start_time, f.end_time) <= 0) { this.bulkError.set('Jam selesai harus setelah jam mulai.'); return; }
    if (!f.from_date || !f.to_date) { this.bulkError.set('Rentang tanggal wajib diisi.'); return; }
    if (f.to_date < f.from_date) { this.bulkError.set('Tanggal akhir harus setelah tanggal mulai.'); return; }
    if (daysBetween(f.from_date, f.to_date) > MAX_BULK_RANGE_DAYS) {
      this.bulkError.set('Rentang tanggal terlalu panjang (maksimal 2 tahun).');
      return;
    }
    this.submitBulk(this.bulkPayload(), false);
  }

  /** "Lewati yang bentrok": the same request again, with force. */
  skipConflicts(): void {
    const c = this.currentConflict();
    if (c) this.submitBulk(c.payload, true);
  }

  private submitBulk(payload: BulkPayload, force: boolean): void {
    if (this.savingBulk()) return;
    this.savingBulk.set(true);
    this.bulkError.set('');
    this.api.bulkCreateLearningPlans({ ...payload, force }).subscribe({
      next: r => {
        this.savingBulk.set(false);
        this.isBulkModalOpen = false;
        this.bulkConflict.set(null);
        this.notice.set(this.bulkResultNotice(r));
        this.loadPlans();
      },
      error: e => {
        this.savingBulk.set(false);
        if (e?.status === 409 && Array.isArray(e?.error?.conflicts)) {
          this.bulkConflict.set({
            payload,
            dates: e.error.conflicts,
            instructorDates: Array.isArray(e.error.instructor_conflicts) ? e.error.instructor_conflicts : [],
            wouldCreate: Number(e.error.would_create) || 0,
          });
          return;
        }
        this.bulkError.set(e?.error?.error || 'Jadwal berulang belum dibuat. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  /** The gateway trims rather than refuses when quota runs out, so the
   *  result has to say how many were left out and why. */
  private bulkResultNotice(r: any): Notice {
    const created = Number(r?.created) || 0;
    const skipped = Number(r?.skipped) || 0;
    const skippedInstructor = Number(r?.skipped_instructor) || 0;
    const limited = Number(r?.quota_limited) || 0;
    const parts = [`${created} jadwal berhasil dibuat.`];
    const own = skipped - skippedInstructor;
    if (own > 0) parts.push(`${own} tanggal dilewati karena bentrok dengan jadwal lain murid ini.`);
    if (skippedInstructor) {
      parts.push(`${skippedInstructor} tanggal dilewati karena instrukturnya sudah mengajar murid lain di jam itu.`);
    }
    if (limited) parts.push(`${limited} sesi tidak dibuat karena kuota murid tidak cukup.`);
    return { text: parts.join(' '), tone: limited || !created ? 'warn' : 'ok' };
  }
}
