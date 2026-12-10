import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { AbsensiComponent } from './absensi.component';
import { environment } from '../../../environments/environment';

const url = (p: string) => `${environment.apiBaseUrl}/api/attendance${p}`;

describe('AbsensiComponent', () => {
  beforeEach(() => TestBed.configureTestingModule({
    imports: [AbsensiComponent],
    providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
  }));
  it('renders', () => {
    const f = TestBed.createComponent(AbsensiComponent);
    f.detectChanges();
    expect(f.componentInstance).toBeTruthy();
  });

  describe('behaviour', () => {
    let fixture: ComponentFixture<AbsensiComponent>;
    let component: AbsensiComponent;
    let http: HttpTestingController;

    const el = () => fixture.nativeElement as HTMLElement;
    const buttons = () => el().querySelectorAll('.clock-actions button') as NodeListOf<HTMLButtonElement>;

    /** Answers the geolocation prompt with a fix, or a refusal. */
    function stubGeolocation(result: 'ok' | 'denied') {
      return spyOn(navigator.geolocation, 'getCurrentPosition').and.callFake(
        (ok: PositionCallback, fail?: PositionErrorCallback | null) => {
          if (result === 'ok') ok({ coords: { latitude: -8.65, longitude: 115.21 } } as GeolocationPosition);
          else fail!({ code: 1 } as GeolocationPositionError);
        });
    }

    beforeEach(() => {
      http = TestBed.inject(HttpTestingController);
      fixture = TestBed.createComponent(AbsensiComponent);
      component = fixture.componentInstance;
      fixture.detectChanges();
    });

    afterEach(() => http.verify());

    it('shows today\'s status with clock-in, clock-out and lateness', () => {
      // The gateway's real shape: the record inside { data }.
      http.expectOne(url('/my-attendance/today')).flush({ data: {
        status: 'approved',
        is_late: true,
        minutes_late: 7,
        clock_in_time: '2026-11-27T08:07:00',
        clock_out_time: '2026-11-27T17:00:00',
      } });
      fixture.detectChanges();
      expect(component.today().status).toBe('approved');
      const card = el().querySelector('.today-card')!.textContent!;
      expect(card).toContain('Hadir');
      expect(card).not.toContain('approved');
      expect(card).toContain('Terlambat 7 menit');
      expect(card).toContain('08:07');
      expect(card).toContain('17:00');
    });

    it('shows clock-in only while not yet clocked out', () => {
      http.expectOne(url('/my-attendance/today')).flush({ data: { status: 'approved', clock_in_time: '2026-11-27T08:00:00' } });
      fixture.detectChanges();
      const card = el().querySelector('.today-card')!.textContent!;
      expect(card).toContain('Masuk');
      expect(card).not.toContain('Pulang');
      expect(card).not.toContain('Terlambat');
    });

    it('shows "Belum absen" before the first clock-in', () => {
      http.expectOne(url('/my-attendance/today')).flush({ data: null, message: 'Belum melakukan clock-in hari ini' });
      fixture.detectChanges();
      expect(component.today()).toBeNull();
      expect(el().querySelector('.today-card')!.textContent).toContain('Belum absen');
    });

    it('shows "Belum absen" when today\'s read fails', () => {
      http.expectOne(url('/my-attendance/today')).flush({ data: { status: 'stale' } });
      expect(component.today()).toEqual({ status: 'stale' });
      component.refresh();
      http.expectOne(url('/my-attendance/today')).flush(null, { status: 404, statusText: 'Not Found' });
      fixture.detectChanges();
      expect(component.today()).toBeNull();
      expect(el().querySelector('.today-card')!.textContent).toContain('Belum absen');
    });

    describe('clock-in', () => {
      beforeEach(() => http.expectOne(url('/my-attendance/today')).flush(null));

      it('refuses without geolocation support', () => {
        spyOnProperty(navigator, 'geolocation', 'get').and.returnValue(undefined as any);
        component.clockIn();
        expect(component.error()).toBe('Browser ini tidak bisa membaca lokasi. Buka halaman ini di browser lain, misalnya Chrome.');
        expect(component.loading()).toBeFalse();
      });

      it('asks for location permission when it is denied', () => {
        stubGeolocation('denied');
        component.error.set('lama');
        buttons()[0].click();
        expect(component.loading()).toBeFalse();
        expect(component.error()).toBe('Lokasi Anda belum terbaca. Izinkan akses lokasi di browser, lalu coba lagi.');
      });

      it('posts the position, reports the status and refreshes today', () => {
        const geo = stubGeolocation('ok');
        buttons()[0].click();
        expect(geo.calls.mostRecent().args[2]).toEqual({ enableHighAccuracy: true, timeout: 10000 });
        expect(component.loading()).toBeTrue();
        fixture.detectChanges();
        expect(el().textContent).toContain('Mengambil lokasi GPS…');
        expect(buttons()[0].disabled).toBeTrue();

        const req = http.expectOne(url('/clock-in'));
        expect(req.request.method).toBe('POST');
        expect(req.request.body).toEqual({ latitude: -8.65, longitude: 115.21 });
        req.flush({ status: 'approved' });

        expect(component.loading()).toBeFalse();
        expect(component.message()).toBe('Absen masuk tercatat.');
        http.expectOne(url('/my-attendance/today')).flush({ status: 'approved' });
        fixture.detectChanges();
        expect(el().querySelector('.notice.is-ok')!.textContent).toContain('Absen masuk tercatat.');
      });

      it("explains a pending clock-in with the gateway's reason", () => {
        stubGeolocation('ok');
        component.clockIn();
        http.expectOne(url('/clock-in')).flush({ status: 'pending', message: 'Absen masuk berhasil. Anda di luar radius kantor.' });
        expect(component.message()).toBe('Absen masuk berhasil. Anda di luar radius kantor. Menunggu persetujuan manajer.');
        http.expectOne(url('/my-attendance/today')).flush({ status: 'pending' });

        // A later failure does not sit beside that success.
        component.clockIn();
        http.expectOne(url('/clock-in')).flush({ error: 'Sudah clock-in hari ini' }, { status: 409, statusText: 'Conflict' });
        expect(component.message()).toBe('');
        expect(component.error()).toBe('Sudah clock-in hari ini');
      });

      it('shows the gateway error, or a default', () => {
        stubGeolocation('ok');
        component.clockIn();
        http.expectOne(url('/clock-in')).flush({ error: 'Sudah clock-in hari ini' }, { status: 409, statusText: 'Conflict' });
        expect(component.loading()).toBeFalse();
        expect(component.error()).toBe('Sudah clock-in hari ini');
        fixture.detectChanges();
        expect(el().querySelector('.notice.is-danger')!.textContent).toContain('Sudah clock-in hari ini');

        component.clockIn();
        http.expectOne(url('/clock-in')).flush(null, { status: 500, statusText: 'Server Error' });
        expect(component.error()).toBe('Absen masuk belum tercatat. Periksa koneksi Anda, lalu coba lagi.');
      });
    });

    describe('clock-out', () => {
      beforeEach(() => http.expectOne(url('/my-attendance/today')).flush(null));

      it('refuses without geolocation support', () => {
        spyOnProperty(navigator, 'geolocation', 'get').and.returnValue(undefined as any);
        component.clockOut();
        expect(component.error()).toBe('Browser ini tidak bisa membaca lokasi. Buka halaman ini di browser lain, misalnya Chrome.');
      });

      it('posts the position, confirms and refreshes today', () => {
        stubGeolocation('ok');
        buttons()[1].click();
        const req = http.expectOne(url('/clock-out'));
        expect(req.request.method).toBe('POST');
        expect(req.request.body).toEqual({ latitude: -8.65, longitude: 115.21 });
        req.flush({});
        expect(component.loading()).toBeFalse();
        expect(component.message()).toBe('Absen pulang tercatat.');
        http.expectOne(url('/my-attendance/today')).flush({ status: 'approved' });
      });

      it('shows the gateway error, or a default', () => {
        stubGeolocation('ok');
        component.clockOut();
        http.expectOne(url('/clock-out')).flush({ error: 'Belum clock-in' }, { status: 400, statusText: 'Bad Request' });
        expect(component.loading()).toBeFalse();
        expect(component.error()).toBe('Belum clock-in');

        component.clockOut();
        http.expectOne(url('/clock-out')).flush(null, { status: 500, statusText: 'Server Error' });
        expect(component.error()).toBe('Absen pulang belum tercatat. Periksa koneksi Anda, lalu coba lagi.');
      });
    });
  });
});
