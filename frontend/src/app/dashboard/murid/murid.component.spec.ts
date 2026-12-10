import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Observable, Subject, of, throwError } from 'rxjs';
import { MuridComponent } from './murid.component';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory, QuotaUnit } from '../../core/models/course-category.model';

// Local mirrors of the component's private row shapes.
interface Student {
  id: number;
  name: string;
  whatsapp: string;
  total_quota_hours: number;
  remaining_quota_hours: number;
  is_active: boolean;
  gender: string;
  meeting_point?: string;
  course_id?: number | null;
  instructor?: { id: number; full_name?: string; username?: string };
}

interface Session {
  id: number;
  check_in_time: string;
  check_out_time: string | null;
  deducted_hours: number;
  meeting_number: number;
  instructor_id: number;
  assigned_instructor_id: number | null;
  material_note?: string;
}

function course(id: number, category: string, specifics: string, durationValue: number): Course {
  return {
    id, category, specifics, durationValue,
    programType: '', duration: '', price: 0, registrationFee: 0, remarks: '', imageName: '',
  };
}

function category(id: number, name: string, quotaUnit: QuotaUnit, hoursPerMeeting = 1): CourseCategory {
  return {
    id, name, quotaUnit, hoursPerMeeting,
    nameEn: '', icon: '', tagline: '', taglineEn: '', imageName: '', sortOrder: id, isActive: true,
  };
}

const courses = (): Course[] => [
  course(1, 'Mengemudi', 'Manual', 10),
  course(2, 'Kelas', '', 8),
  course(3, 'Mengemudi Plus', 'Matic', 6),
  course(4, 'Mengemudi', 'Legacy', 0),
  course(5, 'Lainnya', 'X', 5), // no category row: unknown means hours
];

const categories = (): CourseCategory[] => [
  category(1, 'Mengemudi', 'jam', 1),
  category(2, 'Kelas', 'pertemuan'),
  category(3, 'Mengemudi Plus', 'jam', 1.5),
];

const instructors = () => [
  { id: 10, full_name: 'Pak Andi', course_ids: [1, 3] },
  { id: 11, username: 'sari', course_ids: [] as number[] },
  { id: 12, course_ids: [2] },
  { id: 13, full_name: 'Bu Rina' },
];

const students = (): Student[] => [
  {
    id: 1, name: 'Budi', whatsapp: '0812', total_quota_hours: 10, remaining_quota_hours: 8,
    is_active: true, gender: 'male', meeting_point: 'Kampus A', course_id: 1,
    instructor: { id: 10, full_name: 'Pak Andi' },
  },
  {
    id: 2, name: 'Citra', whatsapp: '0813', total_quota_hours: 8, remaining_quota_hours: 0,
    is_active: false, gender: 'female', course_id: 2, instructor: { id: 12, username: 'tono' },
  },
  {
    id: 3, name: 'Adi', whatsapp: '0814', total_quota_hours: 4, remaining_quota_hours: 4,
    is_active: true, gender: 'male', course_id: null,
  },
];

const fail = (msg?: string): Observable<never> =>
  throwError(() => ({ status: 500, error: msg ? { error: msg } : {} }));

describe('MuridComponent', () => {
  let att: jasmine.SpyObj<AttendanceService>;
  let content: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<MuridComponent>;
  let c: MuridComponent;

  beforeEach(() => {
    att = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'getStudents', 'getAdminInstructors', 'createStudent', 'updateStudent', 'adjustStudentQuota',
      'archiveStudent', 'getStudentSessions', 'getInstructorLoad', 'downloadStudentRoster',
    ]);
    content = jasmine.createSpyObj<ApiService>('ApiService', ['getCoursesForAdmin', 'getCourseCategoriesForAdmin']);
    att.getStudents.and.callFake(() => of({ data: students() }));
    att.getAdminInstructors.and.callFake(() => of({ data: instructors() }));
    att.createStudent.and.returnValue(of({}));
    att.updateStudent.and.returnValue(of({}));
    att.adjustStudentQuota.and.returnValue(of({}));
    att.archiveStudent.and.returnValue(of({}));
    att.getStudentSessions.and.returnValue(of({ data: [], total_sessions: 0, total_hours: 0 }));
    att.getInstructorLoad.and.returnValue(of({ data: [] }));
    content.getCoursesForAdmin.and.callFake(() => of(courses()));
    content.getCourseCategoriesForAdmin.and.callFake(() => of(categories()));

    TestBed.configureTestingModule({
      imports: [MuridComponent],
      providers: [
        { provide: AttendanceService, useValue: att },
        { provide: ApiService, useValue: content },
      ],
    });
  });

  /** Creates the component and runs ngOnInit through a first render. */
  function init(): void {
    fixture = TestBed.createComponent(MuridComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';

  // ── Loading ──────────────────────────────────
  describe('loading', () => {
    it('loads instructors, students, courses and categories and renders the roster', () => {
      init();
      expect(att.getAdminInstructors).toHaveBeenCalledTimes(1);
      expect(att.getStudents).toHaveBeenCalledTimes(1);
      expect(content.getCoursesForAdmin).toHaveBeenCalledTimes(1);
      expect(content.getCourseCategoriesForAdmin).toHaveBeenCalledTimes(1);
      expect(c.loading()).toBeFalse();
      expect(c.loadError()).toBe('');
      expect(c.students().map(s => s.name)).toEqual(['Budi', 'Citra', 'Adi']);
      expect(c.instructors().length).toBe(4);
      expect(c.courses().length).toBe(5);
      expect(c.categories().length).toBe(3);

      const rows = Array.from(fixture.nativeElement.querySelectorAll('tbody tr')) as HTMLElement[];
      expect(rows.length).toBe(3);
      expect(rows[0].textContent).toContain('Budi');
      expect(rows[0].textContent).toContain('Pak Andi');
      expect(rows[0].textContent).toContain('Mengemudi — Manual');
      expect(rows[0].textContent).toContain('8 / 10 jam');
      expect(rows[0].textContent).toContain('Nonaktifkan');
      expect(rows[1].textContent).toContain('0 / 8 pertemuan');
      expect(rows[1].textContent).toContain('tono');
      expect(rows[1].textContent).toContain('Aktifkan');
      expect(rows[2].textContent).toContain('—');
      // "Tambah Murid" is enabled once instructors exist.
      const add = fixture.nativeElement.querySelector('.btn-primary') as HTMLButtonElement;
      expect(add.disabled).toBeFalse();
    });

    it('treats null responses as empty lists and explains the empty instructor list', () => {
      att.getStudents.and.returnValue(of(null));
      att.getAdminInstructors.and.returnValue(of(null));
      content.getCoursesForAdmin.and.returnValue(of(null as unknown as Course[]));
      content.getCourseCategoriesForAdmin.and.returnValue(of(null as unknown as CourseCategory[]));
      init();
      expect(c.students()).toEqual([]);
      expect(c.instructors()).toEqual([]);
      expect(c.courses()).toEqual([]);
      expect(c.categories()).toEqual([]);
      expect(c.loadError()).toBe('Belum ada instruktur. Tambahkan instruktur dulu sebelum menambah murid.');
      fixture.detectChanges();
      expect(text()).toContain('Belum ada murid. Pilih Tambah murid untuk menambahkan yang pertama.');
      const add = fixture.nativeElement.querySelector('.btn-primary') as HTMLButtonElement;
      expect(add.disabled).toBeTrue();
    });

    it('stops loading when the student list fails', () => {
      att.getStudents.and.returnValue(fail('x'));
      init();
      expect(c.loading()).toBeFalse();
      expect(c.students()).toEqual([]);
    });

    it('says the student list failed instead of showing an empty roster', () => {
      att.getStudents.and.returnValue(fail());
      init();
      fixture.detectChanges();
      expect(text()).toContain('Gagal memuat daftar murid. Muat ulang halaman untuk mencoba lagi.');
      expect(text()).not.toContain('Belum ada murid');

      att.getStudents.and.returnValue(fail('Gagal mengambil data murid'));
      (c as any).loadStudents();
      expect(c.studentsError()).toBe('Gagal mengambil data murid');

      att.getStudents.and.returnValue(of({ data: [] }));
      (c as any).loadStudents();
      fixture.detectChanges();
      expect(c.studentsError()).toBe('');
      expect(text()).toContain('Belum ada murid');
    });

    it('says when the instructor list fails to load', () => {
      att.getAdminInstructors.and.returnValue(fail());
      init();
      expect(c.loadError()).toBe('Gagal memuat daftar instruktur. Muat ulang halaman untuk mencoba lagi.');
      fixture.detectChanges();
      expect(text()).toContain('Gagal memuat daftar instruktur.');
    });

    it('says when the courses fail to load, apart from the instructor message', () => {
      content.getCoursesForAdmin.and.returnValue(fail());
      init();
      expect(c.catalogError()).toBe('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.');
      // The instructor load sets and clears loadError on its own; sharing it
      // used to wipe this message.
      expect(c.loadError()).toBe('');
      fixture.detectChanges();
      expect(text()).toContain('Gagal memuat daftar kursus.');
    });

    it('says when the categories fail to load', () => {
      content.getCourseCategoriesForAdmin.and.returnValue(fail());
      init();
      expect(c.catalogError()).toBe('Gagal memuat kategori kursus. Muat ulang halaman untuk mencoba lagi.');
    });
  });

  // ── Courses and quota units ──────────────────
  describe('courses and quota units', () => {
    beforeEach(() => init());

    it('labels courses, dropping an empty specifics', () => {
      expect(c.courseLabel(courses()[0])).toBe('Mengemudi — Manual');
      expect(c.courseLabel(courses()[1])).toBe('Kelas');
      expect(c.courseName(students()[0])).toBe('Mengemudi — Manual');
      expect(c.courseName(students()[2])).toBe('—');
    });

    it('resolves the quota unit through the course category', () => {
      expect(c.unitForCourse(null)).toBe('jam');
      expect(c.unitForCourse(undefined)).toBe('jam');
      expect(c.unitForCourse(1)).toBe('jam');
      expect(c.unitForCourse(2)).toBe('pertemuan');
      expect(c.unitForCourse(5)).toBe('jam'); // course without a category row
      expect(c.unitForCourse(999)).toBe('jam'); // unknown course
      expect(c.unitWord('pertemuan')).toBe('pertemuan');
      expect(c.unitWord('jam')).toBe('jam');
    });

    it('formats the quota column in the student unit', () => {
      expect(c.quotaText(students()[0])).toBe('8 / 10 jam');
      expect(c.quotaText(students()[1])).toBe('0 / 8 pertemuan');
      expect(c.quotaText(students()[2])).toBe('4 / 4 jam');
    });

    it('labels, steps and explains the quota field for the chosen course', () => {
      c.formData = { course_id: null };
      expect(c.quotaLabel()).toBe('Kuota (jam)');
      expect(c.quotaStep()).toBe(0.5);
      expect(c.quotaHint()).toBe('Kuota terpotong sesuai lama sesi, dihitung dari sesi dibuka sampai ditutup.');

      c.formData = { course_id: 2 };
      expect(c.quotaLabel()).toBe('Kuota (jumlah pertemuan)');
      expect(c.quotaStep()).toBe(1);
      expect(c.quotaHint()).toBe(
        'Dari kursus: 8 pertemuan. Setiap sesi yang ditutup instruktur memotong 1 pertemuan, berapa pun lamanya.');

      c.formData = { course_id: 1 };
      expect(c.quotaHint()).toBe(
        'Dari kursus: 10 pertemuan × 1 jam. Kuota terpotong sesuai lama sesi, dihitung dari sesi dibuka sampai ditutup.');

      c.formData = { course_id: 3 };
      expect(c.quotaHint()).toContain('Dari kursus: 6 pertemuan × 1,5 jam.');

      // A legacy course with no number gives only the rule.
      c.formData = { course_id: 4 };
      expect(c.quotaHint()).toBe('Kuota terpotong sesuai lama sesi, dihitung dari sesi dibuka sampai ditutup.');

      // A course whose category is missing is costed as hours, 1 per meeting.
      c.formData = { course_id: 5 };
      expect(c.quotaHint()).toContain('Dari kursus: 5 pertemuan × 1 jam.');
    });
  });

  // ── Instructors ──────────────────────────────
  describe('instructors', () => {
    beforeEach(() => init());

    it('names a student instructor by full name, username, or a dash', () => {
      expect(c.instructorName(students()[0])).toBe('Pak Andi');
      expect(c.instructorName(students()[1])).toBe('tono');
      expect(c.instructorName(students()[2])).toBe('—');
    });

    it('labels an instructor option by full name, username, or id', () => {
      const [i10, i11, i12] = instructors();
      expect(c.instructorLabel(i10)).toBe('Pak Andi');
      expect(c.instructorLabel(i11)).toBe('sari');
      expect(c.instructorLabel(i12)).toBe('#12');
    });

    it('offers every instructor without a course, and unmapped ones for any course', () => {
      c.formData = { course_id: null };
      expect(c.instructorsForCourse().map(i => i.id)).toEqual([10, 11, 12, 13]);
      c.formData = { course_id: 1 };
      expect(c.instructorsForCourse().map(i => i.id)).toEqual([10, 11, 13]);
      c.formData = { course_id: 2 };
      expect(c.instructorsForCourse().map(i => i.id)).toEqual([11, 12, 13]);
      c.formData = { course_id: '3' }; // a select can hand back a string
      expect(c.instructorsForCourse().map(i => i.id)).toEqual([10, 11, 13]);
    });

    it('looks instructors up by id for the history table', () => {
      expect(c.instructorNameById(10)).toBe('Pak Andi');
      expect(c.instructorNameById(12)).toBe('#12');
      expect(c.instructorNameById(99)).toBe('—');
      expect(c.instructorNameById(null)).toBe('—');
    });
  });

  // ── Add / edit modal ─────────────────────────
  describe('modal', () => {
    beforeEach(() => init());

    it('opens the add form with defaults and renders it', () => {
      c.openAddModal();
      expect(c.editing).toBeNull();
      expect(c.isModalOpen).toBeTrue();
      expect(c.formData).toEqual({ gender: 'male', total_quota_hours: 24, instructor_id: 10, course_id: null });
      fixture.detectChanges();
      expect(text()).toContain('Tambah murid');
      expect(text()).toContain('Pilih kursus dulu untuk menyaring instruktur yang relevan.');
      expect(text()).toContain('Kuota terpotong sesuai lama sesi');
      expect(text()).toContain('Simpan murid');
    });

    it('opens the add form with no instructor when none exist', () => {
      c.instructors.set([]);
      c.openAddModal();
      expect(c.formData.instructor_id).toBeUndefined();
    });

    it('opens the edit form from a student and warns when the instructor changes', () => {
      const s = students()[0];
      c.openEditModal(s);
      expect(c.editing).toBe(s);
      expect(c.formData).toEqual({
        name: 'Budi', whatsapp: '0812', gender: 'male', meeting_point: 'Kampus A',
        instructor_id: 10, course_id: 1, remaining_quota_hours: 8,
      });
      fixture.detectChanges();
      expect(text()).toContain('Ubah data murid');
      expect(text()).toContain('Hanya instruktur yang mengajar kursus ini.');
      expect(text()).toContain('Sisa kuota (jam)');
      expect(text()).not.toContain('ikut pindah ke instruktur baru');

      c.formData.instructor_id = 11;
      fixture.detectChanges();
      expect(text()).toContain('Jadwal belajar murid ini yang akan datang ikut pindah ke instruktur baru.');
    });

    it('fills blanks for a student without meeting point, instructor or course', () => {
      c.openEditModal(students()[2]);
      expect(c.formData.meeting_point).toBe('');
      expect(c.formData.instructor_id).toBeUndefined();
      expect(c.formData.course_id).toBeNull();
    });

    it('warns when no instructor teaches the chosen course', () => {
      c.instructors.set([{ id: 10, full_name: 'Pak Andi', course_ids: [1] }]);
      c.openAddModal();
      c.formData.course_id = 2;
      c.onCourseChange();
      expect(c.formData.instructor_id).toBeUndefined();
      fixture.detectChanges();
      expect(text()).toContain('Belum ada instruktur yang dipetakan ke kursus ini.');
    });

    it('closes', () => {
      c.openAddModal();
      c.closeModal();
      expect(c.isModalOpen).toBeFalse();
    });
  });

  describe('onCourseChange', () => {
    beforeEach(() => init());

    it('swaps in an allowed instructor and prefills the course quota while adding', () => {
      c.openAddModal();
      c.formData.course_id = 2;
      c.onCourseChange();
      expect(c.formData.instructor_id).toBe(11);
      expect(c.formData.total_quota_hours).toBe(8);

      c.formData.course_id = 3;
      c.onCourseChange();
      expect(c.formData.instructor_id).toBe(11); // still allowed: unrestricted
      expect(c.formData.total_quota_hours).toBe(9); // 6 meetings × 1.5 h
    });

    it('keeps the quota when the course has no number', () => {
      c.openAddModal();
      c.formData.course_id = 4;
      c.onCourseChange();
      expect(c.formData.total_quota_hours).toBe(24);
      expect(c.formData.instructor_id).toBe(11); // Pak Andi is not mapped to course 4
    });

    it('keeps the last quota when the course is cleared', () => {
      c.openAddModal();
      c.formData.course_id = 2;
      c.onCourseChange();
      c.formData.course_id = null;
      c.onCourseChange();
      expect(c.formData.total_quota_hours).toBe(8);
      expect(c.formData.instructor_id).toBe(11); // still allowed with no course
    });

    it('never touches the quota while editing', () => {
      c.openEditModal(students()[0]);
      c.formData.course_id = 2;
      c.onCourseChange();
      expect(c.formData.instructor_id).toBe(11);
      expect(c.formData.total_quota_hours).toBeUndefined();
      expect(c.formData.remaining_quota_hours).toBe(8);
    });
  });

  // ── Saving ───────────────────────────────────
  describe('saveStudent (create)', () => {
    beforeEach(() => init());

    it('does nothing while a save is in flight', () => {
      c.openAddModal();
      c.saving.set(true);
      c.saveStudent();
      expect(att.createStudent).not.toHaveBeenCalled();
    });

    it('posts the new student and reloads the list', () => {
      c.openAddModal();
      Object.assign(c.formData, {
        name: 'Eka', whatsapp: '0815', instructor_id: '11', total_quota_hours: '12', course_id: '2',
      });
      c.saveStudent();
      expect(att.createStudent).toHaveBeenCalledOnceWith({
        name: 'Eka', instructor_id: 11, total_quota_hours: 12, whatsapp: '0815',
        gender: 'male', meeting_point: '', course_id: 2,
      });
      expect(c.saving()).toBeFalse();
      expect(c.isModalOpen).toBeFalse();
      expect(att.getStudents).toHaveBeenCalledTimes(2);
    });

    it('sends a null course and keeps a meeting point', () => {
      c.openAddModal();
      Object.assign(c.formData, { name: 'Eka', whatsapp: '0815', meeting_point: 'Pasar' });
      c.saveStudent();
      expect(att.createStudent.calls.mostRecent().args[0]).toEqual(jasmine.objectContaining({
        meeting_point: 'Pasar', course_id: null, instructor_id: 10, total_quota_hours: 24,
      }));
    });

    it('shows the gateway error and keeps the modal open', () => {
      att.createStudent.and.returnValue(fail('Nomor WhatsApp sudah dipakai'));
      c.openAddModal();
      c.saveStudent();
      expect(c.saving()).toBeFalse();
      expect(c.isModalOpen).toBeTrue();
      expect(c.error()).toBe('Nomor WhatsApp sudah dipakai');
      fixture.detectChanges();
      expect(text()).toContain('Nomor WhatsApp sudah dipakai');
    });

    it('falls back to a generic error', () => {
      att.createStudent.and.returnValue(fail());
      c.openAddModal();
      c.saveStudent();
      expect(c.error()).toBe('Data murid belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    });
  });

  describe('saveStudent (edit)', () => {
    beforeEach(() => init());

    it('updates the profile only when the quota is unchanged, sending 0 for no course', () => {
      c.openEditModal(students()[0]);
      c.formData.course_id = null;
      c.formData.meeting_point = '';
      c.saveStudent();
      expect(att.updateStudent).toHaveBeenCalledOnceWith(1, {
        name: 'Budi', whatsapp: '0812', gender: 'male', meeting_point: '', instructor_id: 10, course_id: 0,
      });
      expect(att.adjustStudentQuota).not.toHaveBeenCalled();
      expect(att.createStudent).not.toHaveBeenCalled();
      expect(c.saving()).toBeFalse();
      expect(c.isModalOpen).toBeFalse();
      expect(att.getStudents).toHaveBeenCalledTimes(2);
    });

    it('adjusts the quota after the profile when the balance changed', () => {
      c.openEditModal(students()[0]);
      c.formData.remaining_quota_hours = '12';
      c.formData.course_id = '3';
      c.saveStudent();
      expect(att.updateStudent.calls.mostRecent().args[1]).toEqual(jasmine.objectContaining({ course_id: 3 }));
      expect(att.adjustStudentQuota).toHaveBeenCalledOnceWith(1, 12);
      expect(c.isModalOpen).toBeFalse();
    });

    it('ignores an unparseable quota', () => {
      c.openEditModal(students()[0]);
      c.formData.remaining_quota_hours = 'abc';
      c.saveStudent();
      expect(att.updateStudent).toHaveBeenCalled();
      expect(att.adjustStudentQuota).not.toHaveBeenCalled();
    });

    it('does not adjust the quota when the profile fails, and still refreshes', () => {
      att.updateStudent.and.returnValue(fail('Instruktur tidak valid'));
      c.openEditModal(students()[0]);
      c.formData.remaining_quota_hours = 3;
      c.saveStudent();
      expect(att.adjustStudentQuota).not.toHaveBeenCalled();
      expect(c.saving()).toBeFalse();
      expect(c.isModalOpen).toBeTrue();
      expect(c.error()).toBe('Instruktur tidak valid');
      expect(att.getStudents).toHaveBeenCalledTimes(2);
    });

    it('falls back to a generic update error when the quota call fails', () => {
      att.adjustStudentQuota.and.returnValue(fail());
      c.openEditModal(students()[0]);
      c.formData.remaining_quota_hours = 3;
      c.saveStudent();
      expect(att.adjustStudentQuota).toHaveBeenCalledOnceWith(1, 3);
      expect(c.error()).toBe('Perubahan data murid belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    });
  });

  // ── Archive / reactivate ─────────────────────
  describe('archive and reactivate', () => {
    beforeEach(() => init());

    it('does nothing when the archive is not confirmed', () => {
      const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
      c.archiveStudent(students()[0]);
      expect(confirmSpy).toHaveBeenCalledWith('Nonaktifkan "Budi"? Sesi baru tidak bisa dibuka untuk murid ini. Anda bisa mengaktifkannya lagi kapan saja.');
      expect(att.archiveStudent).not.toHaveBeenCalled();
    });

    it('archives and reloads', () => {
      spyOn(window, 'confirm').and.returnValue(true);
      c.archiveStudent(students()[0]);
      expect(att.archiveStudent).toHaveBeenCalledOnceWith(1);
      expect(att.getStudents).toHaveBeenCalledTimes(2);
    });

    it('reports an archive failure', () => {
      spyOn(window, 'confirm').and.returnValue(true);
      att.archiveStudent.and.returnValue(fail('Tidak boleh'));
      c.archiveStudent(students()[0]);
      expect(c.loadError()).toBe('Tidak boleh');
      att.archiveStudent.and.returnValue(fail());
      c.archiveStudent(students()[0]);
      expect(c.loadError()).toBe('Murid belum dinonaktifkan. Periksa koneksi Anda, lalu coba lagi.');
    });

    it('does nothing when the reactivate prompt is cancelled', () => {
      const promptSpy = spyOn(window, 'prompt').and.returnValue(null);
      c.reactivateStudent(students()[1]);
      expect(promptSpy).toHaveBeenCalledWith('Aktifkan kembali "Citra" dengan sisa kuota berapa pertemuan?', '1');
      expect(att.adjustStudentQuota).not.toHaveBeenCalled();
      expect(c.loadError()).toBe('');
    });

    it('refuses a non-number or non-positive quota', () => {
      const promptSpy = spyOn(window, 'prompt');
      for (const raw of ['abc', '0', '-2']) {
        c.loadError.set('');
        promptSpy.and.returnValue(raw);
        c.reactivateStudent(students()[1]);
        expect(c.loadError()).toBe('Masukkan angka kuota lebih besar dari 0.');
      }
      expect(att.adjustStudentQuota).not.toHaveBeenCalled();
    });

    it('tops up the quota and reloads', () => {
      const promptSpy = spyOn(window, 'prompt').and.returnValue('3');
      c.reactivateStudent(students()[2]);
      expect(promptSpy.calls.mostRecent().args[0]).toContain('berapa jam?');
      expect(att.adjustStudentQuota).toHaveBeenCalledOnceWith(3, 3);
      expect(att.getStudents).toHaveBeenCalledTimes(2);
    });

    it('reports a reactivate failure', () => {
      spyOn(window, 'prompt').and.returnValue('2');
      att.adjustStudentQuota.and.returnValue(fail('Kuota ditolak'));
      c.reactivateStudent(students()[1]);
      expect(c.loadError()).toBe('Kuota ditolak');
      att.adjustStudentQuota.and.returnValue(fail());
      c.reactivateStudent(students()[1]);
      expect(c.loadError()).toBe('Murid belum diaktifkan. Periksa koneksi Anda, lalu coba lagi.');
    });
  });

  // ── Session history ──────────────────────────
  describe('history', () => {
    const sessions = (): Session[] => [
      {
        id: 1, check_in_time: '2026-11-03T09:00:00+08:00', check_out_time: '2026-11-03T10:35:00+08:00',
        deducted_hours: 1.5, meeting_number: 2, instructor_id: 11, assigned_instructor_id: 10,
        material_note: 'Parkir mundur',
      },
      {
        id: 2, check_in_time: '2026-11-05T09:00:00+08:00', check_out_time: null,
        deducted_hours: 0, meeting_number: 0, instructor_id: 10, assigned_instructor_id: null,
      },
    ];

    beforeEach(() => init());

    it('loads and renders a student session history', () => {
      att.getStudentSessions.and.returnValue(of({ data: sessions(), total_sessions: 1, total_hours: 1.5 }));
      c.openHistory(students()[0]);
      expect(att.getStudentSessions).toHaveBeenCalledOnceWith(1);
      expect(c.historyStudent()?.name).toBe('Budi');
      expect(c.historyRows().length).toBe(2);
      expect(c.historyTotals()).toEqual({ sessions: 1, deducted: 1.5 });
      expect(c.historyLoading()).toBeFalse();
      expect(c.historyError()).toBe('');
      expect(c.historyUnit()).toBe('jam');

      fixture.detectChanges();
      const modal = fixture.nativeElement.querySelector('.history-modal') as HTMLElement;
      expect(modal.textContent).toContain('Riwayat sesi — Budi');
      expect(modal.textContent).toContain('1 sesi selesai, memotong');
      expect(modal.textContent).toContain('1,5 jam');
      expect(modal.textContent).toContain('1 jam 35 menit');
      expect(modal.textContent).toContain('Pengganti');
      expect(modal.textContent).toContain('Parkir mundur');
      expect(modal.textContent).toContain('Berlangsung');
      expect(modal.textContent).toContain('sari');

      c.closeHistory();
      expect(c.historyStudent()).toBeNull();
      expect(c.historyUnit()).toBe('jam');
      fixture.detectChanges();
      expect(fixture.nativeElement.querySelector('.history-modal')).toBeNull();
    });

    it('reports the unit of a meetings student', () => {
      c.openHistory(students()[1]);
      expect(c.historyUnit()).toBe('pertemuan');
      fixture.detectChanges();
      expect(text()).toContain('Belum ada sesi untuk murid ini.');
    });

    it('defaults a bare response to empty totals', () => {
      att.getStudentSessions.and.returnValue(of(null));
      c.openHistory(students()[0]);
      expect(c.historyRows()).toEqual([]);
      expect(c.historyTotals()).toEqual({ sessions: 0, deducted: 0 });
    });

    it('shows the history error', () => {
      att.getStudentSessions.and.returnValue(fail('Murid tidak ditemukan'));
      c.openHistory(students()[0]);
      expect(c.historyLoading()).toBeFalse();
      expect(c.historyError()).toBe('Murid tidak ditemukan');
      fixture.detectChanges();
      expect(text()).toContain('Murid tidak ditemukan');
      att.getStudentSessions.and.returnValue(fail());
      c.openHistory(students()[0]);
      expect(c.historyError()).toBe('Gagal memuat riwayat sesi. Tutup jendela ini, lalu buka Riwayat lagi.');
    });

    it('flags a substitute only when the assigned instructor differs', () => {
      const [sub, own] = sessions();
      expect(c.isSubstitute(sub)).toBeTrue();
      expect(c.isSubstitute(own)).toBeFalse();
      expect(c.isSubstitute({ ...own, assigned_instructor_id: 10 })).toBeFalse();
    });

    it('formats session times and lengths', () => {
      expect(c.dateTimeText(null)).toBe('—');
      expect(c.dateTimeText('')).toBe('—');
      expect(c.dateTimeText('bukan tanggal')).toBe('bukan tanggal');
      const iso = '2026-11-03T09:05:00+08:00';
      // WITA, not the browser's zone (it used to follow the machine's).
      expect(c.dateTimeText(iso)).toBe('Sel, 3 Nov 2026, 09.05');
      expect(c.dateTimeText(iso)).toContain('2026');

      const base = sessions()[0];
      expect(c.sessionLength({ ...base, check_out_time: null })).toBe('Berlangsung');
      expect(c.sessionLength(base)).toBe('1 jam 35 menit');
      expect(c.sessionLength({ ...base, check_out_time: '2026-11-03T09:45:00+08:00' })).toBe('45 menit');
      expect(c.sessionLength({ ...base, check_out_time: '2026-11-03T08:00:00+08:00' })).toBe('0 menit');
      expect(c.amountText(1.5)).toBe('1,5');
    });
  });

  // ── Instructor workload ──────────────────────
  describe('instructor workload', () => {
    const load = () => [
      { instructor_id: 10, full_name: 'Pak Andi', username: 'andi', active_students: 3, sessions_this_month: 12 },
      { instructor_id: 11, full_name: '', username: 'sari', active_students: 1, sessions_this_month: 4 },
    ];

    beforeEach(() => init());

    it('loads the panel once, and renders it', () => {
      att.getInstructorLoad.and.returnValue(of({ data: load() }));
      c.toggleLoad();
      expect(c.showLoad()).toBeTrue();
      expect(att.getInstructorLoad).toHaveBeenCalledTimes(1);
      expect(c.instructorLoad().length).toBe(2);
      expect(c.loadLoading()).toBeFalse();
      fixture.detectChanges();
      const panel = fixture.nativeElement.querySelector('.load-panel') as HTMLElement;
      expect(panel.textContent).toContain('Pak Andi');
      expect(panel.textContent).toContain('sari');
      expect(panel.textContent).toContain('12');
      expect(text()).toContain('Tutup beban instruktur');

      c.toggleLoad();
      expect(c.showLoad()).toBeFalse();
      c.toggleLoad();
      expect(att.getInstructorLoad).toHaveBeenCalledTimes(1); // cached
    });

    it('treats a bare response as empty and shows the empty row', () => {
      att.getInstructorLoad.and.returnValue(of(null));
      c.toggleLoad();
      expect(c.instructorLoad()).toEqual([]);
      fixture.detectChanges();
      expect(text()).toContain('Belum ada instruktur.');
    });

    it('shows the panel error, then clears it on a successful retry', () => {
      att.getInstructorLoad.and.returnValue(fail('Server sibuk'));
      c.toggleLoad();
      expect(c.loadLoading()).toBeFalse();
      expect(c.loadPanelError()).toBe('Server sibuk');
      fixture.detectChanges();
      expect((fixture.nativeElement.querySelector('.load-panel') as HTMLElement).textContent).toContain('Server sibuk');

      c.toggleLoad();
      att.getInstructorLoad.and.returnValue(fail());
      c.toggleLoad();
      expect(c.loadPanelError()).toBe('Gagal memuat beban instruktur. Tutup panel ini, lalu buka lagi.');

      c.toggleLoad();
      att.getInstructorLoad.and.returnValue(of({ data: load() }));
      c.toggleLoad();
      expect(c.loadPanelError()).toBe('');
      expect(c.instructorLoad().length).toBe(2);
    });

    it('refetches after the roster changes while the panel is open', () => {
      att.getInstructorLoad.and.returnValue(of({ data: load() }));
      c.toggleLoad();
      spyOn(window, 'confirm').and.returnValue(true);
      c.archiveStudent(students()[0]);
      expect(att.getInstructorLoad).toHaveBeenCalledTimes(2);
      expect(c.instructorLoad().length).toBe(2);
    });

    it('only drops the counts when the panel is closed', () => {
      att.getInstructorLoad.and.returnValue(of({ data: load() }));
      c.toggleLoad();
      c.toggleLoad();
      spyOn(window, 'confirm').and.returnValue(true);
      c.archiveStudent(students()[0]);
      expect(c.instructorLoad()).toEqual([]);
      expect(att.getInstructorLoad).toHaveBeenCalledTimes(1);
    });

    it('does not start a second request while one is in flight', () => {
      const pending = new Subject<unknown>();
      att.getInstructorLoad.and.returnValue(pending);
      c.toggleLoad();
      expect(c.loadLoading()).toBeTrue();
      fixture.detectChanges();
      expect((fixture.nativeElement.querySelector('.load-panel') as HTMLElement).textContent).toContain('Memuat…');
      spyOn(window, 'confirm').and.returnValue(true);
      c.archiveStudent(students()[0]); // reload → invalidateLoad → fetchLoad
      expect(att.getInstructorLoad).toHaveBeenCalledTimes(1);
      pending.next({ data: load() });
      expect(c.instructorLoad().length).toBe(2);
    });
  });

  // ── Roster export ────────────────────────────
  describe('downloadRoster', () => {
    describe('with a mocked clock', () => {
      beforeEach(() => {
        jasmine.clock().install();
        jasmine.clock().mockDate(new Date(2026, 10, 3, 7, 30));
      });
      afterEach(() => jasmine.clock().uninstall());

      it('downloads the roster named after the local date and revokes the URL later', () => {
        init();
        const blob = new Blob(['x']);
        att.downloadStudentRoster.and.returnValue(of(blob));
        const create = spyOn(URL, 'createObjectURL').and.returnValue('blob:roster');
        const revoke = spyOn(URL, 'revokeObjectURL');
        const clicked: HTMLAnchorElement[] = [];
        spyOn(HTMLAnchorElement.prototype, 'click').and.callFake(function (this: HTMLAnchorElement) { clicked.push(this); });

        c.downloadRoster();
        expect(create).toHaveBeenCalledOnceWith(blob);
        expect(clicked.length).toBe(1);
        expect(clicked[0].download).toBe('roster-murid-2026-11-03.xlsx');
        expect(clicked[0].href).toBe('blob:roster');
        expect(c.downloadingRoster()).toBeFalse();
        expect(revoke).not.toHaveBeenCalled();
        jasmine.clock().tick(1000);
        expect(revoke).toHaveBeenCalledOnceWith('blob:roster');
      });
    });

    it('ignores a second click while downloading', () => {
      init();
      const pending = new Subject<Blob>();
      att.downloadStudentRoster.and.returnValue(pending);
      c.downloadRoster();
      expect(c.downloadingRoster()).toBeTrue();
      fixture.detectChanges();
      expect(text()).toContain('Mengunduh…');
      c.downloadRoster();
      expect(att.downloadStudentRoster).toHaveBeenCalledTimes(1);
    });

    it('reports a failed download', () => {
      init();
      att.downloadStudentRoster.and.returnValue(fail());
      c.downloadRoster();
      expect(c.downloadingRoster()).toBeFalse();
      expect(c.loadError()).toBe('Daftar murid belum terunduh. Periksa koneksi Anda, lalu coba lagi.');
    });
  });
});
