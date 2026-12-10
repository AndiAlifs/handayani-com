import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { CrmComponent } from './crm.component';
import { ApiService } from '../../core/services/api.service';
import { StudentCrm } from '../../core/models/student-crm.model';
import { Session } from '../../core/models/session.model';
import { Course } from '../../core/models/course.model';

const student = (over: Partial<StudentCrm>): StudentCrm => ({
  id: 1, name: 'Andi', phone: '0812', courseId: 1, courseName: 'Mengemudi — Manual',
  status: 'lead', progressScore: 0, notes: 'Tanya harga', source: 'manual',
  createdAt: '2026-10-05T10:00:00+08:00' as any, ...over,
});

const STUDENTS: StudentCrm[] = [
  student({ id: 1, name: 'Andi', status: 'lead', source: 'website' }),
  student({ id: 2, name: 'Budi', status: 'active', progressScore: 40, courseName: '' }),
  student({ id: 3, name: 'Cici', status: 'completed', progressScore: 100 }),
];

const course = (id: number, category: string, specifics: string): Course => ({
  id, category, programType: 'Reguler', specifics, duration: '', durationValue: 1, price: 0,
  registrationFee: 0, remarks: '', imageName: '',
});
const COURSES = [course(1, 'Mengemudi', 'Manual'), course(2, 'Menjahit', '')];

const session = (over: Partial<Session>): Session => ({
  id: 1, studentId: 2, studentName: 'Budi', instructorId: 5, instructorName: 'Pak Joko',
  courseId: 1, courseName: 'Mengemudi', startTime: '2026-10-28T09:00:00+08:00' as any,
  endTime: '2026-10-28T10:00:00+08:00' as any, status: 'completed', sessionNumber: 1, totalSessions: 10,
  ...over,
});
const SESSIONS = [session({ id: 1 }), session({ id: 2, status: 'scheduled', sessionNumber: 2 }), session({ id: 3, studentId: 3 })];

const httpErr = (msg?: string) =>
  throwError(() => (msg ? { status: 500, error: { error: msg } } : { status: 500, error: null }));

describe('CrmComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<CrmComponent>;
  let c: CrmComponent;
  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';

  function create(opts: { students?: any; courses?: any; sessions?: any } = {}) {
    api.getStudentsCrmForAdmin.and.returnValue('students' in opts ? opts.students : of(STUDENTS.map(s => ({ ...s }))));
    api.getCoursesForAdmin.and.returnValue('courses' in opts ? opts.courses : of(COURSES));
    api.getSessionsForAdmin.and.returnValue('sessions' in opts ? opts.sessions : of(SESSIONS));
    fixture = TestBed.createComponent(CrmComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', [
      'getStudentsCrmForAdmin', 'getCoursesForAdmin', 'getSessionsForAdmin', 'createStudentCrm',
      'updateStudentCrm', 'deleteStudentCrm',
    ]);
    TestBed.configureTestingModule({
      imports: [CrmComponent],
      providers: [{ provide: ApiService, useValue: api }],
    });
  });

  // ── Loading ──────────────────────────────────
  it('loads students (no fallback), courses and sessions, and fills the three columns', () => {
    create();
    expect(c.loading()).toBeFalse();
    expect(c.getStudentsByStatus('lead').map(s => s.name)).toEqual(['Andi']);
    expect(c.getStudentsByStatus('active').map(s => s.name)).toEqual(['Budi']);
    expect(c.getStudentsByStatus('completed').map(s => s.name)).toEqual(['Cici']);
    const columns = fixture.nativeElement.querySelectorAll('.kanban-column');
    expect(columns[0].textContent).toContain('Andi');
    expect(columns[0].textContent).toContain('Website');
    expect(columns[1].textContent).toContain('40%');
    expect(columns[1].textContent).toContain('—');
    expect(columns[2].textContent).toContain('Cici');
  });

  it('treats null reads as empty and shows each column empty state', () => {
    create({ students: of(null), courses: of(null), sessions: of(null) });
    expect(c.students()).toEqual([]);
    expect(c.courses()).toEqual([]);
    expect(c.sessions()).toEqual([]);
    expect(text()).toContain('Belum ada calon murid.');
    expect(text()).toContain('Belum ada murid aktif.');
    expect(text()).toContain('Belum ada murid yang lulus.');
  });

  it('a failed student read shows the load error and no sample cards', () => {
    create({ students: httpErr('x') });
    expect(c.loading()).toBeFalse();
    expect(c.students()).toEqual([]);
    expect(c.loadError()).toBe('Gagal memuat data CRM. Muat ulang halaman untuk mencoba lagi.');
    expect(fixture.nativeElement.querySelectorAll('.crm-card').length).toBe(0);
  });

  it('failed course and session reads each set their own load error', () => {
    create({ courses: httpErr() });
    expect(c.loadError()).toBe('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.');
    create({ sessions: httpErr() });
    expect(c.loadError()).toBe('Gagal memuat riwayat sesi. Muat ulang halaman untuk mencoba lagi.');
  });

  // ── Formatting ───────────────────────────────
  it('formatDate renders a short Indonesian date, or a dash when missing/invalid', () => {
    create();
    expect(c.formatDate(undefined)).toBe('—');
    expect(c.formatDate('not a date')).toBe('—');
    expect(c.formatDate('2026-10-05T10:00:00+08:00')).toMatch(/^5 Okt 2026$/);
  });

  it('formatDateTime renders date and time, a dash when missing, and the raw value when invalid', () => {
    create();
    expect(c.formatDateTime(undefined)).toBe('—');
    expect(c.formatDateTime('kemarin')).toBe('kemarin');
    const out = c.formatDateTime('2026-10-28T09:05:00+08:00');
    expect(out).toContain('28 Okt 2026');
    expect(out).toMatch(/09[.:]05/);
  });

  it('courseLabel joins category and specifics, skipping blanks', () => {
    create();
    expect(c.courseLabel(COURSES[0])).toBe('Mengemudi — Manual');
    expect(c.courseLabel(COURSES[1])).toBe('Menjahit');
  });

  // ── Modal ────────────────────────────────────
  it('openAdd starts a blank lead', () => {
    create();
    c.error.set('old');
    (fixture.nativeElement.querySelector('.header-actions .btn-primary') as HTMLElement).click();
    expect(c.editing).toBeNull();
    expect(c.error()).toBe('');
    expect(c.formData).toEqual({
      name: '', phone: '', courseId: undefined, courseName: '', status: 'lead', progressScore: 0, notes: '',
    });
    expect(c.isModalOpen).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Tambah murid');
  });

  it('openFollowUp copies the student into the form', () => {
    create();
    (fixture.nativeElement.querySelector('.btn-action') as HTMLElement).click();
    expect(c.editing!.name).toBe('Andi');
    expect(c.formData).toEqual(c.editing!);
    expect(c.formData).not.toBe(c.editing as any);
    fixture.detectChanges();
    expect(text()).toContain('Tindak lanjut — Andi');
  });

  it('closeModal closes, also from the overlay', () => {
    create();
    c.openAdd();
    fixture.detectChanges();
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.isModalOpen).toBeFalse();
  });

  it('onCourseChange keeps the denormalized courseName in step with courseId', () => {
    create();
    c.formData = { courseId: '2' as any };
    c.onCourseChange();
    expect(c.formData.courseName).toBe('Menjahit');
    c.formData.courseId = 99;
    c.onCourseChange();
    expect(c.formData.courseName).toBe('');
  });

  // ── Save ─────────────────────────────────────
  it('refuses to save without a name, or while saving', () => {
    create();
    c.formData = {};
    c.save();
    c.formData = { name: '  ' };
    c.save();
    c.formData = { name: 'X' };
    c.saving.set(true);
    c.save();
    expect(api.createStudentCrm).not.toHaveBeenCalled();
    expect(api.updateStudentCrm).not.toHaveBeenCalled();
  });

  it('creates with a trimmed name, numeric course id and progress, then closes and reloads', () => {
    create();
    api.createStudentCrm.and.returnValue(of(student({ id: 4 })));
    c.openAdd();
    c.formData = { ...c.formData, name: '  Dedi ', courseId: '1' as any, progressScore: '25' as any };
    c.save();
    expect(api.createStudentCrm).toHaveBeenCalledOnceWith(jasmine.objectContaining({
      name: 'Dedi', courseId: 1, progressScore: 25, status: 'lead',
    }));
    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeFalse();
    expect(api.getStudentsCrmForAdmin).toHaveBeenCalledTimes(2);
  });

  it('sends courseId 0 and progress 0 when they are blank', () => {
    create();
    api.createStudentCrm.and.returnValue(of(student({})));
    c.openAdd();
    c.formData = { ...c.formData, name: 'Eka', progressScore: '' as any };
    c.save();
    expect(api.createStudentCrm).toHaveBeenCalledOnceWith(jasmine.objectContaining({ courseId: 0, progressScore: 0 }));
  });

  it('a follow-up updates the student by its id', () => {
    create();
    api.updateStudentCrm.and.returnValue(of(STUDENTS[0]));
    c.openFollowUp(STUDENTS[0]);
    c.formData.status = 'active';
    c.formData.id = 99;
    c.save();
    // The changed field alone: the rest of the card as loaded would erase a
    // note a repeat website sign-up appended since.
    expect(api.updateStudentCrm).toHaveBeenCalledOnceWith({ id: 1, status: 'active' });
    expect(api.createStudentCrm).not.toHaveBeenCalled();
    expect(c.isModalOpen).toBeFalse();
  });

  it('a follow-up with no changes sends nothing and closes', () => {
    create();
    c.openFollowUp(STUDENTS[0]);
    c.save();
    expect(api.updateStudentCrm).not.toHaveBeenCalled();
    expect(c.isModalOpen).toBeFalse();
    expect(c.saving()).toBeFalse();
  });

  it('ignores a second save while one is in flight', () => {
    create();
    api.createStudentCrm.and.returnValue(new Subject<StudentCrm>());
    c.openAdd();
    c.formData.name = 'A';
    c.save();
    c.save();
    expect(api.createStudentCrm).toHaveBeenCalledTimes(1);
    expect(c.saving()).toBeTrue();
  });

  it('a failed save keeps the modal open with the server error (no echo), or a generic one', () => {
    create();
    api.updateStudentCrm.and.returnValue(httpErr('Nomor sudah terdaftar'));
    c.openFollowUp(STUDENTS[1]);
    c.formData.notes = 'Sudah ditelepon';
    c.save();
    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeTrue();
    expect(c.error()).toBe('Nomor sudah terdaftar');
    expect(api.getStudentsCrmForAdmin).toHaveBeenCalledTimes(1);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.modal-body .form-error').textContent).toContain('Nomor sudah terdaftar');

    api.updateStudentCrm.and.returnValue(httpErr());
    c.save();
    expect(c.error()).toBe('Data murid belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
  });

  // ── Delete ───────────────────────────────────
  it('remove asks first, deletes by id and reloads', () => {
    create();
    const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
    c.remove(STUDENTS[0]);
    expect(api.deleteStudentCrm).not.toHaveBeenCalled();
    confirmSpy.and.returnValue(true);
    api.deleteStudentCrm.and.returnValue(of(undefined));
    (fixture.nativeElement.querySelector('.btn-action.ghost') as HTMLElement).click();
    expect(confirmSpy).toHaveBeenCalledWith('Hapus "Andi" dari CRM? Catatan tindak lanjutnya ikut terhapus dan tidak bisa dikembalikan.');
    expect(api.deleteStudentCrm).toHaveBeenCalledOnceWith(1);
    expect(api.getStudentsCrmForAdmin).toHaveBeenCalledTimes(2);
  });

  it('a failed delete shows the error, or a generic one', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteStudentCrm.and.returnValue(httpErr('Punya sesi'));
    c.remove(STUDENTS[0]);
    expect(c.loadError()).toBe('Punya sesi');
    api.deleteStudentCrm.and.returnValue(httpErr());
    c.remove(STUDENTS[0]);
    expect(c.loadError()).toBe('Data murid belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
  });

  // ── Session history ──────────────────────────
  it('detailSessions is empty with no student open', () => {
    create();
    expect(c.detailSessions()).toEqual([]);
  });

  it('openDetail lists the sessions recorded against that CRM id', () => {
    create();
    const active = fixture.nativeElement.querySelectorAll('.kanban-column')[1];
    (active.querySelector('.btn-action.ghost') as HTMLElement).click();
    expect(c.detailStudent()!.id).toBe(2);
    expect(c.detailSessions().map(s => s.id)).toEqual([1, 2]);
    fixture.detectChanges();
    expect(text()).toContain('Riwayat sesi — Budi');
    expect(fixture.nativeElement.querySelectorAll('.modal-body tbody tr').length).toBe(2);
    expect(text()).toContain('Pak Joko');
  });

  it('a student with no sessions gets the explanatory empty state; closeDetail closes it', () => {
    create();
    c.openDetail(student({ id: 50, name: 'Baru' }));
    fixture.detectChanges();
    expect(text()).toContain('Belum ada sesi tercatat untuk murid ini.');
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.detailStudent()).toBeNull();
    c.openDetail(STUDENTS[2]);
    c.closeDetail();
    expect(c.detailStudent()).toBeNull();
  });
});
