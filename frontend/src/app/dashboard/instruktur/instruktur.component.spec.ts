import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { InstrukturComponent } from './instruktur.component';
import { ApiService } from '../../core/services/api.service';
import { Instructor, InstructorInput, ScheduleSlot } from '../../core/models/instructor.model';
import { Course } from '../../core/models/course.model';

const course = (over: Partial<Course>): Course => ({
  id: 1, category: 'Mengemudi', programType: 'Reguler', specifics: 'Manual - Avanza',
  duration: '', durationValue: 10, price: 0, registrationFee: 0, remarks: '', imageName: '',
  ...over,
});

const COURSES: Course[] = [
  course({ id: 1, category: 'Mengemudi', specifics: 'Manual - Avanza' }),
  course({ id: 2, category: 'Menjahit', specifics: '' }),
  course({ id: 3, category: 'Komputer', specifics: 'Office' }),
];

const schedule = (): ScheduleSlot[] => [
  { day: 'Senin', timeSlot: '08:00', status: 'Tersedia' },
  { day: 'Selasa', timeSlot: '08:00', status: 'Budi' },
  { day: 'Senin', timeSlot: '10:00', status: 'Libur' },
  { day: 'Selasa', timeSlot: '10:00', status: '' },
];

const inst = (over: Partial<Instructor> = {}): Instructor => ({
  id: 7, name: 'Bambang', username: 'bambang', whatsapp: '0812111', gender: 'Laki-laki',
  age: 40, vehicle: 'Avanza', transmission: 'Matic', isPublic: true, courseIds: [1, 2],
  schedule: schedule(), ...over,
});

const httpErr = (msg?: string) =>
  throwError(() => (msg ? { status: 500, error: { error: msg } } : { status: 500, error: null }));

describe('InstrukturComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<InstrukturComponent>;
  let c: InstrukturComponent;

  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';

  function create(opts: { instructors?: any; courses?: any } = {}) {
    api.getInstructorSchedules.and.returnValue(
      'instructors' in opts ? opts.instructors : of([inst(), inst({ id: 8, name: 'Siti', isPublic: false, courseIds: [] })]),
    );
    api.getCoursesForAdmin.and.returnValue('courses' in opts ? opts.courses : of(COURSES));
    fixture = TestBed.createComponent(InstrukturComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', [
      'getInstructorSchedules', 'getCoursesForAdmin', 'createInstructor', 'updateInstructor',
      'deleteInstructor', 'updateInstructorSchedule',
    ]);
    TestBed.configureTestingModule({
      imports: [InstrukturComponent],
      providers: [{ provide: ApiService, useValue: api }],
    });
  });

  // ── Loading ──────────────────────────────────
  it('loads the roster and the courses on init and renders a card per instructor', () => {
    create();
    expect(api.getInstructorSchedules).toHaveBeenCalledTimes(1);
    expect(api.getCoursesForAdmin).toHaveBeenCalledTimes(1);
    expect(c.loading()).toBeFalse();
    expect(c.loadError()).toBe('');
    expect(c.instructors().map(i => i.name)).toEqual(['Bambang', 'Siti']);
    expect(c.courses().length).toBe(3);

    const cards = fixture.nativeElement.querySelectorAll('.instructor-card');
    expect(cards.length).toBe(2);
    expect(cards[0].textContent).toContain('Bambang');
    expect(cards[0].textContent).toContain('Mengemudi — Manual - Avanza, Menjahit');
    expect(cards[0].textContent).toContain('Tampil');
    expect(cards[1].textContent).toContain('Semua kursus');
    expect(cards[1].textContent).toContain('Disembunyikan');
  });

  it('treats a null roster and null course list as empty and shows the empty state', () => {
    create({ instructors: of(null), courses: of(null) });
    expect(c.instructors()).toEqual([]);
    expect(c.courses()).toEqual([]);
    expect(text()).toContain('Belum ada instruktur');
  });

  it('shows the load error and no sample rows when the roster read fails (no mock fallback)', () => {
    create({ instructors: httpErr('boom') });
    expect(c.loading()).toBeFalse();
    expect(c.instructors()).toEqual([]);
    expect(c.loadError()).toBe('Gagal memuat daftar instruktur. Muat ulang halaman untuk mencoba lagi.');
    expect(text()).toContain('Gagal memuat daftar instruktur');
    expect(fixture.nativeElement.querySelectorAll('.instructor-card').length).toBe(0);
  });

  it('reports a failed course read as a mapping load error', () => {
    create({ courses: httpErr() });
    expect(c.courses()).toEqual([]);
    expect(c.loadError()).toBe('Gagal memuat daftar kursus, jadi kursus yang diajar belum bisa dipilih. Muat ulang halaman untuk mencoba lagi.');
  });

  // ── Helpers ──────────────────────────────────
  it('courseLabel joins category and specifics, skipping blanks', () => {
    create();
    expect(c.courseLabel(COURSES[0])).toBe('Mengemudi — Manual - Avanza');
    expect(c.courseLabel(COURSES[1])).toBe('Menjahit');
  });

  it('taughtCourses covers unrestricted, mapped and unknown-id instructors', () => {
    create();
    expect(c.taughtCourses(inst({ courseIds: undefined }))).toBe('Semua kursus');
    expect(c.taughtCourses(inst({ courseIds: [] }))).toBe('Semua kursus');
    expect(c.taughtCourses(inst({ courseIds: [3, 1] }))).toBe('Mengemudi — Manual - Avanza, Komputer — Office');
    expect(c.taughtCourses(inst({ courseIds: [99] }))).toBe('—');
  });

  // ── Profile form ─────────────────────────────
  it('openAddModal resets the form to its defaults and opens it', () => {
    create();
    c.error.set('old');
    c.selectedCourseIds.set([1]);
    c.openAddModal();
    expect(c.editingInstructor).toBeNull();
    expect(c.error()).toBe('');
    expect(c.formData).toEqual(jasmine.objectContaining({
      name: '', username: '', password: '', whatsapp: '', gender: 'Laki-laki',
      transmission: 'Manual', vehicle: '', isPublic: true,
    }));
    expect(c.selectedCourseIds()).toEqual([]);
    expect(c.isFormOpen).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Tambah instruktur');
    expect(text()).toContain('Tanpa spasi. Dipakai untuk masuk ke aplikasi.');
    expect(fixture.nativeElement.querySelectorAll('.course-option').length).toBe(3);
  });

  it('openEditModal copies the instructor, blanks the password and copies the course ids', () => {
    create();
    const i = inst();
    c.openEditModal(i);
    expect(c.editingInstructor).toBe(i);
    expect(c.formData).toEqual({
      name: 'Bambang', username: 'bambang', password: '', whatsapp: '0812111',
      gender: 'Laki-laki', age: 40, vehicle: 'Avanza', transmission: 'Matic', isPublic: true,
    });
    expect(c.selectedCourseIds()).toEqual([1, 2]);
    c.toggleCourse(3);
    expect(i.courseIds).withContext('the instructor row is not mutated by the picker').toEqual([1, 2]);
    fixture.detectChanges();
    expect(text()).toContain('Ubah instruktur');
    expect(text()).toContain('Username tidak bisa diubah.');
    expect(text()).toContain('Kosongkan untuk tetap memakai kata sandi lama.');
  });

  it('openEditModal fills defaults for an instructor with missing optional fields', () => {
    create();
    c.openEditModal(inst({
      whatsapp: undefined, gender: '', transmission: '', isPublic: undefined, courseIds: undefined,
    }));
    expect(c.formData.whatsapp).toBe('');
    expect(c.formData.gender).toBe('Laki-laki');
    expect(c.formData.transmission).toBe('Manual');
    expect(c.formData.isPublic).toBeTrue();
    expect(c.selectedCourseIds()).toEqual([]);
  });

  it('closeForm closes the modal, also from the overlay', () => {
    create();
    c.openAddModal();
    fixture.detectChanges();
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.isFormOpen).toBeFalse();
    c.isFormOpen = true;
    c.closeForm();
    expect(c.isFormOpen).toBeFalse();
  });

  it('toggleCourse adds and removes ids; isCourseSelected reflects them', () => {
    create();
    c.openAddModal();
    fixture.detectChanges();
    const boxes = fixture.nativeElement.querySelectorAll('.course-option input') as NodeListOf<HTMLInputElement>;
    boxes[1].dispatchEvent(new Event('change'));
    expect(c.selectedCourseIds()).toEqual([2]);
    expect(c.isCourseSelected(2)).toBeTrue();
    c.toggleCourse(3);
    expect(c.selectedCourseIds()).toEqual([2, 3]);
    c.toggleCourse(2);
    expect(c.selectedCourseIds()).toEqual([3]);
    expect(c.isCourseSelected(2)).toBeFalse();
  });

  it('shows the no-courses hint in the form when there is nothing to map', () => {
    create({ courses: of([]) });
    c.openAddModal();
    fixture.detectChanges();
    expect(text()).toContain('Belum ada kursus untuk dipilih.');
  });

  // ── Save ─────────────────────────────────────
  it('creates an instructor with a trimmed payload, including the password, then closes and reloads', () => {
    create();
    api.createInstructor.and.returnValue(of(inst({ id: 9 })));
    c.openAddModal();
    c.formData = {
      ...c.formData, name: '  Dewi  ', username: ' dewi ', password: 'rahasia1', whatsapp: ' 0813 ',
      gender: 'Perempuan', age: '35' as any, vehicle: ' Brio ', transmission: 'Matic', isPublic: false,
    };
    c.toggleCourse(3);
    c.saveInstructor();

    expect(api.createInstructor).toHaveBeenCalledOnceWith({
      name: 'Dewi', username: 'dewi', whatsapp: '0813', gender: 'Perempuan', age: 35,
      vehicle: 'Brio', transmission: 'Matic', isPublic: false, courseIds: [3], password: 'rahasia1',
    });
    expect(api.updateInstructor).not.toHaveBeenCalled();
    expect(c.saving()).toBeFalse();
    expect(c.isFormOpen).toBeFalse();
    expect(api.getInstructorSchedules).toHaveBeenCalledTimes(2);
  });

  it('updates an instructor by id and leaves the password out when the box is blank', () => {
    create();
    api.updateInstructor.and.returnValue(of(inst()));
    c.openEditModal(inst());
    c.saveInstructor();
    const [id, payload] = api.updateInstructor.calls.mostRecent().args;
    expect(id).toBe(7);
    expect('password' in payload).toBeFalse();
    expect(payload.courseIds).toEqual([1, 2]);
    expect(api.createInstructor).not.toHaveBeenCalled();
    expect(c.isFormOpen).toBeFalse();
  });

  it('defaults every missing field when saving an empty form', () => {
    create();
    api.createInstructor.and.returnValue(of(inst()));
    c.formData = {};
    c.saveInstructor();
    const expected: InstructorInput = {
      name: '', username: '', whatsapp: '', gender: '', age: 0, vehicle: '',
      transmission: '', isPublic: true, courseIds: [],
    };
    expect(api.createInstructor).toHaveBeenCalledOnceWith(expected);
  });

  it('ignores a second save while one is in flight', () => {
    create();
    const pending = new Subject<Instructor>();
    api.createInstructor.and.returnValue(pending);
    c.openAddModal();
    c.saveInstructor();
    expect(c.saving()).toBeTrue();
    c.saveInstructor();
    expect(api.createInstructor).toHaveBeenCalledTimes(1);
    pending.next(inst());
    expect(c.saving()).toBeFalse();
  });

  it('a failed save keeps the modal open and shows the server error (no echo)', () => {
    create();
    api.createInstructor.and.returnValue(httpErr('Username sudah dipakai'));
    c.openAddModal();
    c.formData.name = 'X';
    c.saveInstructor();
    expect(c.saving()).toBeFalse();
    expect(c.isFormOpen).toBeTrue();
    expect(c.error()).toBe('Username sudah dipakai');
    expect(api.getInstructorSchedules).toHaveBeenCalledTimes(1);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.modal-body .form-error').textContent).toContain('Username sudah dipakai');
  });

  it('a failed save without a server message shows the generic error', () => {
    create();
    api.updateInstructor.and.returnValue(httpErr());
    c.openEditModal(inst());
    c.saveInstructor();
    expect(c.error()).toBe('Data instruktur belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    expect(c.isFormOpen).toBeTrue();
  });

  it('a failed save with no error object at all still shows the generic error', () => {
    create();
    api.updateInstructor.and.returnValue(throwError(() => undefined));
    c.openEditModal(inst());
    c.saveInstructor();
    expect(c.error()).toBe('Data instruktur belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
  });

  // ── Delete ───────────────────────────────────
  it('does nothing when the delete is not confirmed', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(false);
    c.deleteInstructor(inst());
    expect(window.confirm).toHaveBeenCalledWith('Hapus instruktur "Bambang"? Akunnya ikut dihapus, jadi dia tidak bisa masuk lagi.');
    expect(api.deleteInstructor).not.toHaveBeenCalled();
  });

  it('deletes by id and reloads the roster from the server', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteInstructor.and.returnValue(of(undefined));
    (fixture.nativeElement.querySelector('.btn-icon.delete') as HTMLElement).click();
    expect(api.deleteInstructor).toHaveBeenCalledOnceWith(7);
    expect(api.getInstructorSchedules).toHaveBeenCalledTimes(2);
  });

  it('a failed delete shows the server error, or a generic one', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteInstructor.and.returnValue(httpErr('Masih punya murid aktif'));
    c.deleteInstructor(inst());
    expect(c.loadError()).toBe('Masih punya murid aktif');
    expect(c.instructors().length).withContext('the row is not removed locally').toBe(2);

    api.deleteInstructor.and.returnValue(httpErr());
    c.deleteInstructor(inst());
    expect(c.loadError()).toBe('Instruktur belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
  });

  // ── Schedule grid ────────────────────────────
  it('days and timeSlots are empty without an open schedule', () => {
    create();
    expect(c.days()).toEqual([]);
    expect(c.timeSlots()).toEqual([]);
    expect(c.getSlotStatus('Senin', '08:00')).toBe('Tersedia');
  });

  it('openScheduleModal deep-clones the schedule and derives rows/columns from it', () => {
    create();
    const i = inst();
    c.error.set('old');
    c.editingCell = { day: 'x', timeSlot: 'y' };
    c.openScheduleModal(i);
    expect(c.isScheduleOpen).toBeTrue();
    expect(c.editingCell).toBeNull();
    expect(c.error()).toBe('');
    expect(c.days()).toEqual(['Senin', 'Selasa']);
    expect(c.timeSlots()).toEqual(['08:00', '10:00']);
    c.scheduleInstructor!.schedule[0].status = 'Changed';
    expect(i.schedule[0].status).toBe('Tersedia');

    fixture.detectChanges();
    expect(text()).toContain('Jadwal mingguan — Bambang');
    expect(fixture.nativeElement.querySelectorAll('.slot-cell').length).toBe(4);
    expect(fixture.nativeElement.querySelector('.slot-cell.slot-holiday')).not.toBeNull();
    expect(fixture.nativeElement.querySelector('.slot-cell.slot-booked')).not.toBeNull();
  });

  it('openScheduleModal copes with an instructor that has no schedule', () => {
    create();
    c.openScheduleModal(inst({ schedule: undefined as any }));
    expect(c.scheduleInstructor!.schedule).toEqual([]);
    expect(c.days()).toEqual([]);
  });

  it('closeSchedule discards the edit state, also from the overlay', () => {
    create();
    c.openScheduleModal(inst());
    c.startEditCell('Senin', '08:00');
    fixture.detectChanges();
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.isScheduleOpen).toBeFalse();
    expect(c.scheduleInstructor).toBeNull();
    expect(c.editingCell).toBeNull();
  });

  it('getSlotStatus and getSlotClass map statuses', () => {
    create();
    c.openScheduleModal(inst());
    expect(c.getSlotStatus('Selasa', '08:00')).toBe('Budi');
    expect(c.getSlotStatus('Selasa', '10:00')).withContext('blank status reads as free').toBe('Tersedia');
    expect(c.getSlotStatus('Rabu', '08:00')).withContext('missing slot reads as free').toBe('Tersedia');
    expect(c.getSlotClass('Tersedia')).toBe('slot-available');
    expect(c.getSlotClass('Libur')).toBe('slot-holiday');
    expect(c.getSlotClass('Budi')).toBe('slot-booked');
  });

  it('startEditCell prefills the cell editor: blank for a free slot, the name for a booked one', () => {
    create();
    c.openScheduleModal(inst());
    fixture.detectChanges();
    (fixture.nativeElement.querySelector('.slot-label') as HTMLElement).click();
    expect(c.editingCell).toEqual({ day: 'Senin', timeSlot: '08:00' });
    expect(c.cellValue).toBe('');
    expect(c.isEditing('Senin', '08:00')).toBeTrue();
    expect(c.isEditing('Selasa', '08:00')).toBeFalse();
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.cell-editor')).not.toBeNull();

    c.startEditCell('Selasa', '08:00');
    expect(c.cellValue).toBe('Budi');
    c.editingCell = null;
    expect(c.isEditing('Selasa', '08:00')).toBeFalse();
  });

  it('commitCell writes the trimmed name, or Tersedia when blank', () => {
    create();
    c.openScheduleModal(inst());
    c.startEditCell('Senin', '08:00');
    c.cellValue = '  Ani  ';
    c.commitCell();
    expect(c.getSlotStatus('Senin', '08:00')).toBe('Ani');
    expect(c.editingCell).toBeNull();
    expect(c.cellValue).toBe('');

    c.startEditCell('Selasa', '08:00');
    c.cellValue = '   ';
    c.commitCell();
    expect(c.getSlotStatus('Selasa', '08:00')).toBe('Tersedia');
  });

  it('commitCell is a no-op without an active cell or open schedule, and tolerates an off-grid cell', () => {
    create();
    c.cellValue = 'X';
    c.commitCell();
    expect(c.cellValue).toBe('X');

    c.editingCell = { day: 'Senin', timeSlot: '08:00' };
    c.commitCell();
    expect(c.cellValue).withContext('no schedule open').toBe('X');

    c.openScheduleModal(inst());
    c.editingCell = { day: 'Minggu', timeSlot: '23:00' };
    c.cellValue = 'Y';
    c.commitCell();
    expect(c.editingCell).toBeNull();
    expect(c.scheduleInstructor!.schedule.map(s => s.status)).toEqual(['Tersedia', 'Budi', 'Libur', '']);
  });

  it('setQuickStatus sets a slot free or on holiday through the quick buttons', () => {
    create();
    c.openScheduleModal(inst());
    c.startEditCell('Selasa', '08:00');
    fixture.detectChanges();
    const quick = fixture.nativeElement.querySelectorAll('.quick-btn') as NodeListOf<HTMLElement>;
    quick[1].click(); // Libur
    expect(c.getSlotStatus('Selasa', '08:00')).toBe('Libur');

    c.startEditCell('Senin', '10:00');
    c.setQuickStatus('Tersedia');
    expect(c.getSlotStatus('Senin', '10:00')).toBe('Tersedia');
  });

  it('saveSchedule is a no-op without an open schedule or while saving', () => {
    create();
    c.saveSchedule();
    c.openScheduleModal(inst());
    c.saving.set(true);
    c.saveSchedule();
    expect(api.updateInstructorSchedule).not.toHaveBeenCalled();
  });

  it('saveSchedule sends only the edited slots and keeps the server answer, not the local copy', () => {
    create();
    const saved: ScheduleSlot[] = [{ day: 'Senin', timeSlot: '08:00', status: 'Ani' }];
    api.updateInstructorSchedule.and.returnValue(of(saved));
    c.openScheduleModal(c.instructors()[0]);
    c.startEditCell('Senin', '08:00');
    c.cellValue = 'Ani';
    c.commitCell();
    fixture.detectChanges();
    (fixture.nativeElement.querySelector('.schedule-modal .btn-primary') as HTMLElement).click();

    const [id, sent] = api.updateInstructorSchedule.calls.mostRecent().args;
    expect(id).toBe(7);
    // Only the slot edited: the rest, as loaded, would put back a booking
    // another manager changed meanwhile.
    expect(sent).toEqual([jasmine.objectContaining({ day: 'Senin', timeSlot: '08:00', status: 'Ani' })]);
    expect(c.instructors()[0].schedule).toBe(saved);
    expect(c.instructors()[1].schedule.length).withContext('other instructors untouched').toBe(4);
    expect(c.saving()).toBeFalse();
    expect(c.isScheduleOpen).toBeFalse();
    expect(c.scheduleInstructor).toBeNull();
  });

  it('saving a grid with no edits sends nothing and closes it', () => {
    create();
    c.openScheduleModal(c.instructors()[0]);
    c.startEditCell('Senin', '10:00');
    c.cellValue = c.getSlotStatus('Senin', '10:00') === 'Tersedia' ? '' : c.getSlotStatus('Senin', '10:00');
    c.commitCell(); // re-entered as it was
    c.saveSchedule();
    expect(api.updateInstructorSchedule).not.toHaveBeenCalled();
    expect(c.isScheduleOpen).toBeFalse();
  });

  it('a failed schedule save keeps the grid open with the error, and the roster unchanged', () => {
    create();
    api.updateInstructorSchedule.and.returnValue(httpErr('Slot tidak valid'));
    c.openScheduleModal(c.instructors()[0]);
    c.startEditCell('Senin', '08:00');
    c.cellValue = 'Ani';
    c.commitCell();
    c.saveSchedule();
    expect(c.saving()).toBeFalse();
    expect(c.isScheduleOpen).toBeTrue();
    expect(c.error()).toBe('Slot tidak valid');
    expect(c.instructors()[0].schedule[1].status).toBe('Budi');
    fixture.detectChanges();
    expect(text()).toContain('Slot tidak valid');

    api.updateInstructorSchedule.and.returnValue(httpErr());
    c.saveSchedule();
    expect(c.error()).toBe('Jadwal belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
  });
});
