import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { SesiComponent } from './sesi.component';
import { ApiService } from '../../core/services/api.service';
import { AuthService, AuthUser } from '../../core/services/auth.service';
import { Session } from '../../core/models/session.model';
import { StudentCrm } from '../../core/models/student-crm.model';
import { Instructor } from '../../core/models/instructor.model';
import { Course } from '../../core/models/course.model';

const session = (over: Partial<Session>): Session => ({
  id: 1, studentId: 2, studentName: 'Budi', instructorId: 5, instructorName: 'Pak Joko',
  courseId: 1, courseName: 'Mengemudi — Manual', startTime: '2026-10-28T09:00:00' as any,
  endTime: '2026-10-28T10:30:00' as any, status: 'scheduled', sessionNumber: 3, totalSessions: 10,
  ...over,
});

const SESSIONS: Session[] = [
  session({ id: 1, status: 'scheduled', rawNotes: 'draft' }),
  session({
    id: 2, status: 'completed', instructorName: 'Bu Sari', rawNotes: 'Bagus',
    aiAnalysis: { strengths: ['Rem'], weaknesses: ['Tanjakan'], recommendedNextFocus: 'Parkir', upsellRecommendation: 'Paket SIM' },
  }),
  session({ id: 3, status: 'cancelled', studentName: 'Cici' }),
  session({
    id: 4, status: 'completed', studentName: 'Dedi',
    aiAnalysis: { strengths: [], weaknesses: [], recommendedNextFocus: 'Mundur' },
  }),
];

const STUDENTS: StudentCrm[] = [
  { id: 2, name: 'Budi', phone: '', courseId: 1, courseName: '', status: 'active', progressScore: 0, notes: '', createdAt: new Date() },
  { id: 6, name: 'Eka', phone: '', courseId: 0, courseName: '', status: 'lead', progressScore: 0, notes: '', createdAt: new Date() },
];

const INSTRUCTORS = [{ id: 5, name: 'Pak Joko' } as Instructor, { id: 8, name: 'Bu Sari' } as Instructor];

const course = (id: number, category: string, specifics: string): Course => ({
  id, category, programType: 'Reguler', specifics, duration: '', durationValue: 1, price: 0,
  registrationFee: 0, remarks: '', imageName: '',
});
const COURSES = [course(1, 'Mengemudi', 'Manual'), course(2, 'Menjahit', '')];

const httpErr = (msg?: string) =>
  throwError(() => (msg ? { status: 500, error: { error: msg } } : { status: 500, error: null }));

const manager: AuthUser = { id: 1, username: 'm', name: 'Manager', role: 'manager', isSuperAdmin: false };
const instructor: AuthUser = { id: 5, username: 'joko', name: 'Pak Joko', role: 'instructor', isSuperAdmin: false };

describe('SesiComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let user: AuthUser | null;
  let fixture: ComponentFixture<SesiComponent>;
  let c: SesiComponent;
  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';

  const auth = {
    currentUser: () => user,
    isManager: () => user?.role === 'manager',
    isAdmin: () => user?.role === 'manager',
  };

  function create(as: AuthUser | null = manager, opts: { sessions?: any; students?: any; courses?: any; instructors?: any } = {}) {
    user = as;
    const sessions = 'sessions' in opts ? opts.sessions : of(SESSIONS.map(s => ({ ...s })));
    api.getSessionsForAdmin.and.returnValue(sessions);
    api.getSessions.and.returnValue(sessions);
    api.getStudentsCrmForAdmin.and.returnValue('students' in opts ? opts.students : of(STUDENTS));
    api.getCoursesForAdmin.and.returnValue('courses' in opts ? opts.courses : of(COURSES));
    api.getInstructorSchedules.and.returnValue('instructors' in opts ? opts.instructors : of(INSTRUCTORS));
    fixture = TestBed.createComponent(SesiComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  /** Fills the form with a valid create. */
  function fillValid() {
    c.openAdd();
    c.form = {
      studentId: 2, instructorId: 5, courseId: 1, start: '2026-11-02T08:00', end: '2026-11-02T09:30',
      status: 'scheduled', sessionNumber: 4, totalSessions: 10,
    };
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', [
      'getSessionsForAdmin', 'getSessions', 'getStudentsCrmForAdmin', 'getCoursesForAdmin',
      'getInstructorSchedules', 'createSession', 'updateSession', 'deleteSession', 'analyzeSession',
    ]);
    TestBed.configureTestingModule({
      imports: [SesiComponent],
      providers: [
        { provide: ApiService, useValue: api },
        { provide: AuthService, useValue: auth },
      ],
    });
  });

  // ── Loading ──────────────────────────────────
  it('a manager reads sessions without the fallback, loads the pickers and sees every section', () => {
    create(manager);
    expect(api.getSessionsForAdmin).toHaveBeenCalledTimes(1);
    expect(api.getSessions).not.toHaveBeenCalled();
    expect(c.sessions.length).toBe(4);
    expect(c.students).toEqual(STUDENTS);
    expect(c.courses).toEqual(COURSES);
    expect(c.instructors).toEqual(INSTRUCTORS);

    expect(text()).toContain('Tambah sesi');
    expect(text()).toContain('Instruktur: Pak Joko');
    expect(text()).toContain('Sesi dibatalkan');
    expect(text()).toContain('Cici');
    expect(text()).toContain('Parkir');
    expect(fixture.nativeElement.querySelectorAll('.manage-actions').length).toBe(4);
  });

  it('an instructor reads with the offline fallback, sees only their sessions and no manager tools', () => {
    create(instructor);
    expect(api.getSessions).toHaveBeenCalledTimes(1);
    expect(api.getSessionsForAdmin).not.toHaveBeenCalled();
    expect(api.getStudentsCrmForAdmin).not.toHaveBeenCalled();
    expect(api.getCoursesForAdmin).not.toHaveBeenCalled();
    expect(api.getInstructorSchedules).not.toHaveBeenCalled();
    expect(c.sessions.map(s => s.id)).toEqual([1, 3, 4]);
    expect(text()).not.toContain('Tambah sesi');
    expect(fixture.nativeElement.querySelectorAll('.manage-actions').length).toBe(0);
  });

  it('with no signed-in user every session is shown', () => {
    create(null);
    expect(api.getSessions).toHaveBeenCalled();
    expect(c.sessions.length).toBe(4);
  });

  it('shows the empty states when there are no sessions', () => {
    create(manager, { sessions: of([]) });
    expect(text()).toContain('Tidak ada sesi mendatang.');
    expect(text()).toContain('Belum ada riwayat sesi.');
    expect(text()).not.toContain('Sesi dibatalkan');
  });

  it('a failed session read shows the page error and no sample cards', () => {
    create(manager, { sessions: httpErr() });
    expect(c.sessions).toEqual([]);
    expect(c.pageError).toBe('Gagal memuat sesi. Muat ulang halaman untuk mencoba lagi.');
    expect(text()).toContain('Gagal memuat sesi.');
    expect(fixture.nativeElement.querySelectorAll('.session-card').length).toBe(0);
  });

  it('null picker reads become empty lists', () => {
    create(manager, { students: of(null), courses: of(null), instructors: of(null) });
    expect(c.students).toEqual([]);
    expect(c.courses).toEqual([]);
    expect(c.instructors).toEqual([]);
  });

  it('failed picker reads surface for students and courses; instructors silently empty', () => {
    create(manager, { students: httpErr() });
    expect(c.pageError).toBe('Gagal memuat daftar murid CRM untuk formulir sesi. Muat ulang halaman untuk mencoba lagi.');
    create(manager, { courses: httpErr() });
    expect(c.pageError).toBe('Gagal memuat daftar kursus untuk formulir sesi. Muat ulang halaman untuk mencoba lagi.');
    create(manager, { instructors: httpErr() });
    expect(c.pageError).toBe('');
    expect(c.instructors).toEqual([]);
  });

  // ── Notes modal ──────────────────────────────
  it('selectSession opens the notes modal with the saved notes; closeModal clears it', () => {
    create();
    (fixture.nativeElement.querySelector('.session-card .btn-primary') as HTMLElement).click();
    expect(c.selectedSession!.id).toBe(1);
    expect(c.newNotes).toBe('draft');
    fixture.detectChanges();
    expect(text()).toContain('Isi catatan sesi');
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.selectedSession).toBeNull();
    expect(c.newNotes).toBe('');

    c.selectSession(SESSIONS[2]);
    expect(c.newNotes).toBe('');
  });

  it('a completed session opens as the analysis detail', () => {
    create();
    c.selectSession(c.sessions[1]);
    fixture.detectChanges();
    expect(text()).toContain('Detail sesi');
    expect(text()).toContain('Tanjakan');
    expect(text()).toContain('Paket SIM');
    c.selectSession(c.sessions[3]);
    fixture.detectChanges();
    expect(text()).not.toContain('Peluang penawaran tambahan');
  });

  it('submitNotes is a no-op with nothing selected or blank notes', () => {
    create();
    c.newNotes = 'x';
    c.submitNotes();
    c.selectSession(c.sessions[0]);
    c.newNotes = '   ';
    c.submitNotes();
    expect(api.analyzeSession).not.toHaveBeenCalled();
  });

  it('submitNotes sends the notes and swaps the analyzed session into the list', () => {
    create();
    const result = new Subject<Session>();
    api.analyzeSession.and.returnValue(result);
    c.selectSession(c.sessions[0]);
    c.newNotes = 'Sudah lancar';
    c.submitNotes();
    expect(api.analyzeSession).toHaveBeenCalledOnceWith(c.sessions[0], 'Sudah lancar');
    expect(c.isAnalyzing).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Menganalisis…');

    const updated = session({ id: 1, status: 'completed', rawNotes: 'Sudah lancar' });
    result.next(updated);
    expect(c.isAnalyzing).toBeFalse();
    expect(c.sessions[0]).toBe(updated);
    expect(c.selectedSession).toBe(updated);
    expect(c.newNotes).toBe('Sudah lancar');
  });

  it('submitNotes shows why a failed analysis did not save and keeps the notes', () => {
    create();
    api.analyzeSession.and.returnValue(throwError(() => ({ status: 403, error: { detail: 'Sesi ini milik instruktur lain. Anda hanya bisa menganalisis sesi Anda sendiri.' } })));
    c.selectSession(c.sessions[0]);
    c.newNotes = 'Sudah lancar';
    c.submitNotes();
    fixture.detectChanges();
    expect(c.isAnalyzing).toBeFalse();
    expect(c.analyzeError).toBe('Sesi ini milik instruktur lain. Anda hanya bisa menganalisis sesi Anda sendiri.');
    expect(c.newNotes).toBe('Sudah lancar');
    expect(c.selectedSession!.aiAnalysis).toEqual(c.sessions[0].aiAnalysis);
    expect(text()).toContain('Sesi ini milik instruktur lain. Anda hanya bisa menganalisis sesi Anda sendiri.');

    api.analyzeSession.and.returnValue(throwError(() => ({ status: 0 })));
    c.submitNotes();
    expect(c.analyzeError).toBe('Catatan belum berhasil dianalisis. Catatan Anda masih ada di kotak ini, jadi Anda bisa mencoba lagi.');
  });

  it('submitNotes tolerates a result that is not in the list and has no notes', () => {
    create();
    api.analyzeSession.and.returnValue(of(session({ id: 99, status: 'completed', rawNotes: undefined })));
    c.selectSession(c.sessions[0]);
    c.newNotes = 'Catatan';
    c.submitNotes();
    expect(c.sessions.map(s => s.id)).toEqual([1, 2, 3, 4]);
    expect(c.selectedSession!.id).toBe(99);
    expect(c.newNotes).toBe('');
  });

  // ── Formatting ───────────────────────────────
  it('formatDate and formatTime render Indonesian date and time', () => {
    create();
    // The gateway sends WITA offsets; shown in WITA whatever the browser's zone.
    expect(c.formatDate('2026-10-28T09:00:00+08:00')).toBe('Rabu, 28 Oktober 2026');
    expect(c.formatTime('2026-10-28T09:05:00+08:00')).toMatch(/^09[.:]05$/);
    // 00:30 WITA is still the previous day in WIB and UTC.
    expect(c.formatDate('2026-10-28T00:30:00+08:00')).toBe('Rabu, 28 Oktober 2026');
  });

  // ── Create / edit form ───────────────────────
  it('openAdd opens a blank form', () => {
    create();
    c.formError = 'old';
    (fixture.nativeElement.querySelector('.header-actions .btn-primary') as HTMLElement).click();
    expect(c.editingSession).toBeNull();
    expect(c.formError).toBe('');
    expect(c.form).toEqual({
      studentId: null, instructorId: null, courseId: null, start: '', end: '', status: 'scheduled',
      sessionNumber: 1, totalSessions: 10,
    });
    expect(c.isFormOpen).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Tambah sesi');
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.isFormOpen).toBeFalse();
  });

  it('openEdit re-reads the sessions and fills the form from the fresh row, not the stale one', () => {
    create();
    const stale = c.sessions[0];
    const fresh = session({ id: 1, status: 'completed', startTime: '2026-10-28T13:00:00' as any, endTime: '2026-10-28T14:00:00' as any });
    api.getSessionsForAdmin.and.returnValue(of([fresh]));
    c.openEdit(stale);
    expect(api.getSessionsForAdmin).toHaveBeenCalledTimes(2);
    expect(c.sessions).toEqual([fresh]);
    expect(c.editingSession).toBe(fresh);
    expect(c.form).toEqual({
      studentId: 2, instructorId: 5, courseId: 1, start: '2026-10-28T13:00', end: '2026-10-28T14:00',
      status: 'completed', sessionNumber: 3, totalSessions: 10,
    });
    expect(c.isFormOpen).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Ubah sesi');
  });

  it('openEdit blanks missing times', () => {
    create();
    api.getSessionsForAdmin.and.returnValue(of([session({ id: 1, startTime: undefined as any, endTime: '' as any })]));
    c.openEdit(c.sessions[0]);
    expect(c.form.start).toBe('');
    expect(c.form.end).toBe('');
  });

  it('openEdit reports a session that has since been deleted', () => {
    create();
    api.getSessionsForAdmin.and.returnValue(of(null as any));
    c.openEdit(SESSIONS[0]);
    expect(c.sessions).toEqual([]);
    expect(c.pageError).toBe('Sesi ini sudah tidak ada. Daftar sudah dimuat ulang.');
    expect(c.isFormOpen).toBeFalse();
  });

  it('openEdit reports a failed re-read and does not open the form', () => {
    create();
    api.getSessionsForAdmin.and.returnValue(httpErr());
    c.openEdit(SESSIONS[0]);
    expect(c.pageError).toBe('Data terbaru sesi ini belum bisa dimuat. Periksa koneksi Anda, lalu coba lagi.');
    expect(c.isFormOpen).toBeFalse();
  });

  it('closeForm closes the form', () => {
    create();
    c.isFormOpen = true;
    c.closeForm();
    expect(c.isFormOpen).toBeFalse();
  });

  it('onStudentChange fills the course from the student only when none is chosen', () => {
    create();
    c.openAdd();
    c.form.studentId = '2' as any;
    c.onStudentChange();
    expect(c.form.courseId).toBe(1);

    c.form.courseId = 2;
    c.onStudentChange();
    expect(c.form.courseId).toBe(2);

    c.form.courseId = null;
    c.form.studentId = 6; // no course of interest
    c.onStudentChange();
    expect(c.form.courseId).toBeNull();

    c.form.studentId = 404;
    c.onStudentChange();
    expect(c.form.courseId).toBeNull();
  });

  it('saveSession validates the time range before anything else', () => {
    create();
    fillValid();
    c.form.start = '';
    c.saveSession();
    expect(c.formError).toBe('Waktu selesai harus setelah waktu mulai.');
    fillValid();
    c.form.end = '';
    c.saveSession();
    expect(c.formError).toBe('Waktu selesai harus setelah waktu mulai.');
    fillValid();
    c.form.end = c.form.start;
    c.saveSession();
    expect(c.formError).toBe('Waktu selesai harus setelah waktu mulai.');
    expect(api.createSession).not.toHaveBeenCalled();
  });

  it('saveSession requires a known student, instructor and course', () => {
    create();
    for (const field of ['studentId', 'instructorId', 'courseId'] as const) {
      fillValid();
      c.form[field] = 404;
      c.saveSession();
      expect(c.formError).withContext(field).toBe('Pilih murid, instruktur, dan kursus.');
    }
    expect(api.createSession).not.toHaveBeenCalled();
  });

  it('creates a session with ids, denormalized names and full timestamps, then closes and reloads', () => {
    create();
    api.createSession.and.returnValue(of(session({ id: 9 })));
    fillValid();
    c.form.courseId = 2;
    c.saveSession();
    expect(api.createSession).toHaveBeenCalledOnceWith({
      studentId: 2, studentName: 'Budi', instructorId: 5, instructorName: 'Pak Joko',
      courseId: 2, courseName: 'Menjahit', startTime: '2026-11-02T08:00:00' as any,
      endTime: '2026-11-02T09:30:00' as any, status: 'scheduled', sessionNumber: 4, totalSessions: 10,
    });
    expect(c.saving).toBeFalse();
    expect(c.isFormOpen).toBeFalse();
    expect(api.getSessionsForAdmin).toHaveBeenCalledTimes(2);
  });

  it('coerces blank session numbers to 1 and joins the course label', () => {
    create();
    api.createSession.and.returnValue(of(session({})));
    fillValid();
    c.form.sessionNumber = '' as any;
    c.form.totalSessions = 0;
    c.saveSession();
    const payload = api.createSession.calls.mostRecent().args[0];
    expect(payload.sessionNumber).toBe(1);
    expect(payload.totalSessions).toBe(1);
    expect(payload.courseName).toBe('Mengemudi — Manual');
  });

  it('an edit updates by the edited id', () => {
    create();
    api.getSessionsForAdmin.and.returnValue(of(SESSIONS.map(s => ({ ...s }))));
    api.updateSession.and.returnValue(of(SESSIONS[0]));
    c.openEdit(SESSIONS[0]);
    c.form.end = '2026-10-28T11:00';
    c.saveSession();
    const [id, payload] = api.updateSession.calls.mostRecent().args;
    expect(id).toBe(1);
    expect(payload.endTime as any).toBe('2026-10-28T11:00:00');
    expect(api.createSession).not.toHaveBeenCalled();
    expect(c.isFormOpen).toBeFalse();
  });

  it('ignores a second save while one is in flight', () => {
    create();
    api.createSession.and.returnValue(new Subject<Session>());
    fillValid();
    c.saveSession();
    c.saveSession();
    expect(api.createSession).toHaveBeenCalledTimes(1);
    expect(c.saving).toBeTrue();
  });

  it('a failed save keeps the form open with the server error (no echo), or a generic one', () => {
    create();
    api.createSession.and.returnValue(httpErr('Instruktur bentrok'));
    fillValid();
    c.saveSession();
    expect(c.saving).toBeFalse();
    expect(c.isFormOpen).toBeTrue();
    expect(c.formError).toBe('Instruktur bentrok');
    expect(api.getSessionsForAdmin).toHaveBeenCalledTimes(1);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('form .form-error').textContent).toContain('Instruktur bentrok');

    api.createSession.and.returnValue(httpErr());
    c.saveSession();
    expect(c.formError).toBe('Sesi belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
  });

  // ── Delete ───────────────────────────────────
  it('deleteSession asks first, then removes the card once the gateway accepts it', () => {
    create();
    const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
    c.deleteSession(c.sessions[0]);
    expect(api.deleteSession).not.toHaveBeenCalled();

    confirmSpy.and.returnValue(true);
    api.deleteSession.and.returnValue(of(undefined));
    c.pageError = 'old';
    (fixture.nativeElement.querySelector('.manage-actions .danger') as HTMLElement).click();
    expect(confirmSpy).toHaveBeenCalledWith('Hapus sesi ke-3 milik "Budi"? Catatan dan analisis AI-nya ikut terhapus dan tidak bisa dikembalikan.');
    expect(api.deleteSession).toHaveBeenCalledOnceWith(1);
    expect(c.pageError).toBe('');
    expect(c.sessions.map(s => s.id)).toEqual([2, 3, 4]);
  });

  it('a failed delete keeps the card and shows the error, or a generic one', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteSession.and.returnValue(httpErr('Sudah selesai'));
    c.deleteSession(c.sessions[0]);
    expect(c.sessions.length).toBe(4);
    expect(c.pageError).toBe('Sudah selesai');
    api.deleteSession.and.returnValue(httpErr());
    c.deleteSession(c.sessions[0]);
    expect(c.pageError).toBe('Sesi belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
  });
});
