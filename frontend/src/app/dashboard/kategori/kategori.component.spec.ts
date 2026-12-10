import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { KategoriComponent } from './kategori.component';
import { ApiService } from '../../core/services/api.service';
import { CourseCategory } from '../../core/models/course-category.model';
import { Course } from '../../core/models/course.model';

const cat = (over: Partial<CourseCategory>): CourseCategory => ({
  id: 1, name: 'Mengemudi', nameEn: 'Driving', icon: 'car', tagline: 'Bisa nyetir', taglineEn: '',
  imageName: 'car.png', quotaUnit: 'jam', hoursPerMeeting: 1.5, sortOrder: 1, isActive: true, ...over,
});

const CATS: CourseCategory[] = [
  cat({ id: 1, name: 'Mengemudi' }),
  cat({ id: 2, name: 'Menjahit', nameEn: '', icon: 'nope', tagline: '', quotaUnit: 'pertemuan', isActive: false, sortOrder: 2 }),
];

const course = (id: number, category: string): Course => ({
  id, category, programType: 'Reguler', specifics: '', duration: '', durationValue: 1, price: 0,
  registrationFee: 0, remarks: '', imageName: '',
});

const COURSES = [course(1, 'Mengemudi'), course(2, 'Mengemudi'), course(3, 'Lain')];

const httpErr = (msg?: string) =>
  throwError(() => (msg ? { status: 500, error: { error: msg } } : { status: 500, error: null }));

describe('KategoriComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<KategoriComponent>;
  let c: KategoriComponent;
  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';

  function create(opts: { categories?: any; courses?: any } = {}) {
    api.getCourseCategoriesForAdmin.and.returnValue('categories' in opts ? opts.categories : of(CATS.map(x => ({ ...x }))));
    api.getCoursesForAdmin.and.returnValue('courses' in opts ? opts.courses : of(COURSES));
    fixture = TestBed.createComponent(KategoriComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', [
      'getCourseCategoriesForAdmin', 'getCoursesForAdmin', 'createCourseCategory',
      'updateCourseCategory', 'deleteCourseCategory',
    ]);
    TestBed.configureTestingModule({
      imports: [KategoriComponent],
      providers: [{ provide: ApiService, useValue: api }],
    });
  });

  // ── Loading ──────────────────────────────────
  it('loads categories (no fallback) and courses, and renders a row per category', () => {
    create();
    expect(api.getCourseCategoriesForAdmin).toHaveBeenCalledTimes(1);
    expect(c.loading()).toBeFalse();
    const rows = fixture.nativeElement.querySelectorAll('tbody tr');
    expect(rows.length).toBe(2);
    expect(rows[0].textContent).toContain('EN: Driving');
    expect(rows[0].textContent).toContain('1,5 jam per pertemuan');
    expect(rows[0].textContent).toContain('Tampil');
    expect(rows[1].textContent).toContain('Pertemuan');
    expect(rows[1].textContent).toContain('Disembunyikan');
    expect(rows[1].textContent).toContain('—');
  });

  it('treats null reads as empty', () => {
    create({ categories: of(null), courses: of(null) });
    expect(c.categories()).toEqual([]);
    expect(c.courses()).toEqual([]);
    expect(text()).toContain('Belum ada kategori.');
  });

  it('a failed category read shows the load error and no sample rows', () => {
    create({ categories: httpErr('x') });
    expect(c.loading()).toBeFalse();
    expect(c.categories()).toEqual([]);
    expect(c.loadError()).toBe('Gagal memuat kategori. Muat ulang halaman untuk mencoba lagi.');
    expect(text()).toContain('Gagal memuat kategori.');
  });

  it('a failed course read shows the course-count error', () => {
    create({ courses: httpErr() });
    expect(c.loadError()).toBe('Gagal memuat jumlah kursus per kategori. Muat ulang halaman untuk mencoba lagi.');
  });

  // ── Helpers ──────────────────────────────────
  it('courseCount counts courses by category name', () => {
    create();
    expect(c.courseCount(CATS[0])).toBe(2);
    expect(c.courseCount(CATS[1])).toBe(0);
  });

  it('iconOf and previewIcon fall back to book for an unknown key', () => {
    create();
    expect(c.iconOf(CATS[0])).toBe('car');
    expect(c.iconOf(CATS[1])).toBe('book');
    c.formData = { icon: 'scissors' };
    expect(c.previewIcon()).toBe('scissors');
    c.formData = { icon: 'whatsapp' };
    expect(c.previewIcon()).toBe('book');
  });

  it('rateText and exampleHours use the hours-per-meeting rate, 1 when unset', () => {
    create();
    expect(c.rateText({ hoursPerMeeting: 1.5 })).toBe('1,5');
    expect(c.rateText({})).toBe('1');
    c.formData = { hoursPerMeeting: 2.5 };
    expect(c.exampleHours()).toBe('25');
    c.formData = { hoursPerMeeting: 0 };
    expect(c.exampleHours()).toBe('10');
  });

  it('unitLabel reads pertemuan as Pertemuan and anything else as Jam', () => {
    create();
    expect(c.unitLabel('pertemuan')).toBe('Pertemuan');
    expect(c.unitLabel('jam')).toBe('Jam');
    expect(c.unitLabel(undefined)).toBe('Jam');
  });

  it('hasCourses is true only while editing a category that has courses', () => {
    create();
    expect(c.hasCourses()).toBeFalse();
    c.openEdit(CATS[1]);
    expect(c.hasCourses()).toBeFalse();
    c.openEdit(CATS[0]);
    expect(c.hasCourses()).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Kategori ini sudah punya kursus.');
  });

  // ── Modal ────────────────────────────────────
  it('openAdd starts a pertemuan category at the end of the tab order', () => {
    create();
    c.error.set('old');
    (fixture.nativeElement.querySelector('.header-actions .btn-primary') as HTMLElement).click();
    expect(c.editing).toBeNull();
    expect(c.error()).toBe('');
    expect(c.formData).toEqual({
      name: '', nameEn: '', icon: 'book', tagline: '', taglineEn: '', imageName: '',
      quotaUnit: 'pertemuan', hoursPerMeeting: 1, isActive: true, sortOrder: 3,
    });
    expect(c.isModalOpen).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Tambah kategori');
    expect(text()).toContain('Tetapkan sekarang');
    expect(fixture.nativeElement.querySelector('#cat-hpm')).toBeNull();
  });

  it('openEdit copies the category and shows the hours field for a jam category', () => {
    create();
    (fixture.nativeElement.querySelector('tbody tr .btn-secondary') as HTMLElement).click();
    expect(c.editing!.id).toBe(1);
    expect(c.formData).toEqual(c.editing!);
    expect(c.formData).not.toBe(c.editing as any);
    fixture.detectChanges();
    expect(text()).toContain('Ubah kategori');
    expect(fixture.nativeElement.querySelector('#cat-hpm')).not.toBeNull();
    expect(text()).toContain('10 pertemuan × 1,5 jam = 15 jam');
  });

  it('closeModal closes, also from the overlay', () => {
    create();
    c.openAdd();
    fixture.detectChanges();
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.isModalOpen).toBeFalse();
  });

  // ── Save ─────────────────────────────────────
  it('refuses to save without a name, or while saving', () => {
    create();
    c.formData = {};
    c.save();
    c.formData = { name: '   ' };
    c.save();
    c.formData = { name: 'Ok' };
    c.saving.set(true);
    c.save();
    expect(api.createCourseCategory).not.toHaveBeenCalled();
    expect(api.updateCourseCategory).not.toHaveBeenCalled();
  });

  it('creates with a trimmed name, then closes, reloads and refreshes the course counts', () => {
    create();
    api.createCourseCategory.and.returnValue(of(cat({ id: 3 })));
    c.openAdd();
    c.formData.name = '  Barista  ';
    api.getCoursesForAdmin.and.returnValue(of([...COURSES, course(4, 'Barista')]));
    c.save();
    expect(api.createCourseCategory).toHaveBeenCalledOnceWith(jasmine.objectContaining({ name: 'Barista', quotaUnit: 'pertemuan' }));
    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeFalse();
    expect(api.getCourseCategoriesForAdmin).toHaveBeenCalledTimes(2);
    expect(api.getCoursesForAdmin).toHaveBeenCalledTimes(2);
    expect(c.courses().length).toBe(4);
  });

  it('updates by the edited id; a null or failed course refresh is handled', () => {
    create();
    api.updateCourseCategory.and.returnValue(of(CATS[0]));
    c.openEdit(CATS[0]);
    c.formData.name = 'Mengemudi Mobil';
    c.formData.id = 999 as any;
    api.getCoursesForAdmin.and.returnValue(of(null as any));
    c.save();
    expect(api.updateCourseCategory).toHaveBeenCalledOnceWith(jasmine.objectContaining({ id: 1, name: 'Mengemudi Mobil' }));
    expect(api.createCourseCategory).not.toHaveBeenCalled();
    expect(c.courses()).toEqual([]);

    c.openEdit(CATS[0]);
    api.getCoursesForAdmin.and.returnValue(httpErr());
    c.save();
    expect(c.loadError()).toBe('Gagal memuat jumlah kursus per kategori. Muat ulang halaman untuk mencoba lagi.');
  });

  it('ignores a second save while one is in flight', () => {
    create();
    api.createCourseCategory.and.returnValue(new Subject<CourseCategory>());
    c.openAdd();
    c.formData.name = 'A';
    c.save();
    c.save();
    expect(api.createCourseCategory).toHaveBeenCalledTimes(1);
    expect(c.saving()).toBeTrue();
  });

  it('a failed save keeps the modal open with the server error (e.g. 409 on unit change)', () => {
    create();
    api.updateCourseCategory.and.returnValue(httpErr('Satuan tidak bisa diubah: ada murid aktif'));
    c.openEdit(CATS[0]);
    c.formData.quotaUnit = 'pertemuan';
    c.save();
    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeTrue();
    expect(c.error()).toBe('Satuan tidak bisa diubah: ada murid aktif');
    expect(api.getCourseCategoriesForAdmin).toHaveBeenCalledTimes(1);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.modal-body .form-error').textContent).toContain('ada murid aktif');

    api.updateCourseCategory.and.returnValue(httpErr());
    c.save();
    expect(c.error()).toBe('Kategori belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
  });

  // ── Toggle / delete ──────────────────────────
  it('toggleActive flips isActive and reloads', () => {
    create();
    api.updateCourseCategory.and.returnValue(of(CATS[0]));
    c.toggleActive(CATS[1]);
    // The flag alone: the rest of the row as the list loaded it would put
    // back a rename saved since.
    expect(api.updateCourseCategory).toHaveBeenCalledOnceWith({ id: CATS[1].id, isActive: true });
    expect(api.getCourseCategoriesForAdmin).toHaveBeenCalledTimes(2);
  });

  it('a failed toggle shows the error, or a generic one', () => {
    create();
    api.updateCourseCategory.and.returnValue(httpErr('Tidak boleh'));
    c.toggleActive(CATS[0]);
    expect(c.loadError()).toBe('Tidak boleh');
    api.updateCourseCategory.and.returnValue(httpErr());
    c.toggleActive(CATS[0]);
    expect(c.loadError()).toBe('Status kategori belum berubah. Periksa koneksi Anda, lalu coba lagi.');
  });

  it('remove refuses a category still used by courses, without asking or calling the gateway', () => {
    create();
    const confirmSpy = spyOn(window, 'confirm');
    c.remove(CATS[0]);
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(api.deleteCourseCategory).not.toHaveBeenCalled();
    expect(c.loadError()).toContain('"Mengemudi" masih dipakai 2 kursus.');
  });

  it('remove asks first, deletes by id and reloads', () => {
    create();
    const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
    c.remove(CATS[1]);
    expect(api.deleteCourseCategory).not.toHaveBeenCalled();
    confirmSpy.and.returnValue(true);
    api.deleteCourseCategory.and.returnValue(of(undefined));
    c.remove(CATS[1]);
    expect(confirmSpy).toHaveBeenCalledWith('Hapus kategori "Menjahit"? Kategori ini tidak bisa dikembalikan.');
    expect(api.deleteCourseCategory).toHaveBeenCalledOnceWith(2);
    expect(api.getCourseCategoriesForAdmin).toHaveBeenCalledTimes(2);
  });

  it('a failed delete shows the error, or a generic one', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteCourseCategory.and.returnValue(httpErr('Masih dipakai'));
    c.remove(CATS[1]);
    expect(c.loadError()).toBe('Masih dipakai');
    api.deleteCourseCategory.and.returnValue(httpErr());
    c.remove(CATS[1]);
    expect(c.loadError()).toBe('Kategori belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
  });
});
