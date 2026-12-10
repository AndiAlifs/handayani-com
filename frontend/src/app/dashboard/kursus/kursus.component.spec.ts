import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Subject, of, throwError } from 'rxjs';
import { KursusComponent } from './kursus.component';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { CourseCategory } from '../../core/models/course-category.model';

const cat = (over: Partial<CourseCategory>): CourseCategory => ({
  id: 1, name: 'Mengemudi', nameEn: '', icon: 'car', tagline: '', taglineEn: '', imageName: '',
  quotaUnit: 'jam', hoursPerMeeting: 1.5, sortOrder: 1, isActive: true, ...over,
});

const CATS: CourseCategory[] = [
  cat({ id: 1, name: 'Mengemudi', quotaUnit: 'jam', hoursPerMeeting: 1.5 }),
  cat({ id: 2, name: 'Menjahit', quotaUnit: 'pertemuan', hoursPerMeeting: 1 }),
  cat({ id: 3, name: 'Lama', quotaUnit: 'pertemuan', isActive: false }),
];

const course = (over: Partial<Course> = {}): Course => ({
  id: 10, category: 'Mengemudi', programType: 'Reguler', specifics: 'Manual - Avanza',
  duration: '', durationValue: 10, price: 1500000, registrationFee: 100000, remarks: '',
  imageName: 'abc.png', ...over,
});

const httpErr = (msg?: string) =>
  throwError(() => (msg ? { status: 500, error: { error: msg } } : { status: 500, error: null }));

const fileEvent = (files: File[] | null) => ({ target: { files } } as unknown as Event);

describe('KursusComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<KursusComponent>;
  let c: KursusComponent;
  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';
  const img = new File(['x'], 'foto.png', { type: 'image/png' });

  function create(opts: { courses?: any; categories?: any } = {}) {
    api.getCoursesForAdmin.and.returnValue('courses' in opts ? opts.courses
      : of([course(), course({ id: 11, category: 'Menjahit', specifics: 'Dasar', imageName: '', durationValue: 0, duration: '3 Bulan' })]));
    api.getCourseCategoriesForAdmin.and.returnValue('categories' in opts ? opts.categories : of(CATS));
    fixture = TestBed.createComponent(KursusComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', [
      'getCoursesForAdmin', 'getCourseCategoriesForAdmin', 'createCourse', 'updateCourse', 'deleteCourse',
      'uploadCourseImage', 'courseImageUrl',
    ]);
    api.courseImageUrl.and.callFake((co: Course) => `http://img/${co.id}?v=${co.imageName}`);
    TestBed.configureTestingModule({
      imports: [KursusComponent],
      providers: [{ provide: ApiService, useValue: api }],
    });
  });

  // ── Loading ──────────────────────────────────
  it('loads courses (no fallback) and categories, and renders the table', () => {
    create();
    expect(api.getCoursesForAdmin).toHaveBeenCalledTimes(1);
    expect(c.loading()).toBeFalse();
    expect(c.categories().length).toBe(3);
    const rows = fixture.nativeElement.querySelectorAll('tbody tr');
    expect(rows.length).toBe(2);
    expect(rows[0].querySelector('img.course-thumb').getAttribute('src')).toBe('http://img/10?v=abc.png');
    expect(rows[0].textContent).toContain('10 Pertemuan (15 Jam)');
    expect(rows[1].querySelector('.thumb-empty')).not.toBeNull();
    expect(rows[1].textContent).toContain('3 Bulan');
  });

  it('treats null reads as empty and warns that a category is needed first', () => {
    create({ courses: of(null), categories: of(null) });
    expect(c.courses()).toEqual([]);
    expect(c.categories()).toEqual([]);
    expect(text()).toContain('Belum ada kursus.');
    expect(text()).toContain('Belum ada kategori kursus.');
    expect((fixture.nativeElement.querySelector('.header-actions .btn-primary') as HTMLButtonElement).disabled).toBeTrue();
  });

  it('a failed course read shows the load error and no sample rows', () => {
    create({ courses: httpErr('down') });
    expect(c.loading()).toBeFalse();
    expect(c.courses()).toEqual([]);
    expect(c.loadError()).toBe('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.');
    expect(text()).toContain('Gagal memuat daftar kursus.');
  });

  it('a failed category read shows its own load error', () => {
    create({ categories: httpErr() });
    expect(c.loadError()).toBe('Gagal memuat kategori kursus. Muat ulang halaman untuk mencoba lagi.');
  });

  // ── Helpers ──────────────────────────────────
  it('categoryOptions offers active categories plus the one the edited course already uses', () => {
    create();
    c.formData = { category: 'Mengemudi' };
    expect(c.categoryOptions().map(x => x.name)).toEqual(['Mengemudi', 'Menjahit']);
    c.formData = { category: 'Lama' };
    expect(c.categoryOptions().map(x => x.name)).toEqual(['Mengemudi', 'Menjahit', 'Lama']);
  });

  it('durationHint explains per-meeting quota for a meetings category', () => {
    create();
    c.formData = { category: 'Menjahit', durationValue: 8 };
    expect(c.durationHint()).toBe(
      'Jumlah tatap muka yang didapat murid. Kuota murid di kategori ini dihitung per pertemuan.');
  });

  it('durationHint works out the hours quota for an hours category', () => {
    create();
    c.formData = { category: 'Mengemudi', durationValue: '10' as any };
    expect(c.durationHint()).toBe(
      'Setara 15 jam kuota (1,5 jam per pertemuan). Kuota murid dihitung per jam dan dipotong sesuai lama sesi.');
    c.formData = { category: 'Mengemudi', durationValue: undefined };
    expect(c.durationHint()).toBe(
      'Setiap pertemuan setara 1,5 jam kuota. Kuota murid dihitung per jam dan dipotong sesuai lama sesi.');
  });

  it('durationHint treats an unknown category as hours-based at 1 hour per meeting', () => {
    create();
    c.formData = { category: 'Tidak Ada', durationValue: 4 };
    expect(c.durationHint()).toContain('Setara 4 jam kuota (1 jam per pertemuan).');
  });

  it('durationText renders the numeric duration, else the stored text, else a dash', () => {
    create();
    expect(c.durationText(course({ category: 'Menjahit', durationValue: 6 }))).toBe('6 Pertemuan');
    expect(c.durationText(course({ durationValue: 0, duration: '2 Bulan' }))).toBe('2 Bulan');
    expect(c.durationText(course({ durationValue: 0, duration: '' }))).toBe('—');
  });

  it('imageUrl is null without an upload', () => {
    create();
    expect(c.imageUrl(course({ imageName: '' }))).toBeNull();
    expect(c.imageUrl(course({ id: 5, imageName: 'z.png' }))).toBe('http://img/5?v=z.png');
  });

  it('formatPrice formats rupiah without decimals', () => {
    create();
    expect(c.formatPrice(1500000)).toMatch(/^Rp\s?1\.500\.000$/);
  });

  // ── Image size ───────────────────────────────
  it('refuses an image over 10 MB on selection, keeping no pending image', () => {
    create();
    const big = new File([new Uint8Array(10 * 1024 * 1024 + 1)], 'besar.jpg', { type: 'image/jpeg' });
    const input = { files: [big], value: 'C:\\fakepath\\besar.jpg' } as any;
    c.pendingImage = img;
    c.onImageSelected({ target: input } as unknown as Event);
    expect(c.pendingImage).toBeNull();
    expect(c.pendingImageName).toBe('');
    expect(input.value).toBe('');
    expect(c.error()).toContain('"besar.jpg"');

    c.onImageSelected({ target: { files: [img] } } as unknown as Event);
    expect(c.pendingImage).toBe(img);
    expect(c.error()).toBe('');
  });

  // ── Modal ────────────────────────────────────
  it('openAddModal preselects the first active category and clears any queued image', () => {
    create();
    c.pendingImage = img;
    c.pendingImageName = 'foto.png';
    c.error.set('old');
    (fixture.nativeElement.querySelector('.header-actions .btn-primary') as HTMLElement).click();
    expect(c.editingCourse).toBeNull();
    expect(c.error()).toBe('');
    expect(c.pendingImage).toBeNull();
    expect(c.pendingImageName).toBe('');
    expect(c.formData).toEqual({
      category: 'Mengemudi', programType: 'Reguler', durationValue: undefined, price: undefined,
      registrationFee: undefined,
    });
    expect(c.isModalOpen).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Tambah kursus');
    expect(text()).toContain('Kosongkan untuk memakai gambar bawaan kategori.');
  });

  it('openAddModal leaves the category blank when no category is active', () => {
    create({ categories: of([cat({ isActive: false })]) });
    c.openAddModal();
    expect(c.formData.category).toBe('');
  });

  it('openEditModal copies the course and says an image already exists', () => {
    create();
    c.pendingImage = img;
    (fixture.nativeElement.querySelector('.btn-icon.edit') as HTMLElement).click();
    expect(c.editingCourse!.id).toBe(10);
    expect(c.formData).toEqual(c.editingCourse!);
    expect(c.formData).not.toBe(c.editingCourse as any);
    expect(c.pendingImage).toBeNull();
    fixture.detectChanges();
    expect(text()).toContain('Ubah kursus');
    expect(text()).toContain('Sudah ada gambar');
  });

  it('closeModal closes and drops the queued image', () => {
    create();
    c.openAddModal();
    c.onImageSelected(fileEvent([img]));
    fixture.detectChanges();
    expect(text()).toContain('foto.png');
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.isModalOpen).toBeFalse();
    expect(c.pendingImage).toBeNull();
    expect(c.pendingImageName).toBe('');
  });

  it('onImageSelected queues the picked file, and clears it when the picker is emptied', () => {
    create();
    c.onImageSelected(fileEvent([img]));
    expect(c.pendingImage).toBe(img);
    expect(c.pendingImageName).toBe('foto.png');
    c.onImageSelected(fileEvent([]));
    expect(c.pendingImage).toBeNull();
    expect(c.pendingImageName).toBe('');
    c.onImageSelected(fileEvent(null));
    expect(c.pendingImage).toBeNull();
  });

  // ── Save ─────────────────────────────────────
  it('creates a course with numeric fields and no upload when no image is queued', () => {
    create();
    api.createCourse.and.returnValue(of(course({ id: 42 })));
    c.openAddModal();
    c.formData = {
      ...c.formData, specifics: 'Matic - Brio', durationValue: '12' as any, price: '2000000' as any,
      registrationFee: '' as any,
    };
    c.saveCourse();
    expect(api.createCourse).toHaveBeenCalledOnceWith(jasmine.objectContaining({
      category: 'Mengemudi', programType: 'Reguler', specifics: 'Matic - Brio',
      durationValue: 12, price: 2000000, registrationFee: 0,
    }));
    expect(api.uploadCourseImage).not.toHaveBeenCalled();
    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeFalse();
    expect(api.getCoursesForAdmin).toHaveBeenCalledTimes(2);
  });

  it('defaults a missing category to blank in the payload', () => {
    create();
    api.createCourse.and.returnValue(of(course()));
    c.formData = {};
    c.saveCourse();
    expect(api.createCourse).toHaveBeenCalledOnceWith(jasmine.objectContaining({
      category: '', durationValue: 0, price: 0, registrationFee: 0,
    }));
  });

  it('queues the image until the new course has an id, then uploads it against that id', () => {
    create();
    const created = new Subject<Course>();
    api.createCourse.and.returnValue(created);
    api.uploadCourseImage.and.returnValue(of(course({ id: 42 })));
    c.openAddModal();
    c.onImageSelected(fileEvent([img]));
    c.saveCourse();

    expect(api.createCourse).toHaveBeenCalledTimes(1);
    expect(api.uploadCourseImage).not.toHaveBeenCalled();
    expect(c.isModalOpen).toBeTrue();

    created.next(course({ id: 42 }));
    expect(api.uploadCourseImage).toHaveBeenCalledOnceWith(42, img);
    expect(c.isModalOpen).toBeFalse();
    expect(c.pendingImage).toBeNull();
    expect(api.getCoursesForAdmin).toHaveBeenCalledTimes(2);
  });

  it('updates the edited course merged with the form, then uploads the replacement image', () => {
    create();
    api.updateCourse.and.returnValue(of(course({ id: 10 })));
    api.uploadCourseImage.and.returnValue(of(course({ id: 10 })));
    c.openEditModal(c.courses()[0]);
    c.formData.price = 1750000;
    c.onImageSelected(fileEvent([img]));
    c.saveCourse();
    expect(api.updateCourse).toHaveBeenCalledOnceWith(jasmine.objectContaining({ id: 10, price: 1750000 }));
    expect(api.createCourse).not.toHaveBeenCalled();
    expect(api.uploadCourseImage).toHaveBeenCalledOnceWith(10, img);
    expect(c.isModalOpen).toBeFalse();
  });

  it('ignores a second save while one is in flight', () => {
    create();
    api.createCourse.and.returnValue(new Subject<Course>());
    c.openAddModal();
    c.saveCourse();
    c.saveCourse();
    expect(api.createCourse).toHaveBeenCalledTimes(1);
    expect(c.saving()).toBeTrue();
  });

  it('a failed create keeps the modal open with the server error, skips the upload and refreshes the list', () => {
    create();
    api.createCourse.and.returnValue(httpErr('Nama kursus sudah ada'));
    c.openAddModal();
    c.onImageSelected(fileEvent([img]));
    c.saveCourse();
    expect(api.uploadCourseImage).not.toHaveBeenCalled();
    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeTrue();
    expect(c.pendingImage).withContext('kept so a retry still uploads it').toBe(img);
    expect(c.error()).toBe('Nama kursus sudah ada');
    expect(api.getCoursesForAdmin).toHaveBeenCalledTimes(2);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.modal-body .form-error').textContent).toContain('Nama kursus sudah ada');
  });

  it('a failed upload after a successful create reports the error and still refreshes the list', () => {
    create();
    api.createCourse.and.returnValue(of(course({ id: 42 })));
    api.uploadCourseImage.and.returnValue(httpErr());
    c.openAddModal();
    c.onImageSelected(fileEvent([img]));
    c.saveCourse();
    expect(api.uploadCourseImage).toHaveBeenCalledOnceWith(42, img);
    expect(c.isModalOpen).toBeTrue();
    expect(c.error()).toBe('Kursus belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    expect(api.getCoursesForAdmin).toHaveBeenCalledTimes(2);
  });

  // ── Delete ───────────────────────────────────
  it('an unconfirmed delete does nothing', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(false);
    c.deleteCourse(10);
    expect(api.deleteCourse).not.toHaveBeenCalled();
  });

  it('a confirmed delete removes the row once the gateway accepts it', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteCourse.and.returnValue(of(undefined));
    (fixture.nativeElement.querySelector('.btn-icon.delete') as HTMLElement).click();
    expect(api.deleteCourse).toHaveBeenCalledOnceWith(10);
    expect(c.courses().map(x => x.id)).toEqual([11]);
  });

  it('a failed delete keeps the row and shows the error', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteCourse.and.returnValue(httpErr('Masih ada murid'));
    c.deleteCourse(10);
    expect(c.courses().length).toBe(2);
    expect(c.loadError()).toBe('Masih ada murid');
    api.deleteCourse.and.returnValue(httpErr());
    c.deleteCourse(10);
    expect(c.loadError()).toBe('Kursus belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
  });
});

/** The same chain against the real ApiService, so the wire order is pinned:
 *  no image request goes out until the create has answered with an id. */
describe('KursusComponent (real ApiService over HttpTestingController)', () => {
  let http: HttpTestingController;
  const base = 'http://localhost:8080';

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [KursusComponent],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('POSTs the course, then POSTs the image as multipart to the new id, then re-reads the list', () => {
    const fixture = TestBed.createComponent(KursusComponent);
    const c = fixture.componentInstance;
    fixture.detectChanges();
    http.expectOne(`${base}/api/courses`).flush([]);
    http.expectOne(`${base}/api/course-categories`).flush(CATS);

    c.openAddModal();
    c.formData = { ...c.formData, specifics: 'Matic', durationValue: 10, price: 1, registrationFee: 0 };
    const img = new File(['x'], 'foto.png', { type: 'image/png' });
    c.onImageSelected(fileEvent([img]));
    c.saveCourse();

    const create = http.expectOne(`${base}/api/courses`);
    expect(create.request.method).toBe('POST');
    expect(create.request.body.specifics).toBe('Matic');
    http.expectNone(r => r.url.includes('/image'));
    create.flush(course({ id: 77 }));

    const upload = http.expectOne(`${base}/api/courses/77/image`);
    expect(upload.request.method).toBe('POST');
    expect(upload.request.body instanceof FormData).toBeTrue();
    expect((upload.request.body as FormData).get('file')).toBe(img);
    upload.flush(course({ id: 77 }));

    const reread = http.expectOne(`${base}/api/courses`);
    expect(reread.request.method).toBe('GET');
    reread.flush([course({ id: 77 })]);
    expect(c.courses().map(x => x.id)).toEqual([77]);
    expect(c.isModalOpen).toBeFalse();
  });

  it('a failed course read leaves the table empty rather than showing the bundled sample', () => {
    const fixture = TestBed.createComponent(KursusComponent);
    const c = fixture.componentInstance;
    fixture.detectChanges();
    http.expectOne(`${base}/api/courses`).flush({ error: 'x' }, { status: 500, statusText: 'err' });
    http.expectOne(`${base}/api/course-categories`).flush(CATS);
    expect(c.courses()).toEqual([]);
    expect(c.loadError()).toBe('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.');
  });
});
