import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Subject, of, throwError } from 'rxjs';
import { MateriComponent } from './materi.component';
import { ApiService } from '../../core/services/api.service';
import { AttendanceService } from '../../core/services/attendance.service';
import { Course } from '../../core/models/course.model';

const course = (id: number, category: string, specifics: string): Course => ({
  id, category, programType: 'Reguler', specifics, duration: '', durationValue: 1, price: 0,
  registrationFee: 0, remarks: '', imageName: '',
});
const COURSES = [course(1, 'Mengemudi', 'Manual'), course(2, 'Menjahit', '')];

const material = (over: any = {}) => ({
  id: 11, course_id: 1, sort_order: 1, title: 'Parkir paralel', description: 'Dasar parkir',
  is_active: true, files: [{ id: 101, original_name: 'parkir.pdf', mime_type: 'application/pdf', size_bytes: 2 * 1024 * 1024 }],
  ...over,
});
const MATERIALS = [material(), material({ id: 12, sort_order: 2, title: 'Tanjakan', description: '', is_active: false, files: undefined })];

const httpErr = (msg?: string) =>
  throwError(() => (msg ? { status: 500, error: { error: msg } } : { status: 500, error: null }));

const fileInput = (files: File[] | null) => ({ files, value: 'C:\\fakepath\\x' });
const evt = (target: any) => ({ target } as unknown as Event);

describe('MateriComponent', () => {
  let content: jasmine.SpyObj<ApiService>;
  let att: jasmine.SpyObj<AttendanceService>;
  let fixture: ComponentFixture<MateriComponent>;
  let c: MateriComponent;
  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';
  const pdf = new File(['a'], 'a.pdf', { type: 'application/pdf' });
  const png = new File(['bb'], 'b.png', { type: 'image/png' });

  function create(opts: { courses?: any; materials?: any } = {}) {
    content.getCoursesForAdmin.and.returnValue('courses' in opts ? opts.courses : of(COURSES));
    att.listMaterials.and.returnValue('materials' in opts ? opts.materials : of({ data: MATERIALS }));
    fixture = TestBed.createComponent(MateriComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  beforeEach(() => {
    content = jasmine.createSpyObj<ApiService>('ApiService', ['getCoursesForAdmin']);
    att = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'listMaterials', 'createMaterial', 'updateMaterial', 'deleteMaterial', 'uploadMaterialFile',
      'deleteMaterialFile', 'materialFileUrl',
    ]);
    att.materialFileUrl.and.callFake((id: number) => `http://files/${id}`);
    TestBed.configureTestingModule({
      imports: [MateriComponent],
      providers: [
        { provide: ApiService, useValue: content },
        { provide: AttendanceService, useValue: att },
      ],
    });
  });

  // ── Loading ──────────────────────────────────
  it('loads the courses, selects the first and lists its materials', () => {
    create();
    expect(content.getCoursesForAdmin).toHaveBeenCalledTimes(1);
    expect(c.selectedCourseId()).toBe(1);
    expect(att.listMaterials).toHaveBeenCalledOnceWith(1);
    expect(c.loading()).toBeFalse();
    const rows = fixture.nativeElement.querySelectorAll('tbody tr');
    expect(rows.length).toBe(2);
    expect(rows[0].textContent).toContain('parkir.pdf');
    expect(rows[0].textContent).toContain('2.0 MB');
    expect(rows[0].querySelector('a').getAttribute('href')).toBe('http://files/101');
    expect(rows[0].textContent).toContain('Aktif');
    expect(rows[1].textContent).toContain('Belum ada berkas');
    expect(rows[1].textContent).toContain('Nonaktif');
  });

  it('does not reselect when a course is already selected before the list arrives', () => {
    content.getCoursesForAdmin.and.returnValue(of(COURSES));
    att.listMaterials.and.returnValue(of({ data: [] }));
    fixture = TestBed.createComponent(MateriComponent);
    c = fixture.componentInstance;
    c.selectedCourseId.set(2);
    fixture.detectChanges();
    expect(c.selectedCourseId()).toBe(2);
    expect(att.listMaterials).not.toHaveBeenCalled();
  });

  it('with no courses nothing is selected and Tambah is disabled', () => {
    create({ courses: of([]) });
    expect(c.selectedCourseId()).toBeNull();
    expect(att.listMaterials).not.toHaveBeenCalled();
    expect((fixture.nativeElement.querySelector('.header-actions .btn-primary') as HTMLButtonElement).disabled).toBeTrue();
    expect(text()).toContain('Kursus ini belum punya materi.');
  });

  it('a null course list is treated as empty', () => {
    create({ courses: of(null) });
    expect(c.courses()).toEqual([]);
    expect(c.selectedCourseId()).toBeNull();
  });

  it('a failed course read shows the error and offers no sample courses (no fallback)', () => {
    create({ courses: httpErr() });
    expect(c.courses()).toEqual([]);
    expect(c.error()).toBe('Gagal memuat daftar kursus. Muat ulang halaman untuk mencoba lagi.');
    expect(text()).toContain('Gagal memuat daftar kursus.');
  });

  it('a null material response is treated as empty', () => {
    create({ materials: of(null) });
    expect(c.materials()).toEqual([]);
  });

  it('a failed material read empties the table and shows the error', () => {
    create({ materials: httpErr() });
    expect(c.materials()).toEqual([]);
    expect(c.loading()).toBeFalse();
    expect(c.error()).toBe('Gagal memuat materi. Muat ulang halaman untuk mencoba lagi.');
  });

  it('picking another course in the dropdown reloads for that course', async () => {
    create();
    await fixture.whenStable();
    fixture.detectChanges();
    const select = fixture.nativeElement.querySelector('#course-select') as HTMLSelectElement;
    select.value = select.options[1].value;
    select.dispatchEvent(new Event('change'));
    expect(c.selectedCourseId()).toBe(2);
    expect(att.listMaterials).toHaveBeenCalledWith(2);
  });

  it('selectCourse coerces a string id', () => {
    create();
    c.selectCourse('2');
    expect(c.selectedCourseId()).toBe(2);
    expect(att.listMaterials.calls.mostRecent().args).toEqual([2]);
  });

  it('load is a no-op without a selected course', () => {
    create({ courses: of([]) });
    c.load();
    expect(att.listMaterials).not.toHaveBeenCalled();
  });

  // ── Helpers ──────────────────────────────────
  it('courseLabel joins category and specifics, skipping blanks', () => {
    create();
    expect(c.courseLabel(COURSES[0])).toBe('Mengemudi — Manual');
    expect(c.courseLabel(COURSES[1])).toBe('Menjahit');
  });

  it('fileUrl delegates to the service', () => {
    create();
    expect(c.fileUrl(5)).toBe('http://files/5');
    expect(att.materialFileUrl).toHaveBeenCalledWith(5);
  });

  it('fileSize shows MB from 1 MB up, otherwise KB with a 1 KB floor', () => {
    create();
    expect(c.fileSize(1024 * 1024)).toBe('1.0 MB');
    expect(c.fileSize(1.5 * 1024 * 1024)).toBe('1.5 MB');
    expect(c.fileSize(2048)).toBe('2 KB');
    expect(c.fileSize(10)).toBe('1 KB');
  });

  // ── Modal ────────────────────────────────────
  it('openAdd opens a blank material with an empty file queue', () => {
    create();
    c.pendingFiles = [pdf];
    c.error.set('old');
    (fixture.nativeElement.querySelector('.header-actions .btn-primary') as HTMLElement).click();
    expect(c.editing).toBeNull();
    expect(c.formData).toEqual({ title: '', description: '', sort_order: null });
    expect(c.pendingFiles).toEqual([]);
    expect(c.error()).toBe('');
    expect(c.isModalOpen).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Tambah materi');
    expect(text()).toContain('Opsional.');
  });

  it('openEdit copies the row into the form', () => {
    create();
    c.pendingFiles = [pdf];
    (fixture.nativeElement.querySelector('.actions-cell .btn-secondary') as HTMLElement).click();
    expect(c.editing!.id).toBe(11);
    expect(c.formData).toEqual({ title: 'Parkir paralel', description: 'Dasar parkir', sort_order: 1 });
    expect(c.pendingFiles).toEqual([]);
    fixture.detectChanges();
    expect(text()).toContain('Ubah materi');
  });

  it('closeModal closes and drops the queue, also from the overlay', () => {
    create();
    c.openAdd();
    c.pendingFiles = [pdf];
    fixture.detectChanges();
    (fixture.nativeElement.querySelector('.modal-overlay') as HTMLElement).click();
    expect(c.isModalOpen).toBeFalse();
    expect(c.pendingFiles).toEqual([]);
  });

  it('onModalFilesSelected queues every picked file; removePendingFile drops one', () => {
    create();
    c.openAdd();
    c.onModalFilesSelected(evt(fileInput([pdf, png])));
    expect(c.pendingFiles).toEqual([pdf, png]);
    fixture.detectChanges();
    expect(text()).toContain('Diunggah setelah materi tersimpan.');
    expect(fixture.nativeElement.querySelectorAll('.pending-list li').length).toBe(2);
    (fixture.nativeElement.querySelector('.pending-list .link-danger') as HTMLElement).click();
    expect(c.pendingFiles).toEqual([png]);
    c.onModalFilesSelected(evt(fileInput(null)));
    expect(c.pendingFiles).toEqual([]);
  });

  // ── Save ─────────────────────────────────────
  it('refuses to save without a course, without a title, or while saving', () => {
    create({ courses: of([]) });
    c.formData.title = 'X';
    c.save();
    c.selectedCourseId.set(1);
    c.formData.title = '   ';
    c.save();
    c.formData.title = 'X';
    c.saving.set(true);
    c.save();
    expect(att.createMaterial).not.toHaveBeenCalled();
    expect(att.updateMaterial).not.toHaveBeenCalled();
  });

  it('creates against the selected course, appending when no meeting number is given', () => {
    create();
    att.createMaterial.and.returnValue(of({ data: { id: 20 } }));
    c.openAdd();
    c.formData = { title: '  Mundur ', description: 'Teknik', sort_order: null };
    c.save();
    expect(att.createMaterial).toHaveBeenCalledOnceWith({
      course_id: 1, title: 'Mundur', description: 'Teknik', sort_order: undefined,
    });
    expect(att.uploadMaterialFile).not.toHaveBeenCalled();
    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeFalse();
    expect(att.listMaterials).toHaveBeenCalledTimes(2);
  });

  it('updates the edited material with its meeting number', () => {
    create();
    att.updateMaterial.and.returnValue(of({ data: { id: 11 } }));
    c.openEdit(MATERIALS[0] as any);
    c.formData.sort_order = 3;
    c.save();
    expect(att.updateMaterial).toHaveBeenCalledOnceWith(11, {
      title: 'Parkir paralel', description: 'Dasar parkir', sort_order: 3,
    });
    expect(att.createMaterial).not.toHaveBeenCalled();
    expect(c.isModalOpen).toBeFalse();
  });

  it('an update with no meeting number sends it as undefined', () => {
    create();
    att.updateMaterial.and.returnValue(of({}));
    c.openEdit(MATERIALS[0] as any);
    c.formData.sort_order = null;
    c.save();
    expect(att.updateMaterial.calls.mostRecent().args[1].sort_order).toBeUndefined();
  });

  it('queued files wait for the new material id and upload one after another', () => {
    create();
    const created = new Subject<any>();
    const first = new Subject<any>();
    const second = new Subject<any>();
    att.createMaterial.and.returnValue(created);
    att.uploadMaterialFile.and.returnValues(first, second);
    c.openAdd();
    c.formData.title = 'Parkir';
    c.onModalFilesSelected(evt(fileInput([pdf, png])));
    c.save();

    // concat builds both observables up front, but nothing is sent before the id exists.
    expect(att.uploadMaterialFile).not.toHaveBeenCalled();
    created.next({ data: { id: 30 } });
    expect(att.uploadMaterialFile.calls.allArgs()).toEqual([[30, pdf], [30, png]]);

    // Subscribing is what sends an HTTP request, so `observed` is "in flight".
    expect(first.observed).toBeTrue();
    expect(second.observed).withContext('second upload waits for the first').toBeFalse();
    first.next({});
    first.complete();
    expect(second.observed).toBeTrue();
    expect(c.isModalOpen).withContext('still saving').toBeTrue();
    second.complete();

    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeFalse();
    expect(c.pendingFiles).toEqual([]);
    expect(att.listMaterials).toHaveBeenCalledTimes(2);
  });

  it('an edit with queued files uploads them against the edited id when the response has none', () => {
    create();
    att.updateMaterial.and.returnValue(of(null));
    att.uploadMaterialFile.and.returnValue(of({}));
    c.openEdit(MATERIALS[1] as any);
    c.onModalFilesSelected(evt(fileInput([pdf])));
    c.save();
    expect(att.uploadMaterialFile).toHaveBeenCalledOnceWith(12, pdf);
    expect(c.isModalOpen).toBeFalse();
  });

  it('a create whose response carries no id closes without uploading', () => {
    create();
    att.createMaterial.and.returnValue(of({}));
    c.openAdd();
    c.formData.title = 'X';
    c.pendingFiles = [pdf];
    c.save();
    expect(att.uploadMaterialFile).not.toHaveBeenCalled();
    expect(c.isModalOpen).toBeFalse();
  });

  it('a failed upload keeps the modal open, reloads what landed and says the material saved', () => {
    create();
    att.createMaterial.and.returnValue(of({ data: { id: 30 } }));
    att.uploadMaterialFile.and.returnValue(httpErr('Berkas terlalu besar'));
    c.openAdd();
    c.formData.title = 'X';
    c.pendingFiles = [pdf];
    c.save();
    expect(c.saving()).toBeFalse();
    expect(c.pendingFiles).toEqual([]);
    expect(c.isModalOpen).toBeTrue();
    expect(att.listMaterials).toHaveBeenCalledTimes(2);
    expect(c.error()).toBe('Berkas terlalu besar');

    att.uploadMaterialFile.and.returnValue(httpErr());
    c.pendingFiles = [pdf];
    c.save();
    expect(c.error()).toBe('Materi sudah tersimpan, tetapi berkasnya belum terunggah. Unggah lagi dari kolom Berkas pre-read di daftar.');
  });

  it('a failed save keeps the modal open with the server error (no echo), or a generic one', () => {
    create();
    att.createMaterial.and.returnValue(httpErr('Judul wajib'));
    c.openAdd();
    c.formData.title = 'X';
    c.pendingFiles = [pdf];
    c.save();
    expect(c.saving()).toBeFalse();
    expect(c.isModalOpen).toBeTrue();
    expect(c.pendingFiles).withContext('queue kept for the retry').toEqual([pdf]);
    expect(c.error()).toBe('Judul wajib');
    expect(att.uploadMaterialFile).not.toHaveBeenCalled();
    expect(att.listMaterials).toHaveBeenCalledTimes(1);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('form .form-error').textContent).toContain('Judul wajib');

    att.createMaterial.and.returnValue(httpErr());
    c.save();
    expect(c.error()).toBe('Materi belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
  });

  // ── Row actions ──────────────────────────────
  it('toggleActive flips is_active without renumbering, then reloads', () => {
    create();
    att.updateMaterial.and.returnValue(of({}));
    const buttons = fixture.nativeElement.querySelectorAll('.actions-cell .btn-secondary') as NodeListOf<HTMLElement>;
    buttons[1].click();
    // The flag alone, so the switch cannot put back stale wording.
    expect(att.updateMaterial).toHaveBeenCalledOnceWith(11, { is_active: false });
    expect(att.listMaterials).toHaveBeenCalledTimes(2);
  });

  it('a failed toggle shows the error', () => {
    create();
    att.updateMaterial.and.returnValue(httpErr());
    c.toggleActive(MATERIALS[1] as any);
    expect(att.updateMaterial.calls.mostRecent().args[1].is_active).toBeTrue();
    expect(c.error()).toBe('Status materi belum berubah. Periksa koneksi Anda, lalu coba lagi.');
  });

  it('remove asks first, deletes and reloads; a failure shows the error', () => {
    create();
    const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
    c.remove(MATERIALS[0] as any);
    expect(att.deleteMaterial).not.toHaveBeenCalled();

    confirmSpy.and.returnValue(true);
    att.deleteMaterial.and.returnValue(of({}));
    c.remove(MATERIALS[0] as any);
    expect(confirmSpy).toHaveBeenCalledWith('Hapus materi "Parkir paralel"? Murid tidak akan melihatnya lagi. Sesi yang sudah memakai materi ini tetap tercatat.');
    expect(att.deleteMaterial).toHaveBeenCalledOnceWith(11);
    expect(att.listMaterials).toHaveBeenCalledTimes(2);

    att.deleteMaterial.and.returnValue(httpErr());
    c.remove(MATERIALS[0] as any);
    expect(c.error()).toBe('Materi belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
  });

  // Checked before sending: a 25 MB scan used to upload in full and then
  // meet nginx's 413, whose HTML body left only a generic error.
  it('leaves out files over 10 MB, naming them, and uploads nothing for them', () => {
    create();
    const big = new File([new Uint8Array(10 * 1024 * 1024 + 1)], 'scan.pdf', { type: 'application/pdf' });
    c.openAdd();
    c.onModalFilesSelected(evt(fileInput([pdf, big])));
    expect(c.pendingFiles).toEqual([pdf]);
    expect(c.error()).toContain('"scan.pdf"');
    c.onModalFilesSelected(evt(fileInput([pdf])));
    expect(c.error()).toBe('');

    const input = fileInput([big]);
    c.onFileSelected(evt(input), MATERIALS[0] as any);
    expect(att.uploadMaterialFile).not.toHaveBeenCalled();
    expect(c.error()).toContain('batas 10 MB');
    expect(input.value).toBe('');
  });

  it('names the size limit when nginx answers 413', () => {
    create();
    att.uploadMaterialFile.and.returnValue(throwError(() => ({ status: 413, error: '<html>' })));
    c.onFileSelected(evt(fileInput([pdf])), MATERIALS[0] as any);
    expect(c.error()).toContain('10 MB');
  });

  it('onFileSelected ignores an empty picker', () => {
    create();
    c.onFileSelected(evt(fileInput([])), MATERIALS[0] as any);
    c.onFileSelected(evt(fileInput(null)), MATERIALS[0] as any);
    expect(att.uploadMaterialFile).not.toHaveBeenCalled();
  });

  it('onFileSelected uploads to the row, shows the spinner, then clears the input and reloads', () => {
    create();
    const upload = new Subject<any>();
    att.uploadMaterialFile.and.returnValue(upload);
    const input = fileInput([pdf]);
    c.error.set('old');
    c.onFileSelected(evt(input), MATERIALS[0] as any);
    expect(att.uploadMaterialFile).toHaveBeenCalledOnceWith(11, pdf);
    expect(c.uploading()).toBe(11);
    expect(c.error()).toBe('');
    fixture.detectChanges();
    expect(text()).toContain('Mengunggah…');

    upload.next({});
    expect(c.uploading()).toBeNull();
    expect(input.value).toBe('');
    expect(att.listMaterials).toHaveBeenCalledTimes(2);
  });

  it('a failed row upload clears the input so the file can be re-picked, and shows the error', () => {
    create();
    att.uploadMaterialFile.and.returnValue(httpErr('Tipe berkas tidak didukung'));
    const input = fileInput([pdf]);
    c.onFileSelected(evt(input), MATERIALS[0] as any);
    expect(c.uploading()).toBeNull();
    expect(input.value).toBe('');
    expect(c.error()).toBe('Tipe berkas tidak didukung');
    expect(att.listMaterials).toHaveBeenCalledTimes(1);

    att.uploadMaterialFile.and.returnValue(httpErr());
    c.onFileSelected(evt(fileInput([pdf])), MATERIALS[0] as any);
    expect(c.error()).toBe('Berkas belum terunggah. Periksa koneksi Anda, lalu coba lagi.');
  });

  it('removeFile asks first, deletes the file and reloads; a failure shows the error', () => {
    create();
    const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
    const f = MATERIALS[0].files![0];
    c.removeFile(f);
    expect(att.deleteMaterialFile).not.toHaveBeenCalled();

    confirmSpy.and.returnValue(true);
    att.deleteMaterialFile.and.returnValue(of({}));
    (fixture.nativeElement.querySelector('.file-list .link-danger') as HTMLElement).click();
    expect(confirmSpy).toHaveBeenCalledWith('Hapus berkas "parkir.pdf"? Murid tidak bisa membukanya lagi, dan berkas ini tidak bisa dikembalikan.');
    expect(att.deleteMaterialFile).toHaveBeenCalledOnceWith(101);
    expect(att.listMaterials).toHaveBeenCalledTimes(2);

    att.deleteMaterialFile.and.returnValue(httpErr());
    c.removeFile(f);
    expect(c.error()).toBe('Berkas belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
  });
});

/** The create-then-upload chain against the real services, so the wire order
 *  and the multipart body are pinned. */
describe('MateriComponent (real services over HttpTestingController)', () => {
  let http: HttpTestingController;
  const base = 'http://localhost:8080';

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [MateriComponent],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('creates the material, then uploads each queued file as multipart in turn, then re-reads', () => {
    const fixture = TestBed.createComponent(MateriComponent);
    const c = fixture.componentInstance;
    fixture.detectChanges();
    http.expectOne(`${base}/api/courses`).flush(COURSES);
    http.expectOne(`${base}/api/materials?course_id=1`).flush({ data: [] });

    const a = new File(['a'], 'a.pdf', { type: 'application/pdf' });
    const b = new File(['b'], 'b.png', { type: 'image/png' });
    c.openAdd();
    c.formData.title = 'Parkir';
    c.onModalFilesSelected(evt(fileInput([a, b])));
    c.save();

    const create = http.expectOne(`${base}/api/admin/materials`);
    expect(create.request.method).toBe('POST');
    expect(create.request.body).toEqual({ course_id: 1, title: 'Parkir', description: '', sort_order: undefined });
    http.expectNone(r => r.url.includes('/files'));
    create.flush({ data: { id: 40 } });

    const up1 = http.expectOne(`${base}/api/admin/materials/40/files`);
    expect((up1.request.body as FormData).get('file')).toBe(a);
    up1.flush({});
    const up2 = http.expectOne(`${base}/api/admin/materials/40/files`);
    expect((up2.request.body as FormData).get('file')).toBe(b);
    up2.flush({});

    http.expectOne(`${base}/api/materials?course_id=1`).flush({ data: [material({ id: 40 })] });
    expect(c.materials().map(m => m.id)).toEqual([40]);
    expect(c.isModalOpen).toBeFalse();
  });
});
