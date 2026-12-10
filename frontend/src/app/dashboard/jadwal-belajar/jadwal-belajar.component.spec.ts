import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Observable, Subject, of, throwError } from 'rxjs';
import { JadwalBelajarComponent } from './jadwal-belajar.component';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory, QuotaUnit } from '../../core/models/course-category.model';

// Local mirrors of the component's private row shapes.
interface Person { id: number; full_name?: string; username?: string }

interface Student {
  id: number;
  name: string;
  instructor_id: number;
  instructor?: Person;
  total_quota_hours: number;
  remaining_quota_hours: number;
  is_active: boolean;
  course_id?: number | null;
}

type Status = 'planned' | 'completed' | 'cancelled';

interface Plan {
  id: number;
  instructor_id: number;
  student_id: number;
  scheduled_date: string;
  start_time: string;
  end_time: string;
  status: Status;
}

function course(id: number, category: string, specifics: string): Course {
  return {
    id, category, specifics,
    programType: '', duration: '', durationValue: 0, price: 0, registrationFee: 0, remarks: '', imageName: '',
  };
}

function category(id: number, name: string, quotaUnit: QuotaUnit, hoursPerMeeting = 1): CourseCategory {
  return {
    id, name, quotaUnit, hoursPerMeeting,
    nameEn: '', icon: '', tagline: '', taglineEn: '', imageName: '', sortOrder: id, isActive: true,
  };
}

const courses = (): Course[] => [
  course(1, 'Mengemudi', 'Manual'),
  course(2, 'Kelas', ''),
  course(3, 'Mengemudi Plus', 'Matic'),
  course(4, 'Lainnya', 'X'), // no category row
];

const categories = (): CourseCategory[] => [
  category(1, 'Mengemudi', 'jam', 1),
  category(2, 'Kelas', 'pertemuan'),
  category(3, 'Mengemudi Plus', 'jam', 1.5),
];

const instructors = (): Person[] => [{ id: 10, full_name: 'Pak Andi' }, { id: 11, username: 'sari' }];

const students = (): Student[] => [
  {
    id: 1, name: 'Budi', instructor_id: 10, instructor: { id: 10, full_name: 'Pak Andi' },
    total_quota_hours: 10, remaining_quota_hours: 8, is_active: true, course_id: 1,
  },
  {
    id: 2, name: 'Citra', instructor_id: 11, instructor: { id: 11, username: 'sari' },
    total_quota_hours: 8, remaining_quota_hours: 5, is_active: true, course_id: 2,
  },
  {
    id: 3, name: 'Adi', instructor_id: 10,
    total_quota_hours: 4, remaining_quota_hours: 0, is_active: false, course_id: null,
  },
  {
    id: 4, name: 'Dewi', instructor_id: 12, instructor: { id: 12, full_name: 'Bu Rina' },
    total_quota_hours: 12, remaining_quota_hours: 12, is_active: true, course_id: 3,
  },
];

function plan(id: number, date: string, start: string, end: string, status: Status = 'planned',
  instructorId = 10, studentId = 1): Plan {
  return {
    id, instructor_id: instructorId, student_id: studentId,
    scheduled_date: `${date}T00:00:00+08:00`, start_time: start, end_time: end, status,
  };
}

/**
 * Budi's lessons, seen on Tuesday 2026-11-10. Upcoming planned ones hold
 * 2 + 1.5 + 1 = 4.5 of his 8 hours, leaving 3.5 to schedule.
 */
const budiPlans = (): Plan[] => [
  plan(101, '2026-11-12', '09:00:00', '11:00:00'),
  plan(102, '2026-11-10', '13:00:00', '14:30:00'),
  plan(103, '2026-11-05', '09:00:00', '10:00:00', 'completed'),
  plan(104, '2026-11-03', '09:00:00', '10:00:00'), // missed
  plan(105, '2026-11-17', '09:00:00', '10:00:00', 'cancelled'),
  plan(106, '2026-11-12', '08:00:00', '09:00:00', 'planned', 99),
  plan(107, '2026-11-05', '13:00:00', '14:00:00', 'completed'),
];

const fail = (error: unknown = {}, status = 500): Observable<never> =>
  throwError(() => ({ status, error }));

describe('JadwalBelajarComponent', () => {
  let att: jasmine.SpyObj<AttendanceService>;
  let content: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<JadwalBelajarComponent>;
  let c: JadwalBelajarComponent;

  beforeEach(() => {
    jasmine.clock().install();
    jasmine.clock().mockDate(new Date(2026, 10, 10, 9, 0, 0)); // Tuesday

    att = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'getStudents', 'getAdminInstructors', 'getLearningPlans', 'createLearningPlan',
      'updateLearningPlan', 'deleteLearningPlan', 'bulkCreateLearningPlans',
    ]);
    content = jasmine.createSpyObj<ApiService>('ApiService', ['getCoursesForAdmin', 'getCourseCategoriesForAdmin']);
    att.getStudents.and.callFake(() => of({ data: students() }));
    att.getAdminInstructors.and.callFake(() => of({ data: instructors() }));
    att.getLearningPlans.and.callFake((p?: { student_id?: number }) =>
      of({ data: p?.student_id === 1 ? budiPlans() : [] }));
    att.createLearningPlan.and.returnValue(of({}));
    att.updateLearningPlan.and.returnValue(of({}));
    att.deleteLearningPlan.and.returnValue(of({}));
    att.bulkCreateLearningPlans.and.returnValue(of({ created: 0 }));
    content.getCoursesForAdmin.and.callFake(() => of(courses()));
    content.getCourseCategoriesForAdmin.and.callFake(() => of(categories()));

    TestBed.configureTestingModule({
      imports: [JadwalBelajarComponent],
      providers: [
        { provide: AttendanceService, useValue: att },
        { provide: ApiService, useValue: content },
      ],
    });
  });

  afterEach(() => jasmine.clock().uninstall());

  function init(): void {
    fixture = TestBed.createComponent(JadwalBelajarComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  const el = (): HTMLElement => fixture.nativeElement as HTMLElement;
  const text = (): string => el().textContent ?? '';
  const ids = (list: { id: number }[]): number[] => list.map(x => x.id);
  const budi = (): Plan => budiPlans()[0];

  // ── Loading ──────────────────────────────────
  describe('loading', () => {
    it('loads the roster, instructors, courses and categories', () => {
      init();
      expect(att.getStudents).toHaveBeenCalledTimes(1);
      expect(att.getAdminInstructors).toHaveBeenCalledTimes(1);
      expect(content.getCoursesForAdmin).toHaveBeenCalledTimes(1);
      expect(content.getCourseCategoriesForAdmin).toHaveBeenCalledTimes(1);
      expect(att.getLearningPlans).not.toHaveBeenCalled();
      expect(c.loadingStudents()).toBeFalse();
      expect(c.loadError()).toBe('');
      expect(c.students().length).toBe(4);
      expect(c.instructors().length).toBe(2);
      expect(c.courses().length).toBe(4);
      expect(c.categories().length).toBe(3);
      expect(c.today()).toBe('2026-11-10');

      fixture.detectChanges();
      const options = Array.from(el().querySelectorAll('#jb-student option')).map(o => o.textContent!.trim());
      expect(options[0]).toBe('— Pilih murid (4) —');
      expect(options).toContain('Budi — Pak Andi · sisa 8 jam');
      expect(text()).toContain('Pilih murid di atas untuk melihat dan mengatur jadwalnya.');
      const buttons = el().querySelectorAll('.header-actions button') as NodeListOf<HTMLButtonElement>;
      expect(Array.from(buttons).every(b => b.disabled)).toBeTrue();
    });

    it('treats null responses as empty lists', () => {
      att.getStudents.and.returnValue(of(null));
      att.getAdminInstructors.and.returnValue(of(null));
      content.getCoursesForAdmin.and.returnValue(of(null as unknown as Course[]));
      content.getCourseCategoriesForAdmin.and.returnValue(of(null as unknown as CourseCategory[]));
      init();
      expect(c.students()).toEqual([]);
      expect(c.instructors()).toEqual([]);
      expect(c.courses()).toEqual([]);
      expect(c.categories()).toEqual([]);
      fixture.detectChanges();
      expect(text()).toContain('Belum ada murid. Tambahkan murid dulu di menu Murid.');
    });

    it('reports a failed student list, with the gateway message or a default', () => {
      att.getStudents.and.returnValue(fail({ error: 'Token kedaluwarsa' }));
      init();
      expect(c.loadingStudents()).toBeFalse();
      expect(c.loadError()).toBe('Token kedaluwarsa');
      fixture.detectChanges();
      expect(el().querySelector('.form-error')!.textContent).toContain('Token kedaluwarsa');

      att.getStudents.and.returnValue(fail());
      c.reload();
      expect(c.loadError()).toBe('Gagal memuat daftar murid. Muat ulang halaman untuk mencoba lagi.');
    });

    it('falls back to no instructors when that list fails', () => {
      att.getAdminInstructors.and.returnValue(fail());
      init();
      expect(c.instructors()).toEqual([]);
      expect(c.loadError()).toBe('');
    });

    it('warns that units may be wrong when courses or categories fail', () => {
      content.getCoursesForAdmin.and.returnValue(fail());
      init();
      expect(c.catalogError()).toBe('Gagal memuat daftar kursus, jadi satuan kuota bisa salah. Muat ulang halaman untuk mencoba lagi.');
    });

    it('warns when categories fail', () => {
      content.getCourseCategoriesForAdmin.and.returnValue(fail());
      init();
      expect(c.catalogError()).toBe('Gagal memuat kategori kursus, jadi satuan kuota bisa salah. Muat ulang halaman untuk mencoba lagi.');
    });

    it('Muat Ulang fetches the catalogue again and clears its warning once it loads', () => {
      content.getCoursesForAdmin.and.returnValue(fail());
      init();
      expect(c.catalogError()).not.toBe('');
      content.getCoursesForAdmin.and.returnValue(of([]));
      const calls = content.getCoursesForAdmin.calls.count();
      c.reload();
      expect(content.getCoursesForAdmin.calls.count()).toBe(calls + 1);
      expect(c.catalogError()).toBe('');
    });
  });

  // ── Picker ───────────────────────────────────
  describe('picker', () => {
    beforeEach(() => init());

    it('lists active students first, then by name', () => {
      expect(c.filteredStudents().map(s => s.name)).toEqual(['Budi', 'Citra', 'Dewi', 'Adi']);
    });

    it('filters by instructor and by name', () => {
      c.instructorFilter.set(10);
      expect(c.filteredStudents().map(s => s.name)).toEqual(['Budi', 'Adi']);
      c.instructorFilter.set(null);
      c.studentQuery.set('  CI ');
      expect(c.filteredStudents().map(s => s.name)).toEqual(['Citra']);
    });

    it('keeps the chosen student listed while another search is typed', () => {
      c.selectStudent(1);
      c.studentQuery.set('zzz');
      expect(c.filteredStudents().map(s => s.name)).toEqual(['Budi']);
      // An id that is not on the roster adds nothing.
      c.selectedStudentId.set(999);
      expect(c.filteredStudents()).toEqual([]);
    });

    it('says when nothing matches the filter', () => {
      c.studentQuery.set('zzz');
      fixture.detectChanges();
      expect(text()).toContain('Tidak ada murid yang cocok dengan filter ini.');
    });

    it('drops the chosen student when the instructor filter excludes them', () => {
      c.selectStudent(1);
      expect(att.getLearningPlans).toHaveBeenCalledTimes(1);

      c.onInstructorFilter(10);
      expect(c.selectedStudentId()).toBe(1);
      c.onInstructorFilter(null);
      expect(c.selectedStudentId()).toBe(1);

      c.onInstructorFilter(11);
      expect(c.instructorFilter()).toBe(11);
      expect(c.selectedStudentId()).toBeNull();
      expect(c.plans()).toEqual([]);
      expect(att.getLearningPlans).toHaveBeenCalledTimes(1);

      // Nobody chosen: only the filter moves.
      c.onInstructorFilter(10);
      expect(c.instructorFilter()).toBe(10);
    });
  });

  // ── Plans ────────────────────────────────────
  describe('loading plans', () => {
    beforeEach(() => init());

    it('reads the whole history of the chosen student', () => {
      c.today.set('2000-01-01');
      c.notice.set({ text: 'x', tone: 'ok' });
      c.tab.set('past');
      c.selectStudent(1);
      expect(att.getLearningPlans).toHaveBeenCalledOnceWith(
        { student_id: 1, start_date: '2000-01-01', end_date: '2100-12-31' });
      expect(ids(c.plans())).toEqual(ids(budiPlans()));
      expect(c.loadingPlans()).toBeFalse();
      expect(c.today()).toBe('2026-11-10');
      expect(c.notice()).toBeNull();
      expect(c.tab()).toBe('upcoming');
    });

    it('treats a bare response as no lessons', () => {
      att.getLearningPlans.and.returnValue(of(null));
      c.selectStudent(1);
      expect(c.plans()).toEqual([]);
    });

    it('clears the lessons when no student is chosen', () => {
      c.selectStudent(1);
      c.selectStudent(null);
      expect(c.plans()).toEqual([]);
      expect(c.loadingPlans()).toBeFalse();
      expect(att.getLearningPlans).toHaveBeenCalledTimes(1);
    });

    it('drops a slow answer for a student the manager has left', () => {
      const first = new Subject<unknown>();
      const second = new Subject<unknown>();
      att.getLearningPlans.and.returnValues(first, second);
      c.selectStudent(1);
      expect(c.loadingPlans()).toBeTrue();
      c.selectStudent(2);
      first.next({ data: budiPlans() });
      expect(c.plans()).toEqual([]);
      expect(c.loadingPlans()).toBeTrue();
      first.error({ error: { error: 'late' } });
      expect(c.plansError()).toBe('');
      second.next({ data: [plan(201, '2026-11-12', '09:00', '10:00', 'planned', 11, 2)] });
      expect(ids(c.plans())).toEqual([201]);
      expect(c.loadingPlans()).toBeFalse();
    });

    it('reports a failed read, with the gateway message or a default', () => {
      att.getLearningPlans.and.returnValue(fail({ error: 'DB down' }));
      c.selectStudent(1);
      expect(c.plans()).toEqual([]);
      expect(c.loadingPlans()).toBeFalse();
      expect(c.plansError()).toBe('DB down');
      expect(c.canSchedule()).toBeFalse();
      expect(c.scheduleBlockReason()).toBe(
        'Jadwal murid gagal dimuat, jadi sisa kuotanya belum bisa dihitung. Pilih Muat ulang dulu.');
      fixture.detectChanges();
      expect(text()).toContain('DB down');

      att.getLearningPlans.and.returnValue(fail());
      c.loadPlans();
      expect(c.plansError()).toBe('Gagal memuat jadwal murid. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('reloads the roster and the lessons, clearing the notice', () => {
      c.selectStudent(1);
      c.notice.set({ text: 'Jadwal dihapus.', tone: 'ok' });
      c.reload();
      expect(c.notice()).toBeNull();
      expect(att.getStudents).toHaveBeenCalledTimes(2);
      expect(att.getAdminInstructors).toHaveBeenCalledTimes(2);
      expect(att.getLearningPlans).toHaveBeenCalledTimes(2);
    });
  });

  // ── Quota ────────────────────────────────────
  describe('quota', () => {
    beforeEach(() => init());

    it('commits only upcoming planned lessons, in hours', () => {
      c.selectStudent(1);
      expect(c.selectedUnit()).toBe('jam');
      expect(c.committed()).toBe(4.5);
      expect(c.available()).toBe(3.5);
    });

    it('sorts upcoming soonest first and past most recent first', () => {
      c.selectStudent(1);
      expect(ids(c.upcomingPlans())).toEqual([102, 106, 101, 105]);
      expect(ids(c.pastPlans())).toEqual([107, 103, 104]);
      expect(ids(c.visiblePlans())).toEqual([102, 106, 101, 105]);
      c.tab.set('past');
      expect(ids(c.visiblePlans())).toEqual([107, 103, 104]);
    });

    it('never shows a negative balance, and none without a student', () => {
      expect(c.available()).toBe(0);
      c.students.update(list => list.map(s => (s.id === 1 ? { ...s, remaining_quota_hours: 1 } : s)));
      c.selectStudent(1);
      expect(c.available()).toBe(0);
    });

    it('counts one meeting per lesson for a meetings course', () => {
      att.getLearningPlans.and.returnValue(of({
        data: [
          plan(201, '2026-11-12', '09:00', '12:00', 'planned', 11, 2),
          plan(202, '2026-11-13', '09:00', '09:30', 'planned', 11, 2),
          plan(203, '2026-11-01', '09:00', '10:00', 'planned', 11, 2),
        ],
      }));
      c.selectStudent(2);
      expect(c.selectedUnit()).toBe('pertemuan');
      expect(c.committed()).toBe(2);
      expect(c.available()).toBe(3);
    });

    it('offers a one-meeting preset only for an hours course whose meeting is another length', () => {
      expect(c.presets().map(p => p.hours)).toEqual([1, 2]); // nobody chosen: hours, 1 per meeting
      c.selectStudent(1);
      expect(c.presets().map(p => p.hours)).toEqual([1, 2]);
      c.selectStudent(2);
      expect(c.presets().map(p => p.hours)).toEqual([1, 2]);
      c.selectStudent(4);
      expect(c.presets()).toEqual([
        { hours: 1, label: '1 jam' }, { hours: 2, label: '2 jam' }, { hours: 1.5, label: '1 pertemuan (1,5 jam)' },
      ]);
    });

    it('allows scheduling only for a loaded, active student', () => {
      expect(c.canSchedule()).toBeFalse();
      expect(c.scheduleBlockReason()).toBe('');
      c.selectStudent(1);
      expect(c.canSchedule()).toBeTrue();
      expect(c.scheduleBlockReason()).toBe('');
      c.selectStudent(3);
      expect(c.canSchedule()).toBeFalse();
      expect(c.scheduleBlockReason()).toBe(
        'Murid ini nonaktif. Aktifkan kembali di menu Murid untuk menambah jadwal.');
      att.getLearningPlans.and.returnValue(new Subject());
      c.selectStudent(1);
      expect(c.canSchedule()).toBeFalse();
    });
  });

  // ── Labels ───────────────────────────────────
  describe('labels', () => {
    beforeEach(() => init());

    it('builds the student option label', () => {
      const [b, ci, a, d] = students();
      expect(c.studentOptionLabel(b)).toBe('Budi — Pak Andi · sisa 8 jam');
      expect(c.studentOptionLabel(ci)).toBe('Citra — sari · sisa 5 pertemuan');
      expect(c.studentOptionLabel(a)).toBe('Adi — Pak Andi · sisa 0 jam (nonaktif)');
      expect(c.studentOptionLabel(d)).toBe('Dewi — Bu Rina · sisa 12 jam');
    });

    it('resolves units and course names', () => {
      expect(c.unitForCourse(null)).toBe('jam');
      expect(c.unitForCourse(1)).toBe('jam');
      expect(c.unitForCourse(2)).toBe('pertemuan');
      expect(c.unitForCourse(4)).toBe('jam');
      expect(c.unitForCourse(999)).toBe('jam');
      const [b, ci, a] = students();
      expect(c.courseName(b)).toBe('Mengemudi — Manual');
      expect(c.courseName(ci)).toBe('Kelas');
      expect(c.courseName(a)).toBe('Tanpa kursus');
      expect(c.courseName({ ...b, course_id: 999 })).toBe('Tanpa kursus');
    });

    it('formats quantities with Indonesian decimals', () => {
      expect(c.qty(6.5, 'jam')).toBe('6,5 jam');
      expect(c.qty(0, 'pertemuan')).toBe('0 pertemuan');
      expect(c.qty(NaN, 'jam')).toBe('0 jam');
    });

    it('costs only upcoming planned rows', () => {
      c.selectStudent(1);
      const [p101, p102, p103, p104, p105] = budiPlans();
      expect(c.rowCost(p101)).toBe('2 jam');
      expect(c.rowCost(p102)).toBe('1,5 jam');
      expect(c.rowCost(p103)).toBe('—');
      expect(c.rowCost(p104)).toBe('—');
      expect(c.rowCost(p105)).toBe('—');
    });

    it('reads dates straight from the string', () => {
      const p = budi();
      expect(c.dateText(p)).toBe('12 Nov 2026');
      expect(c.dayName(p)).toBe('Kamis');
      expect(c.shortDate('2026-11-10')).toBe('Sel, 10 Nov 2026');
      const blank = { ...p, scheduled_date: '' };
      expect(c.dateText(blank)).toBe('—');
      expect(c.dayName(blank)).toBe('—');
      const missing = { ...p, scheduled_date: null as unknown as string };
      expect(c.dateText(missing)).toBe('—');
    });

    it('trims seconds from times', () => {
      expect(c.timeText(budi())).toBe('09:00–11:00');
      expect(c.timeText({ ...budi(), start_time: null as unknown as string, end_time: null as unknown as string }))
        .toBe('–');
    });

    it('labels and tones each status', () => {
      const [p101, p102, p103, p104, p105] = budiPlans();
      expect(c.statusLabel(p103)).toBe('Selesai');
      expect(c.statusLabel(p105)).toBe('Dibatalkan');
      expect(c.statusLabel(p104)).toBe('Terlewat');
      expect(c.statusLabel(p102)).toBe('Hari ini');
      expect(c.statusLabel(p101)).toBe('Terjadwal');
      expect(c.statusTone(p103)).toBe('is-ok');
      expect(c.statusTone(p105)).toBe('is-muted');
      expect(c.statusTone(p104)).toBe('is-warn');
      expect(c.statusTone(p101)).toBe('is-info');
    });

    it('names people by full name, username, id, or a dash', () => {
      expect(c.personLabel({ id: 1, full_name: 'A', username: 'a' })).toBe('A');
      expect(c.personLabel({ id: 1, username: 'a' })).toBe('a');
      expect(c.personLabel({ id: 7 })).toBe('#7');
      expect(c.personLabel(undefined)).toBe('—');
    });

    it('names the student instructor from the roster, then from the student', () => {
      const [b, , , d] = students();
      expect(c.studentInstructorName(b)).toBe('Pak Andi');
      expect(c.studentInstructorName(d)).toBe('Bu Rina');
      expect(c.studentInstructorName({ ...d, instructor: undefined })).toBe('—');
    });

    it('names the lesson instructor from the roster, the student, or the id', () => {
      const p = budi();
      expect(c.planInstructorName(p)).toBe('Pak Andi');
      expect(c.planInstructorName({ ...p, instructor_id: 99 })).toBe('#99'); // nobody chosen
      expect(c.planInstructorName({ ...p, instructor_id: 0 })).toBe('—');
      c.selectStudent(4);
      expect(c.planInstructorName({ ...p, instructor_id: 12 })).toBe('Bu Rina');
      expect(c.planInstructorName({ ...p, instructor_id: 99 })).toBe('#99');
      c.selectStudent(3); // no instructor object
      expect(c.planInstructorName({ ...p, instructor_id: 99 })).toBe('#99');
    });
  });

  // ── Time fields ──────────────────────────────
  describe('time fields', () => {
    beforeEach(() => init());

    it('describes the duration', () => {
      expect(c.durationText({ start_time: '', end_time: '10:00' })).toBe('');
      expect(c.durationText({ start_time: '09:00', end_time: '' })).toBe('');
      expect(c.durationText({ start_time: '10:00', end_time: '09:00' })).toBe('Jam selesai harus setelah jam mulai');
      expect(c.durationText({ start_time: '09:00', end_time: '10:00' })).toBe('1 jam');
      expect(c.durationText({ start_time: '09:00', end_time: '09:45' })).toBe('45 menit');
      expect(c.durationText({ start_time: '09:00', end_time: '10:30' })).toBe('1 jam 30 menit');
    });

    it('rejects times that do not parse', () => {
      expect(c.durationInvalid({ start_time: '', end_time: '10:00' })).toBeFalse();
      expect(c.durationInvalid({ start_time: '09:00', end_time: '' })).toBeFalse();
      expect(c.durationInvalid({ start_time: '09:00', end_time: '10:00' })).toBeFalse();
      expect(c.durationInvalid({ start_time: '10:00', end_time: '09:00' })).toBeTrue();
      expect(c.durationInvalid({ start_time: 'abc', end_time: '10:00' })).toBeTrue();
      expect(c.durationInvalid({ start_time: '09:00', end_time: '24:00' })).toBeTrue();
      expect(c.durationInvalid({ start_time: '09:00', end_time: '10:60' })).toBeTrue();
    });

    it('marks the preset matching the current length', () => {
      expect(c.presetActive({ start_time: '09:00', end_time: '10:30' }, 1.5)).toBeTrue();
      expect(c.presetActive({ start_time: '09:00', end_time: '10:30' }, 1)).toBeFalse();
    });

    it('fills the end time from a preset', () => {
      c.planForm.start_time = '09:15';
      c.applyPlanPreset(1.5);
      expect(c.planForm.end_time).toBe('10:45');
      expect(c.planError()).toBe('');

      c.bulkForm.start_time = '08:00';
      c.applyBulkPreset(2);
      expect(c.bulkForm.end_time).toBe('10:00');
      expect(c.bulkError()).toBe('');
    });

    it('needs a start time, and refuses to cross midnight', () => {
      c.planForm.start_time = '';
      c.applyPlanPreset(1);
      expect(c.planError()).toBe('Isi jam mulai dulu.');
      c.bulkForm.start_time = null as unknown as string;
      c.applyBulkPreset(1);
      expect(c.bulkError()).toBe('Isi jam mulai dulu.');
      c.planForm.start_time = '23:30';
      c.planForm.end_time = '';
      c.applyPlanPreset(1);
      expect(c.planError()).toBe('Sesi melewati tengah malam. Pilih jam mulai yang lebih awal.');
      expect(c.planForm.end_time).toBe('');
    });
  });

  // ── Single lesson ────────────────────────────
  describe('single lesson modal', () => {
    beforeEach(() => init());

    it('does not open without a schedulable student', () => {
      c.openCreate();
      expect(c.isPlanModalOpen).toBeFalse();
    });

    it('opens a blank add form', () => {
      c.selectStudent(1);
      c.planForm.start_time = '07:00';
      c.planError.set('old');
      c.openCreate();
      expect(c.isPlanModalOpen).toBeTrue();
      expect(c.editingPlan).toBeNull();
      expect(c.planForm).toEqual({ scheduled_date: '', start_time: '', end_time: '', status: 'planned' });
      expect(c.planError()).toBe('');
    });

    it('opens the edit form from a lesson', () => {
      c.selectStudent(1);
      const p = budi();
      c.openEdit(p);
      expect(c.isPlanModalOpen).toBeTrue();
      expect(c.editingPlan).toBe(p);
      expect(c.planForm).toEqual({ scheduled_date: '2026-11-12', start_time: '09:00', end_time: '11:00', status: 'planned' });
      c.openEdit({ ...p, start_time: null as unknown as string, end_time: null as unknown as string });
      expect(c.planForm.start_time).toBe('');
      expect(c.planForm.end_time).toBe('');
    });

    it('closes, except while saving', () => {
      c.selectStudent(1);
      c.openCreate();
      c.savingPlan.set(true);
      c.closePlanModal();
      expect(c.isPlanModalOpen).toBeTrue();
      c.savingPlan.set(false);
      c.closePlanModal();
      expect(c.isPlanModalOpen).toBeFalse();
    });

    describe('planQuota', () => {
      it('is null without a student, without a cost, or for a non-planned status', () => {
        expect(c.planQuota()).toBeNull();
        c.selectStudent(1);
        c.openCreate();
        expect(c.planQuota()).toBeNull();
        Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '11:00', status: 'completed' });
        expect(c.planQuota()).toBeNull();
      });

      it('compares a new lesson against what is free', () => {
        c.selectStudent(1);
        c.openCreate();
        Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '11:00' });
        expect(c.planQuota()).toEqual({ need: 2, avail: 3.5, over: false });
        c.planForm.end_time = '13:00';
        expect(c.planQuota()).toEqual({ need: 4, avail: 3.5, over: true });
      });

      it('gives an edited upcoming lesson back what it already holds', () => {
        c.selectStudent(1);
        c.openEdit(budi());
        expect(c.planQuota()).toEqual({ need: 2, avail: 5.5, over: false });
        c.planForm.end_time = '15:00';
        expect(c.planQuota()).toEqual({ need: 6, avail: 5.5, over: true });
      });

      it('skips an edit moved into the past or with no date', () => {
        c.selectStudent(1);
        c.openEdit(budi());
        c.planForm.scheduled_date = '';
        expect(c.planQuota()).toBeNull();
        c.planForm.scheduled_date = '2026-11-01';
        expect(c.planQuota()).toBeNull();
      });

      it('gives nothing back for a past or cancelled lesson moved forward', () => {
        c.selectStudent(1);
        const [, , , p104, p105] = budiPlans();
        c.openEdit(p104);
        c.planForm.scheduled_date = '2026-11-20';
        expect(c.planQuota()).toEqual({ need: 1, avail: 3.5, over: false });
        c.openEdit(p105);
        c.planForm.status = 'planned';
        expect(c.planQuota()).toEqual({ need: 1, avail: 3.5, over: false });
      });
    });

    describe('savePlan', () => {
      it('does nothing while saving or without a student', () => {
        Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '10:00' });
        c.savePlan();
        expect(c.planError()).toBe('');
        c.selectStudent(1);
        c.savingPlan.set(true);
        c.savePlan();
        expect(att.createLearningPlan).not.toHaveBeenCalled();
      });

      it('requires every field and a forward range', () => {
        c.selectStudent(1);
        c.openCreate();
        for (const form of [
          { scheduled_date: '', start_time: '09:00', end_time: '10:00' },
          { scheduled_date: '2026-11-20', start_time: '', end_time: '10:00' },
          { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '' },
        ]) {
          Object.assign(c.planForm, form);
          c.planError.set('');
          c.savePlan();
          expect(c.planError()).toBe('Isi tanggal, jam mulai, dan jam selesai.');
        }
        Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '10:00', end_time: '09:00' });
        c.savePlan();
        expect(c.planError()).toBe('Jam selesai harus setelah jam mulai.');
        expect(att.createLearningPlan).not.toHaveBeenCalled();
      });

      it('creates a planned lesson whatever the form status, then reloads', () => {
        c.selectStudent(1);
        c.openCreate();
        Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '10:00', status: 'completed' });
        c.savePlan();
        expect(att.createLearningPlan).toHaveBeenCalledOnceWith({
          student_id: 1, scheduled_date: '2026-11-20', start_time: '09:00', end_time: '10:00', status: 'planned',
        });
        expect(c.savingPlan()).toBeFalse();
        expect(c.isPlanModalOpen).toBeFalse();
        expect(c.notice()).toEqual({ text: 'Jadwal berhasil dibuat.', tone: 'ok' });
        expect(att.getLearningPlans).toHaveBeenCalledTimes(2);
      });

      it('explains a quota refusal in the student unit', () => {
        att.createLearningPlan.and.returnValue(fail({ available_hours: 1.5, requested_hours: 2 }, 409));
        c.selectStudent(1);
        c.openCreate();
        Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '11:00' });
        c.savePlan();
        expect(c.savingPlan()).toBeFalse();
        expect(c.isPlanModalOpen).toBeTrue();
        expect(c.planError()).toBe(
          'Kuota murid tidak cukup untuk jadwal ini: butuh 2 jam, yang masih bisa dijadwalkan 1,5 jam.');

        att.createLearningPlan.and.returnValue(fail({ available_hours: 'x' }, 409));
        c.savePlan();
        expect(c.planError()).toBe(
          'Kuota murid tidak cukup untuk jadwal ini: butuh 0 jam, yang masih bisa dijadwalkan 0 jam.');
      });

      it('shows other errors, or a default', () => {
        c.selectStudent(1);
        c.openCreate();
        Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '10:00' });
        att.createLearningPlan.and.returnValue(fail({ error: 'Instruktur sudah mengajar di jam itu' }, 409));
        c.savePlan();
        expect(c.planError()).toBe('Instruktur sudah mengajar di jam itu');
        att.createLearningPlan.and.returnValue(fail());
        c.savePlan();
        expect(c.planError()).toBe('Jadwal belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      });

      it('blocks an edit that needs more than is free', () => {
        c.selectStudent(1);
        c.openEdit(budi());
        c.planForm.end_time = '15:00';
        c.savePlan();
        expect(c.planError()).toBe(
          'Kuota murid tidak cukup: jadwal ini memakai 6 jam, yang masih bisa dijadwalkan 5,5 jam.');
        expect(att.updateLearningPlan).not.toHaveBeenCalled();
      });

      it('updates a lesson that fits', () => {
        c.selectStudent(1);
        c.openEdit(budi());
        c.planForm.end_time = '10:00';
        c.savePlan();
        expect(att.updateLearningPlan).toHaveBeenCalledOnceWith(101, {
          scheduled_date: '2026-11-12', start_time: '09:00', end_time: '10:00', status: 'planned',
        });
        expect(att.createLearningPlan).not.toHaveBeenCalled();
        expect(c.isPlanModalOpen).toBeFalse();
        expect(c.notice()).toEqual({ text: 'Jadwal berhasil diperbarui.', tone: 'ok' });
      });

      it('updates a lesson marked done without a quota check', () => {
        c.selectStudent(1);
        c.openEdit(budi());
        Object.assign(c.planForm, { end_time: '20:00', status: 'completed' });
        c.savePlan();
        expect(att.updateLearningPlan).toHaveBeenCalledOnceWith(101, jasmine.objectContaining({ status: 'completed' }));
      });

      it('keeps the modal open while the save is in flight', () => {
        const pending = new Subject<unknown>();
        att.createLearningPlan.and.returnValue(pending);
        c.selectStudent(1);
        c.openCreate();
        Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '10:00' });
        c.savePlan();
        expect(c.savingPlan()).toBeTrue();
        c.closePlanModal();
        expect(c.isPlanModalOpen).toBeTrue();
        fixture.detectChanges();
        expect(el().querySelector('.modal-footer .btn-primary')!.textContent).toContain('Menyimpan…');
        pending.next({});
        expect(c.isPlanModalOpen).toBeFalse();
      });
    });
  });

  // ── Delete ───────────────────────────────────
  describe('deletePlan', () => {
    beforeEach(() => {
      init();
      c.selectStudent(1);
    });

    it('asks first, and does nothing when declined', () => {
      const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
      c.deletePlan(budi());
      expect(confirmSpy).toHaveBeenCalledWith('Hapus jadwal Kamis, 12 Nov 2026 09:00–11:00?');
      expect(att.deleteLearningPlan).not.toHaveBeenCalled();
      c.deletePlan(budiPlans()[2]);
      expect(confirmSpy.calls.mostRecent().args[0]).toContain(
        'Sesi yang sudah berjalan tetap tercatat; hanya jadwalnya yang dihapus.');
    });

    it('removes the lesson from the list', () => {
      spyOn(window, 'confirm').and.returnValue(true);
      c.plansError.set('old');
      c.deletePlan(budi());
      expect(att.deleteLearningPlan).toHaveBeenCalledOnceWith(101);
      expect(c.busyPlanId()).toBeNull();
      expect(c.plansError()).toBe('');
      expect(ids(c.plans())).not.toContain(101);
      expect(c.plans().length).toBe(6);
      expect(c.notice()).toEqual({ text: 'Jadwal dihapus.', tone: 'ok' });
    });

    it('ignores a second delete while one is in flight', () => {
      const confirmSpy = spyOn(window, 'confirm').and.returnValue(true);
      att.deleteLearningPlan.and.returnValue(new Subject());
      c.deletePlan(budi());
      expect(c.busyPlanId()).toBe(101);
      c.deletePlan(budiPlans()[1]);
      expect(confirmSpy).toHaveBeenCalledTimes(1);
      expect(att.deleteLearningPlan).toHaveBeenCalledTimes(1);
    });

    it('says why a delete failed, re-reads, and leaves scheduling open', () => {
      spyOn(window, 'confirm').and.returnValue(true);
      att.deleteLearningPlan.and.returnValue(fail({ error: 'Jadwal tidak ditemukan' }, 404));
      c.deletePlan(budi());
      expect(c.busyPlanId()).toBeNull();
      expect(att.getLearningPlans).toHaveBeenCalledTimes(2);
      expect(c.notice()).toEqual({ text: 'Jadwal tidak ditemukan', tone: 'warn' });
      expect(c.plansError()).toBe('');
      expect(c.canSchedule()).toBeTrue();
      fixture.detectChanges();
      const notice = el().querySelector('.page-notice') as HTMLElement;
      expect(notice.classList).toContain('is-warn');
      expect(notice.textContent).toContain('Jadwal tidak ditemukan');

      att.deleteLearningPlan.and.returnValue(fail());
      c.deletePlan(budi());
      expect(c.notice()).toEqual({ text: 'Jadwal belum terhapus. Periksa koneksi Anda, lalu coba lagi.', tone: 'warn' });
    });
  });

  // ── Recurring ────────────────────────────────
  describe('recurring', () => {
    beforeEach(() => init());

    /** Budi, Tue+Thu 09:00–10:00 from today to 2026-11-19. */
    function fillBudi(end = '10:00'): void {
      c.selectStudent(1);
      c.openBulk();
      c.toggleDay(4);
      c.toggleDay(2);
      Object.assign(c.bulkForm, { start_time: '09:00', end_time: end, to_date: '2026-11-19' });
    }

    it('does not open without a schedulable student', () => {
      c.openBulk();
      expect(c.isBulkModalOpen).toBeFalse();
    });

    it('opens with today as the start date', () => {
      c.selectStudent(1);
      c.bulkError.set('old');
      c.openBulk();
      expect(c.isBulkModalOpen).toBeTrue();
      expect(c.bulkForm).toEqual({ days: [], start_time: '', end_time: '', from_date: '2026-11-10', to_date: '' });
      expect(c.bulkError()).toBe('');
      expect(c.bulkConflict()).toBeNull();
    });

    it('closes and forgets the conflict, except while saving', () => {
      c.selectStudent(1);
      c.openBulk();
      c.bulkConflict.set({ payload: {} as never, dates: [], instructorDates: [], wouldCreate: 0 });
      c.savingBulk.set(true);
      c.closeBulkModal();
      expect(c.isBulkModalOpen).toBeTrue();
      c.savingBulk.set(false);
      c.closeBulkModal();
      expect(c.isBulkModalOpen).toBeFalse();
      expect(c.bulkConflict()).toBeNull();
    });

    it('toggles days, kept in order', () => {
      c.toggleDay(3);
      c.toggleDay(1);
      expect(c.bulkForm.days).toEqual([1, 3]);
      c.toggleDay(3);
      expect(c.bulkForm.days).toEqual([1]);
    });

    describe('bulkPreview', () => {
      it('is null without a student', () => {
        expect(c.bulkPreview()).toBeNull();
      });

      it('drops clashing dates, and fits the rest to the quota', () => {
        fillBudi();
        // 10, 12, 17, 19 Nov; the 12th clashes with 09:00–11:00 (08:00–09:00
        // only touches it) and the 17th's lesson is cancelled.
        expect(c.bulkPreview()).toEqual({
          unit: 'jam', perLesson: 1, available: 3.5, maxByQuota: 3,
          dates: 4, conflicts: 1, willCreate: 3, trimmed: 0, overQuota: false,
        });
      });

      it('trims the latest dates the quota cannot pay for', () => {
        fillBudi('11:00');
        expect(c.bulkPreview()).toEqual({
          unit: 'jam', perLesson: 2, available: 3.5, maxByQuota: 1,
          dates: 4, conflicts: 1, willCreate: 1, trimmed: 2, overQuota: true,
        });
      });

      it('does not count anything as trimmed before an hours slot is set', () => {
        fillBudi();
        Object.assign(c.bulkForm, { start_time: '', end_time: '' });
        expect(c.bulkPreview()).toEqual({
          unit: 'jam', perLesson: 0, available: 3.5, maxByQuota: 0,
          dates: 4, conflicts: 0, willCreate: 4, trimmed: 0, overQuota: false,
        });
      });

      it('knows a meetings maximum before the times are set', () => {
        c.selectStudent(2);
        c.openBulk();
        c.toggleDay(2);
        c.bulkForm.to_date = '2026-11-30';
        expect(c.bulkPreview()).toEqual({
          unit: 'pertemuan', perLesson: 0, available: 5, maxByQuota: 5,
          dates: 3, conflicts: 0, willCreate: 3, trimmed: 0, overQuota: false,
        });
      });

      it('never clashes with a lesson whose times do not parse', () => {
        att.getLearningPlans.and.returnValue(of({
          data: [plan(201, '2026-11-17', null as unknown as string, null as unknown as string, 'planned', 11, 2)],
        }));
        c.selectStudent(2);
        c.openBulk();
        c.toggleDay(2);
        Object.assign(c.bulkForm, { start_time: '09:00', end_time: '10:00', to_date: '2026-11-17' });
        const pv = c.bulkPreview()!;
        expect(pv.dates).toBe(2);
        expect(pv.conflicts).toBe(0);
        expect(pv.perLesson).toBe(1);
        expect(c.committed()).toBe(0);
      });

      it('is over quota when nothing is free', () => {
        c.selectStudent(3);
        Object.assign(c.bulkForm, { days: [2], start_time: '09:00', end_time: '10:00', from_date: '2026-11-10', to_date: '2026-11-17' });
        expect(c.bulkPreview()).toEqual({
          unit: 'jam', perLesson: 1, available: 0, maxByQuota: 0,
          dates: 2, conflicts: 0, willCreate: 0, trimmed: 2, overQuota: true,
        });
      });

      it('is over quota when one lesson costs more than is free', () => {
        c.selectStudent(1);
        c.openBulk();
        Object.assign(c.bulkForm, { start_time: '09:00', end_time: '13:00' });
        expect(c.bulkPreview()).toEqual({
          unit: 'jam', perLesson: 4, available: 3.5, maxByQuota: 0,
          dates: 0, conflicts: 0, willCreate: 0, trimmed: 0, overQuota: true,
        });
      });

      it('enumerates no dates for an inverted or overlong range, and maps Sunday to 7', () => {
        fillBudi();
        Object.assign(c.bulkForm, { from_date: '2026-11-19', to_date: '2026-11-10' });
        expect(c.bulkPreview()!.dates).toBe(0);
        Object.assign(c.bulkForm, { from_date: '2026-11-10', to_date: '2028-12-31' });
        expect(c.bulkPreview()!.dates).toBe(0);
        Object.assign(c.bulkForm, { days: [7], from_date: '2026-11-15', to_date: '2026-11-15' });
        expect(c.bulkPreview()!.dates).toBe(1);
        Object.assign(c.bulkForm, { days: [1, 2, 3, 4, 5, 6], from_date: '2026-11-15', to_date: '2026-11-15' });
        expect(c.bulkPreview()!.dates).toBe(0);
      });
    });

    describe('saveBulk', () => {
      it('validates the form in order', () => {
        c.selectStudent(1);
        c.openBulk();
        const expectError = (msg: string) => {
          c.bulkError.set('');
          c.saveBulk();
          expect(c.bulkError()).toBe(msg);
        };
        expectError('Pilih minimal satu hari.');
        c.toggleDay(2);
        expectError('Jam mulai dan jam selesai wajib diisi.');
        c.bulkForm.start_time = '09:00';
        expectError('Jam mulai dan jam selesai wajib diisi.');
        c.bulkForm.end_time = '08:00';
        expectError('Jam selesai harus setelah jam mulai.');
        c.bulkForm.end_time = '10:00';
        expectError('Rentang tanggal wajib diisi.');
        Object.assign(c.bulkForm, { from_date: '', to_date: '2026-11-30' });
        expectError('Rentang tanggal wajib diisi.');
        Object.assign(c.bulkForm, { from_date: '2026-11-30', to_date: '2026-11-10' });
        expectError('Tanggal akhir harus setelah tanggal mulai.');
        Object.assign(c.bulkForm, { from_date: '2026-11-10', to_date: '2028-12-31' });
        expectError('Rentang tanggal terlalu panjang (maksimal 2 tahun).');
        expect(att.bulkCreateLearningPlans).not.toHaveBeenCalled();
      });

      it('does nothing while saving', () => {
        fillBudi();
        c.savingBulk.set(true);
        c.saveBulk();
        expect(att.bulkCreateLearningPlans).not.toHaveBeenCalled();
      });

      it('creates the block and reports the result', () => {
        att.bulkCreateLearningPlans.and.returnValue(of({ created: 3, skipped: 1, skipped_instructor: 0, quota_limited: 0 }));
        fillBudi();
        c.saveBulk();
        expect(att.bulkCreateLearningPlans).toHaveBeenCalledOnceWith({
          student_id: 1, days_of_week: [2, 4], start_time: '09:00', end_time: '10:00',
          from_date: '2026-11-10', to_date: '2026-11-19', force: false,
        });
        expect(c.savingBulk()).toBeFalse();
        expect(c.isBulkModalOpen).toBeFalse();
        expect(c.bulkConflict()).toBeNull();
        expect(c.notice()).toEqual({
          text: '3 jadwal berhasil dibuat. 1 tanggal dilewati karena bentrok dengan jadwal lain murid ini.',
          tone: 'ok',
        });
        expect(att.getLearningPlans).toHaveBeenCalledTimes(2);
      });

      it('says how many were skipped and trimmed, as a warning', () => {
        att.bulkCreateLearningPlans.and.returnValue(of({ created: 2, skipped: 3, skipped_instructor: 1, quota_limited: 1 }));
        fillBudi();
        c.saveBulk();
        expect(c.notice()).toEqual({
          text: '2 jadwal berhasil dibuat. 2 tanggal dilewati karena bentrok dengan jadwal lain murid ini. ' +
            '1 tanggal dilewati karena instrukturnya sudah mengajar murid lain di jam itu. ' +
            '1 sesi tidak dibuat karena kuota murid tidak cukup.',
          tone: 'warn',
        });
      });

      it('warns when nothing was created', () => {
        att.bulkCreateLearningPlans.and.returnValue(of(null));
        fillBudi();
        c.saveBulk();
        expect(c.notice()).toEqual({ text: '0 jadwal berhasil dibuat.', tone: 'warn' });
      });

      it('sends student 0 when nobody is chosen', () => {
        Object.assign(c.bulkForm, { days: [2], start_time: '09:00', end_time: '10:00', from_date: '2026-11-10', to_date: '2026-11-17' });
        c.saveBulk();
        expect(att.bulkCreateLearningPlans.calls.mostRecent().args[0].student_id).toBe(0);
      });

      it('shows other errors, or a default', () => {
        fillBudi();
        att.bulkCreateLearningPlans.and.returnValue(fail({ error: 'Murid nonaktif' }, 409));
        c.saveBulk();
        expect(c.savingBulk()).toBeFalse();
        expect(c.bulkConflict()).toBeNull();
        expect(c.bulkError()).toBe('Murid nonaktif');
        att.bulkCreateLearningPlans.and.returnValue(fail());
        c.saveBulk();
        expect(c.bulkError()).toBe('Jadwal berulang belum dibuat. Periksa koneksi Anda, lalu coba lagi.');
      });
    });

    describe('conflicts', () => {
      const conflict409 = () => fail({
        conflicts: ['2026-11-12'], instructor_conflicts: ['2026-11-12'], would_create: 3,
      }, 409);

      it('keeps a 409 with the request that caused it, and retries it with force', () => {
        att.bulkCreateLearningPlans.and.returnValue(conflict409());
        fillBudi();
        c.saveBulk();
        expect(c.savingBulk()).toBeFalse();
        expect(c.isBulkModalOpen).toBeTrue();
        const conflict = c.currentConflict()!;
        expect(conflict).toEqual({
          payload: {
            student_id: 1, days_of_week: [2, 4], start_time: '09:00', end_time: '10:00',
            from_date: '2026-11-10', to_date: '2026-11-19',
          },
          dates: ['2026-11-12'], instructorDates: ['2026-11-12'], wouldCreate: 3,
        });
        expect(c.conflictQuotaNote(conflict)).toBe('');

        att.bulkCreateLearningPlans.and.returnValue(of({ created: 3, skipped: 1, skipped_instructor: 1 }));
        c.skipConflicts();
        expect(att.bulkCreateLearningPlans.calls.mostRecent().args[0]).toEqual({ ...conflict.payload, force: true });
        expect(c.isBulkModalOpen).toBeFalse();
        expect(c.bulkConflict()).toBeNull();
        expect(c.notice()).toEqual({
          text: '3 jadwal berhasil dibuat. 1 tanggal dilewati karena instrukturnya sudah mengajar murid lain di jam itu.',
          tone: 'ok',
        });
      });

      it('stops offering the retry once the form changes', () => {
        att.bulkCreateLearningPlans.and.returnValue(conflict409());
        fillBudi();
        c.saveBulk();
        c.bulkForm.end_time = '10:30';
        expect(c.bulkConflict()).not.toBeNull();
        expect(c.currentConflict()).toBeNull();
        c.skipConflicts();
        expect(att.bulkCreateLearningPlans).toHaveBeenCalledTimes(1);
      });

      it('does not retry while a save is in flight', () => {
        att.bulkCreateLearningPlans.and.returnValue(conflict409());
        fillBudi();
        c.saveBulk();
        c.savingBulk.set(true);
        c.skipConflicts();
        expect(att.bulkCreateLearningPlans).toHaveBeenCalledTimes(1);
      });

      it('defaults missing instructor dates and an unreadable count', () => {
        att.bulkCreateLearningPlans.and.returnValue(fail({ conflicts: ['2026-11-12'], would_create: 'x' }, 409));
        fillBudi();
        c.saveBulk();
        expect(c.bulkConflict()).toEqual(jasmine.objectContaining({ instructorDates: [], wouldCreate: 0 }));
      });

      it('notes when the quota will cut the retry short', () => {
        fillBudi();
        const conflict = { payload: {} as never, dates: [], instructorDates: [], wouldCreate: 5 };
        expect(c.conflictQuotaNote(conflict)).toBe(' Kuota hanya cukup untuk 3 di antaranya.');
        c.selectStudent(null);
        expect(c.conflictQuotaNote(conflict)).toBe('');
      });
    });
  });

  // ── Rendering ────────────────────────────────
  describe('rendering', () => {
    beforeEach(() => init());

    it('shows the summary and both tabs for an hours student', () => {
      c.selectStudent(1);
      fixture.detectChanges();
      const summary = el().querySelector('.student-summary')!.textContent!;
      expect(summary).toContain('Pak Andi');
      expect(summary).toContain('Mengemudi — Manual');
      expect(summary).toContain('8 jam');
      expect(summary).toContain('dari 10 jam');
      expect(summary).toContain('4,5 jam');
      expect(summary).toContain('3,5 jam');
      expect(summary).toContain('Aktif');
      expect(text()).toContain('Kuota dihitung per jam');
      const buttons = el().querySelectorAll('.header-actions button') as NodeListOf<HTMLButtonElement>;
      expect(Array.from(buttons).some(b => b.disabled)).toBeFalse();

      let rows = Array.from(el().querySelectorAll('tbody tr')) as HTMLElement[];
      expect(rows.length).toBe(4);
      expect(rows[0].textContent).toContain('Hari ini');
      expect(rows[0].textContent).toContain('13:00–14:30');
      expect(rows[0].textContent).toContain('1,5 jam');
      expect(rows[1].textContent).toContain('#99');
      expect(rows[3].textContent).toContain('Dibatalkan');
      expect(rows[3].querySelector('.status-pill')!.classList).toContain('is-muted');

      (el().querySelectorAll('.segment')[1] as HTMLButtonElement).click();
      fixture.detectChanges();
      expect(c.tab()).toBe('past');
      rows = Array.from(el().querySelectorAll('tbody tr')) as HTMLElement[];
      expect(rows.length).toBe(3);
      expect(rows[0].textContent).toContain('Selesai');
      expect(rows[2].textContent).toContain('Terlewat');
      expect(rows[2].querySelector('.status-pill')!.classList).toContain('is-warn');
    });

    it('shows empty tabs, the meetings hint and a dismissible notice', () => {
      c.selectStudent(2);
      c.notice.set({ text: 'Jadwal dihapus.', tone: 'ok' });
      fixture.detectChanges();
      expect(text()).toContain('Kuota dihitung per pertemuan');
      expect(text()).toContain('Belum ada jadwal mendatang.');
      (el().querySelectorAll('.segment')[1] as HTMLButtonElement).click();
      fixture.detectChanges();
      expect(text()).toContain('Belum ada jadwal yang sudah lewat.');

      expect(el().querySelector('.page-notice')!.textContent).toContain('Jadwal dihapus.');
      (el().querySelector('.notice-close') as HTMLButtonElement).click();
      fixture.detectChanges();
      expect(c.notice()).toBeNull();
      expect(el().querySelector('.page-notice')).toBeNull();
    });

    it('explains why an archived student cannot be booked', () => {
      c.selectStudent(3);
      fixture.detectChanges();
      expect(text()).toContain('Nonaktif');
      expect(text()).toContain('Murid ini nonaktif. Aktifkan kembali di menu Murid untuk menambah jadwal.');
    });

    it('shows a loading table while lessons are read', () => {
      att.getLearningPlans.and.returnValue(new Subject());
      c.selectStudent(1);
      fixture.detectChanges();
      expect(el().querySelector('tbody')!.textContent).toContain('Memuat…');
      expect(el().querySelector('.student-summary')!.textContent).toContain('…');
    });

    it('renders the add form with the quota hint, and the edit form with status', () => {
      c.selectStudent(2);
      c.openCreate();
      fixture.detectChanges();
      let modal = el().querySelector('.modal-content') as HTMLElement;
      expect(modal.textContent).toContain('Tambah jadwal');
      expect(modal.textContent).toContain('Murid: Citra');
      expect(modal.textContent).toContain('Isi jam mulai, lalu pilih durasi');
      expect(modal.querySelectorAll('.preset-btn').length).toBe(2);

      Object.assign(c.planForm, { scheduled_date: '2026-11-20', start_time: '09:00', end_time: '10:30' });
      fixture.detectChanges();
      expect(modal.textContent).toContain('1 jam 30 menit');
      expect(modal.textContent).toContain('dihitung 1 pertemuan');
      expect(modal.textContent).toContain('Jadwal ini memakai 1 pertemuan dari 5 pertemuan');

      c.selectStudent(1);
      c.openEdit(budi());
      c.planForm.end_time = '15:00';
      fixture.detectChanges();
      modal = el().querySelector('.modal-content') as HTMLElement;
      expect(modal.textContent).toContain('Ubah jadwal');
      expect(modal.querySelector('#jb-status')).not.toBeNull();
      expect(modal.textContent).toContain('Kuota tidak cukup: jadwal ini memakai 6 jam');
      expect(modal.textContent).toContain('Simpan perubahan');

      (modal.querySelector('.close-btn') as HTMLButtonElement).click();
      fixture.detectChanges();
      expect(c.isPlanModalOpen).toBeFalse();
      expect(el().querySelector('.modal-content')).toBeNull();
    });

    it('renders the recurring banner and a conflict', () => {
      c.selectStudent(1);
      c.openBulk();
      fixture.detectChanges();
      let modal = el().querySelector('.modal-content') as HTMLElement;
      expect(modal.textContent).toContain('Jadwal berulang');
      expect(modal.textContent).toContain('Isi jam mulai dan selesai untuk menghitung jumlah sesi.');
      expect(modal.textContent).toContain('Sisa kuota 8 jam dikurangi 4,5 jam yang sudah terjadwal.');

      const boxes = modal.querySelectorAll('.day-chip input') as NodeListOf<HTMLInputElement>;
      boxes[1].click(); // Sel
      boxes[3].click(); // Kam
      expect(c.bulkForm.days).toEqual([2, 4]);
      Object.assign(c.bulkForm, { start_time: '09:00', end_time: '11:00', to_date: '2026-11-19' });
      fixture.detectChanges();
      const banner = modal.querySelector('.quota-banner') as HTMLElement;
      expect(banner.classList).toContain('is-over');
      expect(banner.textContent).toContain('sesi 2 jam → maksimal');
      expect(banner.textContent).toContain('Rentang ini: 4 tanggal, 1 bentrok dengan jadwal murid ini');
      expect(banner.textContent).toContain('2 sesi melebihi kuota dan tidak akan dibuat');

      att.bulkCreateLearningPlans.and.returnValue(fail({
        conflicts: ['2026-11-12', '2026-11-19'], instructor_conflicts: ['2026-11-19'], would_create: 2,
      }, 409));
      c.saveBulk();
      fixture.detectChanges();
      modal = el().querySelector('.modal-content') as HTMLElement;
      const box = modal.querySelector('.conflict-box') as HTMLElement;
      expect(box.textContent).toContain('2 tanggal bentrok dengan jadwal yang sudah ada');
      expect(box.textContent).toContain('1 di antaranya');
      expect(box.textContent).toContain('Kam, 12 Nov 2026');
      expect(box.textContent).toContain('buat 2 jadwal lainnya? Kuota hanya cukup untuk 1 di antaranya.');
    });

    it('renders the meetings banner and the exhausted banner', () => {
      c.selectStudent(2);
      c.openBulk();
      fixture.detectChanges();
      expect(el().querySelector('.quota-banner')!.textContent).toContain('maksimal 5 sesi');

      c.students.update(list => list.map(s => (s.id === 1 ? { ...s, remaining_quota_hours: 4.5 } : s)));
      c.selectStudent(1);
      fixture.detectChanges();
      expect(el().querySelector('.quota-banner')!.textContent).toContain('Seluruh kuota murid sudah terjadwal');
    });
  });
});
