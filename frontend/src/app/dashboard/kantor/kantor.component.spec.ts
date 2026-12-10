import { ComponentFixture, TestBed } from '@angular/core/testing';
import { WritableSignal, signal } from '@angular/core';
import { DomSanitizer } from '@angular/platform-browser';
import { Subject, of, throwError } from 'rxjs';
import { KantorComponent } from './kantor.component';
import { AttendanceService } from '../../core/services/attendance.service';
import { AuthService } from '../../core/services/auth.service';

function office(over: Record<string, unknown> = {}): any {
  return {
    id: 1,
    name: 'Kantor Pusat',
    address: 'Jl. Sultan Alauddin',
    latitude: -5.147665,
    longitude: 119.432732,
    allowed_radius_meters: 100,
    clock_in_time: '08:00',
    is_active: true,
    ...over,
  };
}

const PUSAT = office();
const GOWA = office({ id: 2, name: 'Cabang Gowa', address: '', latitude: -5.2, longitude: 119.45, allowed_radius_meters: 1500, clock_in_time: '07:30' });

const STAFF = [
  { id: 1, username: 'admin', full_name: 'Super Admin', role: 'manager', office_id: 1 },
  { id: 2, username: 'mgr2', full_name: '   ', role: 'manager', office_id: 2 },
  { id: 3, username: 'budi', full_name: 'Budi', role: 'employee', office_id: 1 },
  { id: 4, username: 'ani', full_name: 'Ani', role: 'employee', office_id: null },
  { id: 5, username: 'rudi', full_name: 'Rudi', role: 'instructor', office_id: 1 },
];

describe('KantorComponent', () => {
  let api: jasmine.SpyObj<AttendanceService>;
  let auth: { currentUser: WritableSignal<any>; isSuperAdmin: jasmine.Spy };
  let fixture: ComponentFixture<KantorComponent>;
  let c: KantorComponent;
  let bypass: jasmine.Spy;

  beforeEach(() => {
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'getAllOffices', 'getManagerOffices', 'getAllEmployees', 'createOffice', 'updateOffice',
      'deleteOffice', 'assignOffice', 'unassignOffice',
    ]);
    api.getAllOffices.and.returnValue(of({ data: [PUSAT, GOWA] }));
    api.getManagerOffices.and.returnValue(of({ data: [PUSAT] }));
    api.getAllEmployees.and.returnValue(of({ data: STAFF }));
    auth = {
      currentUser: signal<any>({ id: 1, username: 'admin', name: 'Super Admin', role: 'manager', isSuperAdmin: false }),
      isSuperAdmin: jasmine.createSpy('isSuperAdmin').and.returnValue(false),
    };
    TestBed.configureTestingModule({
      imports: [KantorComponent],
      providers: [
        { provide: AttendanceService, useValue: api },
        { provide: AuthService, useValue: auth },
      ],
    });
    // The map preview must never reach Google from a unit test: record the URL
    // the component asks for, and hand the iframe about:blank instead.
    const sanitizer = TestBed.inject(DomSanitizer);
    const real = sanitizer.bypassSecurityTrustResourceUrl.bind(sanitizer);
    bypass = spyOn(sanitizer, 'bypassSecurityTrustResourceUrl').and.callFake(() => real('about:blank'));
  });

  function create(): void {
    fixture = TestBed.createComponent(KantorComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  function text(): string {
    return (fixture.nativeElement as HTMLElement).textContent ?? '';
  }

  describe('loading', () => {
    it('loads offices, own assignments and staff, and renders the table', () => {
      create();
      expect(c.offices()).toEqual([PUSAT, GOWA]);
      expect(c.myOffices()).toEqual([PUSAT]);
      expect(c.staff().length).toBe(5);
      expect(c.loading()).toBeFalse();
      expect(c.loadingMine()).toBeFalse();

      const rows = (fixture.nativeElement as HTMLElement).querySelectorAll('tbody tr');
      expect(rows.length).toBe(2);
      expect(rows[0].textContent).toContain('Kantor Pusat');
      expect(rows[0].textContent).toContain('-5.147665, 119.432732');
      expect(rows[0].textContent).toContain('100 m');
      expect(rows[1].textContent).toContain('Alamat belum diisi');
      expect(rows[1].textContent).toContain('1.500 m');
      expect(text()).toContain('1 dari 4');
      expect(text()).not.toContain('Penugasan kantor ke manajer');
    });

    it('counts accounts per office, skipping those without one', () => {
      create();
      expect(c.headcount().get(1)).toBe(3);
      expect(c.headcount().get(2)).toBe(1);
      expect(c.headcount().size).toBe(2);
    });

    it('lists managers by display name', () => {
      create();
      expect(c.managers().map(m => m.id)).toEqual([2, 1]);
    });

    it('shows "Memuat…" while offices are on their way', () => {
      api.getAllOffices.and.returnValue(new Subject<any>());
      api.getManagerOffices.and.returnValue(new Subject<any>());
      create();
      expect(c.loading()).toBeTrue();
      expect(c.loadingMine()).toBeTrue();
      expect(text()).toContain('Memuat…');
    });

    it('treats null responses as empty lists', () => {
      api.getAllOffices.and.returnValue(of(null));
      api.getManagerOffices.and.returnValue(of(null));
      api.getAllEmployees.and.returnValue(of(null));
      create();
      expect(c.offices()).toEqual([]);
      expect(c.myOffices()).toEqual([]);
      expect(c.staff()).toEqual([]);
      expect(text()).toContain('Belum ada kantor.');
      expect(text()).toContain('Anda belum mengelola kantor mana pun.');
    });

    it('shows the gateway message when offices fail to load', () => {
      api.getAllOffices.and.returnValue(throwError(() => ({ error: { error: 'offices down' } })));
      create();
      expect(c.loading()).toBeFalse();
      expect(c.error()).toBe('offices down');
      expect(text()).toContain('offices down');
    });

    it('falls back to a generic message when an office failure carries none', () => {
      api.getAllOffices.and.returnValue(throwError(() => ({})));
      create();
      expect(c.error()).toBe('Daftar kantor tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('reports a failure to load own offices', () => {
      api.getManagerOffices.and.returnValue(throwError(() => ({ error: { error: 'mine down' } })));
      create();
      expect(c.loadingMine()).toBeFalse();
      expect(c.error()).toBe('mine down');
    });

    it('falls back to a generic message when own offices fail without one', () => {
      api.getManagerOffices.and.returnValue(throwError(() => null));
      create();
      expect(c.error()).toBe('Daftar kantor yang Anda kelola tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('drops the headcount quietly when staff fail to load', () => {
      api.getAllEmployees.and.returnValue(throwError(() => ({ status: 500 })));
      create();
      expect(c.staff()).toEqual([]);
      expect(c.error()).toBe('');
      expect(c.headcount().size).toBe(0);
    });

    it('reload clears the error and requests everything again', () => {
      api.getAllOffices.and.returnValue(throwError(() => ({ error: { error: 'x' } })));
      create();
      api.getAllOffices.and.returnValue(of({ data: [GOWA] }));
      c.reload();
      expect(c.error()).toBe('');
      expect(c.offices()).toEqual([GOWA]);
      expect(api.getAllOffices).toHaveBeenCalledTimes(2);
      expect(api.getManagerOffices).toHaveBeenCalledTimes(2);
      expect(api.getAllEmployees).toHaveBeenCalledTimes(2);
    });

    it('is at the limit with four own offices and disables "Tambah kantor"', () => {
      api.getManagerOffices.and.returnValue(of({ data: [PUSAT, GOWA, office({ id: 3 }), office({ id: 4 })] }));
      create();
      expect(c.atLimit()).toBeTrue();
      expect(c.myOfficeIds()).toEqual(new Set([1, 2, 3, 4]));
      const add = Array.from((fixture.nativeElement as HTMLElement).querySelectorAll('button'))
        .find(b => b.textContent?.includes('Tambah kantor')) as HTMLButtonElement;
      expect(add.disabled).toBeTrue();
      expect(text()).toContain('Seorang manajer mengelola paling banyak 4 kantor.');
    });
  });

  describe('super admin', () => {
    beforeEach(() => auth.isSuperAdmin.and.returnValue(true));

    it('shows the assignment panel and tags own offices', () => {
      create();
      expect(c.isSuperAdmin()).toBeTrue();
      expect(text()).toContain('Penugasan kantor ke manajer');
      const rows = (fixture.nativeElement as HTMLElement).querySelectorAll('tbody tr');
      expect(rows[0].textContent).toContain('Dikelola Anda');
      expect(rows[1].textContent).not.toContain('Dikelola Anda');
    });
  });

  describe('create / edit', () => {
    beforeEach(() => create());

    it('openAdd opens a blank form with the default radius and clock-in time', () => {
      c.form.name = 'leftover';
      c.formError.set('old');
      c.locationNote.set('old');
      c.locationError.set('old');
      c.openAdd();
      fixture.detectChanges();
      expect(c.modalOpen()).toBeTrue();
      expect(c.editing()).toBeNull();
      expect(c.form).toEqual({
        name: '', address: '', latitude: null, longitude: null,
        allowed_radius_meters: 100, clock_in_time: '08:00',
      });
      expect(c.formError()).toBe('');
      expect(c.locationNote()).toBe('');
      expect(c.locationError()).toBe('');
      expect(text()).toContain('Tambah kantor');
      expect(text()).toContain('(1 dari 4 terpakai)');
      expect((fixture.nativeElement as HTMLElement).querySelector('iframe')).toBeNull();
    });

    it('openEdit fills the form from the office and renders the map preview', () => {
      c.openEdit(office({ clock_in_time: '08:15:00' }));
      fixture.detectChanges();
      expect(c.editing()?.id).toBe(1);
      expect(c.form).toEqual({
        name: 'Kantor Pusat', address: 'Jl. Sultan Alauddin', latitude: -5.147665, longitude: 119.432732,
        allowed_radius_meters: 100, clock_in_time: '08:15',
      });
      expect(text()).toContain('Ubah kantor');
      expect((fixture.nativeElement as HTMLElement).querySelector('iframe')).not.toBeNull();
      expect(bypass).toHaveBeenCalledWith('https://maps.google.com/maps?q=-5.147665,119.432732&z=17&output=embed');
    });

    it('openEdit tolerates a missing address and clock-in time', () => {
      c.openEdit(office({ address: null, clock_in_time: null }));
      expect(c.form.address).toBe('');
      expect(c.form.clock_in_time).toBe('');
    });

    it('closeModal closes, except while saving', () => {
      c.openAdd();
      c.saving.set(true);
      c.closeModal();
      expect(c.modalOpen()).toBeTrue();
      c.saving.set(false);
      c.closeModal();
      expect(c.modalOpen()).toBeFalse();
    });

    function fillValid(): void {
      c.openAdd();
      c.form = {
        name: '  Cabang Maros  ', address: '  Jl. Poros  ', latitude: -5.0, longitude: 119.57,
        allowed_radius_meters: 200, clock_in_time: '07:45:30',
      };
    }

    it('refuses a blank name', () => {
      fillValid();
      c.form.name = '   ';
      c.save();
      expect(c.formError()).toBe('Nama kantor wajib diisi.');
      expect(api.createOffice).not.toHaveBeenCalled();
    });

    it('refuses missing, zero or out-of-range coordinates', () => {
      const message = 'Isi latitude (-90 sampai 90) dan longitude (-180 sampai 180) kantor, atau pilih "Gunakan lokasi saya".';
      const bad: Array<[number | null, number | null]> = [
        [null, 119], [-5, null], [Infinity, 119], [-5, NaN], [0, 119], [-5, 0],
        [-91, 119], [91, 119], [-5, -181], [-5, 181],
      ];
      for (const [lat, lng] of bad) {
        fillValid();
        c.form.latitude = lat;
        c.form.longitude = lng;
        c.save();
        expect(c.formError()).withContext(`${lat},${lng}`).toBe(message);
      }
      expect(api.createOffice).not.toHaveBeenCalled();
    });

    it('refuses a missing or non-positive radius', () => {
      fillValid();
      c.form.allowed_radius_meters = null;
      c.save();
      expect(c.formError()).toBe('Radius harus lebih dari 0 meter.');
      c.form.allowed_radius_meters = 0;
      c.save();
      expect(c.formError()).toBe('Radius harus lebih dari 0 meter.');
      expect(api.createOffice).not.toHaveBeenCalled();
    });

    it('refuses a malformed or missing clock-in time', () => {
      fillValid();
      c.form.clock_in_time = '24:00';
      c.save();
      expect(c.formError()).toBe('Isi jam masuk dengan format JJ:MM.');
      c.form.clock_in_time = null as unknown as string;
      c.save();
      expect(c.formError()).toBe('Isi jam masuk dengan format JJ:MM.');
      expect(api.createOffice).not.toHaveBeenCalled();
    });

    it('creates a trimmed office, then refreshes both lists', () => {
      api.createOffice.and.returnValue(of({}));
      fillValid();
      c.formError.set('old');
      c.save();
      expect(api.createOffice).toHaveBeenCalledOnceWith({
        name: 'Cabang Maros', address: 'Jl. Poros', latitude: -5.0, longitude: 119.57,
        allowed_radius_meters: 200, clock_in_time: '07:45',
      });
      expect(api.updateOffice).not.toHaveBeenCalled();
      expect(c.saving()).toBeFalse();
      expect(c.modalOpen()).toBeFalse();
      expect(c.formError()).toBe('');
      expect(api.getAllOffices).toHaveBeenCalledTimes(2);
      expect(api.getManagerOffices).toHaveBeenCalledTimes(2);
    });

    it('updates the office being edited', () => {
      api.updateOffice.and.returnValue(of({}));
      c.openEdit(GOWA);
      c.form.address = 'Jl. Baru';
      c.save();
      expect(api.updateOffice).toHaveBeenCalledOnceWith(2, {
        name: 'Cabang Gowa', address: 'Jl. Baru', latitude: -5.2, longitude: 119.45,
        allowed_radius_meters: 1500, clock_in_time: '07:30',
      });
      expect(api.createOffice).not.toHaveBeenCalled();
      expect(c.modalOpen()).toBeFalse();
    });

    it('keeps the modal open with the gateway error on failure', () => {
      api.createOffice.and.returnValue(throwError(() => ({ error: { error: 'maksimal 4 kantor' } })));
      fillValid();
      c.save();
      fixture.detectChanges();
      expect(c.saving()).toBeFalse();
      expect(c.modalOpen()).toBeTrue();
      expect(c.formError()).toBe('maksimal 4 kantor');
      expect(text()).toContain('maksimal 4 kantor');
    });

    it('falls back to a generic save error', () => {
      api.createOffice.and.returnValue(throwError(() => undefined));
      fillValid();
      c.save();
      expect(c.formError()).toBe('Data kantor belum tersimpan. Periksa isiannya, lalu coba lagi.');
    });

    it('ignores a second save while one is in flight', () => {
      api.createOffice.and.returnValue(new Subject<any>());
      fillValid();
      c.save();
      c.save();
      expect(api.createOffice).toHaveBeenCalledTimes(1);
      expect(c.saving()).toBeTrue();
    });
  });

  describe('location', () => {
    let getPosition: jasmine.Spy;

    beforeEach(() => {
      create();
      c.openAdd();
      getPosition = spyOn(navigator.geolocation, 'getCurrentPosition');
    });

    function succeedWith(accuracy: number): void {
      getPosition.and.callFake((ok: PositionCallback) =>
        ok({ coords: { latitude: -5.123456789, longitude: 119.987654321, accuracy } } as GeolocationPosition));
    }

    function failWith(code: number): void {
      getPosition.and.callFake((_ok: PositionCallback, fail: PositionErrorCallback) =>
        fail({ code, PERMISSION_DENIED: 1, POSITION_UNAVAILABLE: 2, TIMEOUT: 3, message: '' } as GeolocationPositionError));
    }

    it('says so when the browser has no geolocation', () => {
      const descriptor = Object.getOwnPropertyDescriptor(Navigator.prototype, 'geolocation')!;
      delete (Navigator.prototype as any).geolocation;
      try {
        c.locationNote.set('old');
        c.useMyLocation();
      } finally {
        Object.defineProperty(Navigator.prototype, 'geolocation', descriptor);
      }
      expect(c.locationNote()).toBe('');
      expect(c.locationError()).toBe('Browser ini tidak mendukung lokasi. Isi koordinat secara manual.');
      expect(c.locating()).toBeFalse();
      expect(getPosition).not.toHaveBeenCalled();
    });

    // Pass 33: a fix that arrives after the modal moved on is dropped.
    it('drops a fix that arrives after the form was closed or reopened on another office', () => {
      let deliver!: PositionCallback;
      getPosition.and.callFake((ok: PositionCallback) => { deliver = ok; });
      c.useMyLocation();
      c.closeModal();
      c.openEdit({
        id: 7, name: 'Kantor Lain', address: '', latitude: -3.9, longitude: 122.5,
        allowed_radius_meters: 100, clock_in_time: '08:00', is_active: true,
      });
      deliver({ coords: { latitude: -5.1, longitude: 119.9, accuracy: 5 } } as GeolocationPosition);
      expect(c.form.latitude).toBe(-3.9);
      expect(c.form.longitude).toBe(122.5);
      expect(c.locationNote()).toBe('');
      expect(c.locating()).toBeFalse();
    });

    it('fills the coordinates to seven decimals and reports the accuracy', () => {
      succeedWith(12.4);
      c.locationError.set('old');
      c.useMyLocation();
      expect(getPosition).toHaveBeenCalledOnceWith(
        jasmine.any(Function), jasmine.any(Function),
        { enableHighAccuracy: true, timeout: 10000, maximumAge: 0 },
      );
      expect(c.form.latitude).toBe(-5.1234568);
      expect(c.form.longitude).toBe(119.9876543);
      expect(c.locationNote()).toBe('Lokasi terisi (akurasi ±12 m). Periksa titiknya di peta.');
      expect(c.locationError()).toBe('');
      expect(c.locating()).toBeFalse();
    });

    it('warns when the accuracy is coarser than the radius', () => {
      succeedWith(850);
      c.useMyLocation();
      expect(c.locationNote()).toBe(
        'Akurasi ±850 m — lebih besar dari radius 100 m. Periksa titiknya di peta dan koreksi bila perlu.');
    });

    it('does not compare against a radius that is not filled in', () => {
      succeedWith(850);
      c.form.allowed_radius_meters = null;
      c.useMyLocation();
      expect(c.locationNote()).toBe('Lokasi terisi (akurasi ±850 m). Periksa titiknya di peta.');
    });

    it('explains a denied permission', () => {
      failWith(1);
      c.useMyLocation();
      expect(c.locationError()).toContain('Izin lokasi ditolak.');
      expect(c.locating()).toBeFalse();
      expect(c.form.latitude).toBeNull();
    });

    it('explains a timeout', () => {
      failWith(3);
      c.useMyLocation();
      expect(c.locationError()).toBe('Waktu habis saat mengambil lokasi. Coba lagi.');
    });

    it('explains an unavailable position', () => {
      failWith(2);
      c.useMyLocation();
      expect(c.locationError()).toBe('Lokasi tidak tersedia. Isi koordinat secara manual.');
    });

    it('shows "Mengambil lokasi…" while waiting for the device', () => {
      c.useMyLocation(); // the spy never calls back
      fixture.detectChanges();
      expect(c.locating()).toBeTrue();
      expect(text()).toContain('Mengambil lokasi…');
    });
  });

  describe('map preview', () => {
    beforeEach(() => create());

    it('is null until the coordinates are a real point', () => {
      c.openAdd();
      expect(c.previewUrl()).toBeNull();
      c.form.latitude = -5.1;
      expect(c.previewUrl()).toBeNull();
      expect(bypass).not.toHaveBeenCalled();
    });

    it('reuses the same URL object until a coordinate changes', () => {
      c.openAdd();
      c.form.latitude = -5.1;
      c.form.longitude = 119.4;
      const first = c.previewUrl();
      expect(first).not.toBeNull();
      expect(c.previewUrl()).toBe(first);
      expect(bypass).toHaveBeenCalledTimes(1);
      expect(bypass).toHaveBeenCalledWith('https://maps.google.com/maps?q=-5.1,119.4&z=17&output=embed');

      c.form.longitude = 119.5;
      const second = c.previewUrl();
      expect(second).not.toBe(first);
      expect(bypass).toHaveBeenCalledTimes(2);
      expect(bypass.calls.mostRecent().args[0]).toBe('https://maps.google.com/maps?q=-5.1,119.5&z=17&output=embed');
    });

    it('builds plain links and display text', () => {
      expect(c.mapsUrl(PUSAT)).toBe('https://www.google.com/maps?q=-5.147665,119.432732');
      expect(c.coordText(office({ latitude: -5.1, longitude: 119 }))).toBe('-5.100000, 119.000000');
      expect(c.radiusText(1500)).toBe('1.500 m');
      expect(c.radiusText(99.6)).toBe('100 m');
      expect(c.personName(STAFF[0] as any)).toBe('Super Admin');
      expect(c.personName(STAFF[1] as any)).toBe('mgr2');
      expect(c.personName({ id: 9, username: 'nofull', role: 'manager' } as any)).toBe('nofull');
    });
  });

  describe('delete', () => {
    let confirmSpy: jasmine.Spy;

    beforeEach(() => {
      create();
      confirmSpy = spyOn(window, 'confirm').and.returnValue(true);
    });

    it('warns about accounts still registered there', () => {
      api.deleteOffice.and.returnValue(of({}));
      c.remove(PUSAT);
      const message = confirmSpy.calls.mostRecent().args[0] as string;
      expect(message).toContain('Hapus kantor "Kantor Pusat"?');
      expect(message).toContain('Kantor yang sudah punya riwayat absensi tidak bisa dihapus.');
      expect(message).toContain('3 akun masih terdaftar di kantor ini.');
    });

    it('leaves the headcount warning out for an office without accounts', () => {
      api.deleteOffice.and.returnValue(of({}));
      c.remove(office({ id: 7, name: 'Kosong' }));
      const message = confirmSpy.calls.mostRecent().args[0] as string;
      expect(message).toBe('Hapus kantor "Kosong"?\n\nKantor yang sudah punya riwayat absensi tidak bisa dihapus.');
    });

    it('does nothing when the manager cancels', () => {
      confirmSpy.and.returnValue(false);
      c.remove(PUSAT);
      expect(api.deleteOffice).not.toHaveBeenCalled();
      expect(c.busyId()).toBeNull();
    });

    it('removes the row and refreshes own offices on success', () => {
      api.deleteOffice.and.returnValue(of({}));
      c.error.set('old');
      c.remove(PUSAT);
      fixture.detectChanges();
      expect(api.deleteOffice).toHaveBeenCalledOnceWith(1);
      expect(c.busyId()).toBeNull();
      expect(c.error()).toBe('');
      expect(c.offices()).toEqual([GOWA]);
      expect(api.getManagerOffices).toHaveBeenCalledTimes(2);
      expect((fixture.nativeElement as HTMLElement).querySelectorAll('tbody tr').length).toBe(1);
    });

    it('shows the gateway refusal and keeps the row', () => {
      api.deleteOffice.and.returnValue(throwError(() => ({ error: { error: 'punya riwayat absensi' } })));
      c.remove(PUSAT);
      expect(c.busyId()).toBeNull();
      expect(c.error()).toBe('punya riwayat absensi');
      expect(c.offices().length).toBe(2);
    });

    it('falls back to a generic delete error', () => {
      api.deleteOffice.and.returnValue(throwError(() => ({})));
      c.remove(PUSAT);
      expect(c.error()).toBe('Kantor belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
    });

    it('ignores another delete while one is in flight', () => {
      api.deleteOffice.and.returnValue(new Subject<any>());
      c.remove(PUSAT);
      fixture.detectChanges();
      expect(c.busyId()).toBe(1);
      expect(text()).toContain('Menghapus…');
      c.remove(GOWA);
      expect(api.deleteOffice).toHaveBeenCalledTimes(1);
      expect(confirmSpy).toHaveBeenCalledTimes(1);
    });
  });

  describe('assignment', () => {
    beforeEach(() => {
      auth.isSuperAdmin.and.returnValue(true);
      create();
    });

    it('does nothing until both a manager and an office are picked', () => {
      c.changeAssignment('assign');
      c.assign = { managerId: 2, officeId: null };
      c.changeAssignment('assign');
      c.assign = { managerId: null, officeId: 1 };
      c.changeAssignment('unassign');
      expect(api.assignOffice).not.toHaveBeenCalled();
      expect(api.unassignOffice).not.toHaveBeenCalled();
    });

    it('ignores a second request while one is in flight', () => {
      api.assignOffice.and.returnValue(new Subject<any>());
      c.assign = { managerId: 2, officeId: 1 };
      c.changeAssignment('assign');
      c.changeAssignment('unassign');
      expect(api.assignOffice).toHaveBeenCalledTimes(1);
      expect(api.unassignOffice).not.toHaveBeenCalled();
      expect(c.assignBusy()).toBeTrue();
    });

    it('assigns an office to another manager and reports it by name', () => {
      api.assignOffice.and.returnValue(of({}));
      c.assignError.set('old');
      c.assign = { managerId: 2, officeId: 2 };
      c.changeAssignment('assign');
      fixture.detectChanges();
      expect(api.assignOffice).toHaveBeenCalledOnceWith({ manager_id: 2, office_id: 2 });
      expect(c.assignBusy()).toBeFalse();
      expect(c.assignError()).toBe('');
      expect(c.assignNotice()).toBe('Cabang Gowa sekarang dikelola mgr2.');
      expect(text()).toContain('Cabang Gowa sekarang dikelola mgr2.');
      // Not the caller's own assignment, so "Kantor yang saya kelola" is untouched.
      expect(api.getManagerOffices).toHaveBeenCalledTimes(1);
    });

    it('refreshes own offices after changing the caller\'s own assignment', () => {
      api.unassignOffice.and.returnValue(of({}));
      c.assign = { managerId: 1, officeId: 1 };
      c.changeAssignment('unassign');
      expect(api.unassignOffice).toHaveBeenCalledOnceWith({ manager_id: 1, office_id: 1 });
      expect(c.assignNotice()).toBe('Kantor Pusat tidak lagi dikelola Super Admin.');
      expect(api.getManagerOffices).toHaveBeenCalledTimes(2);
    });

    it('falls back to generic words for a manager or office it does not know', () => {
      api.unassignOffice.and.returnValue(of({}));
      auth.currentUser.set(null);
      c.assign = { managerId: 99, officeId: 98 };
      c.changeAssignment('unassign');
      expect(c.assignNotice()).toBe('kantor tidak lagi dikelola manajer.');
      expect(api.getManagerOffices).toHaveBeenCalledTimes(1);
    });

    it('shows the gateway refusal', () => {
      api.assignOffice.and.returnValue(throwError(() => ({ error: { error: 'sudah 4 kantor' } })));
      c.assignNotice.set('old');
      c.assign = { managerId: 2, officeId: 1 };
      c.changeAssignment('assign');
      expect(c.assignBusy()).toBeFalse();
      expect(c.assignNotice()).toBe('');
      expect(c.assignError()).toBe('sudah 4 kantor');
    });

    it('falls back to a generic assignment error', () => {
      api.unassignOffice.and.returnValue(throwError(() => null));
      c.assign = { managerId: 2, officeId: 1 };
      c.changeAssignment('unassign');
      expect(c.assignError()).toBe('Penugasan kantor belum berubah. Periksa koneksi Anda, lalu coba lagi.');
    });
  });
});
