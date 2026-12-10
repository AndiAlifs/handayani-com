import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { RiwayatAbsensiComponent } from './riwayat-absensi.component';
import { environment } from '../../../environments/environment';

const historyUrl = (offset: number) =>
  `${environment.apiBaseUrl}/api/attendance/my-attendance/history?limit=50&offset=${offset}`;

describe('RiwayatAbsensiComponent', () => {
  beforeEach(() => TestBed.configureTestingModule({
    imports: [RiwayatAbsensiComponent],
    providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
  }));
  it('renders', () => {
    const f = TestBed.createComponent(RiwayatAbsensiComponent);
    f.detectChanges();
    expect(f.componentInstance).toBeTruthy();
  });

  describe('behaviour', () => {
    let fixture: ComponentFixture<RiwayatAbsensiComponent>;
    let component: RiwayatAbsensiComponent;
    let http: HttpTestingController;

    const el = () => fixture.nativeElement as HTMLElement;
    const rec = (over: any = {}) => ({
      id: 1,
      clock_in_time: '2026-11-27T08:05:00+08:00',
      clock_out_time: '2026-11-27T17:10:00+08:00',
      status: 'approved',
      distance: 42.4,
      work_hours: 9.08,
      is_late: false,
      minutes_late: 0,
      latitude: -8.65,
      longitude: 115.21,
      approved_office: { id: 1, name: 'Kantor Pusat', address: 'Jl. Gatot Subroto' },
      ...over,
    });

    beforeEach(() => {
      http = TestBed.inject(HttpTestingController);
      fixture = TestBed.createComponent(RiwayatAbsensiComponent);
      component = fixture.componentInstance;
      fixture.detectChanges();
    });

    afterEach(() => http.verify());

    it('loads the first page and shows each record', () => {
      expect(component.isLoading()).toBeTrue();
      expect(el().textContent).toContain('Memuat data…');
      const req = http.expectOne(historyUrl(0));
      expect(req.request.method).toBe('GET');
      req.flush({
        data: [
          rec(),
          rec({ id: 2, clock_out_time: undefined, work_hours: null, approved_office: undefined }),
          rec({ id: 3, is_late: true, minutes_late: 15 }),
          rec({ id: 4, status: 'rejected' }),
          rec({ id: 5, status: 'pending' }),
        ],
        total: 5,
      });
      fixture.detectChanges();

      expect(component.isLoading()).toBeFalse();
      expect(component.records().length).toBe(5);
      expect(component.total()).toBe(5);
      expect(component.totalPages()).toBe(1);
      const rows = el().querySelectorAll('tbody tr');
      expect(rows.length).toBe(5);
      expect(rows[0].textContent).toContain('Kantor Pusat');
      expect(rows[0].textContent).toContain('9.1 jam');
      expect(rows[0].textContent).toContain('42 m');
      expect(rows[0].textContent).toContain('Tepat waktu');
      expect(rows[1].textContent).toContain('Belum absen pulang');
      expect(rows[1].textContent).toContain('Di luar radius');
      // Pass 35: lateness is never judged outside every radius, so it is not
      // "on time"; a rejected or pending clock-in says so.
      expect(rows[1].textContent).not.toContain('Tepat waktu');
      expect(rows[2].textContent).toContain('Terlambat 15 menit');
      expect(rows[3].textContent).toContain('Ditolak');
      expect(rows[3].textContent).not.toContain('Tepat waktu');
      expect(rows[4].textContent).toContain('Menunggu persetujuan');
      expect(el().querySelector('.page-subtitle')!.textContent).toContain('Total 5 catatan.');
      // One page only: no pager.
      expect(el().querySelector('.pager')).toBeNull();
    });

    it('shows the empty state when the body has no data or total', () => {
      http.expectOne(historyUrl(0)).flush({});
      fixture.detectChanges();
      expect(component.records()).toEqual([]);
      expect(component.total()).toBe(0);
      expect(component.totalPages()).toBe(1);
      expect(el().textContent).toContain('Belum ada riwayat absensi.');
    });

    it('shows an error message when the read fails', () => {
      http.expectOne(historyUrl(0)).flush({ error: 'x' }, { status: 500, statusText: 'Server Error' });
      fixture.detectChanges();
      expect(component.isLoading()).toBeFalse();
      expect(component.errorMessage()).toBe('Riwayat absensi tidak bisa dimuat. Periksa koneksi Anda, lalu muat ulang halaman.');
      expect(el().querySelector('.form-error')!.textContent).toContain('Riwayat absensi tidak bisa dimuat.');
    });

    it('pages forward and back with the matching offset, and stops at both ends', () => {
      http.expectOne(historyUrl(0)).flush({ data: [rec()], total: 120 });
      fixture.detectChanges();
      expect(component.totalPages()).toBe(3);
      expect(el().querySelector('.pager-label')!.textContent).toContain('Halaman 1 dari 3');

      // Already on the first page: nothing to go back to.
      component.prevPage();
      http.expectNone(historyUrl(0));
      expect(component.currentPage()).toBe(1);

      const buttons = el().querySelectorAll('.pager button');
      expect((buttons[0] as HTMLButtonElement).disabled).toBeTrue();
      (buttons[1] as HTMLButtonElement).click();
      expect(component.currentPage()).toBe(2);
      expect(component.offset).toBe(50);
      http.expectOne(historyUrl(50)).flush({ data: [rec({ id: 51 })], total: 120 });

      component.nextPage();
      http.expectOne(historyUrl(100)).flush({ data: [rec({ id: 101 })], total: 120 });
      expect(component.currentPage()).toBe(3);

      // On the last page: nothing further.
      component.nextPage();
      http.expectNone(historyUrl(150));
      expect(component.currentPage()).toBe(3);

      component.prevPage();
      http.expectOne(historyUrl(50)).flush({ data: [rec({ id: 51 })], total: 120 });
      expect(component.currentPage()).toBe(2);
    });

    it('formats the day and time in Indonesian', () => {
      http.expectOne(historyUrl(0)).flush({ data: [] });
      expect(component.formatDate('2026-11-27T08:05:00+08:00')).toBe('Jumat, 27 November 2026');
      expect(component.formatTime('2026-11-27T08:05:00+08:00')).toMatch(/^08.05$/);
    });

    it('opens the clock-in location in Google Maps', () => {
      const open = spyOn(window, 'open');
      http.expectOne(historyUrl(0)).flush({ data: [rec()], total: 1 });
      fixture.detectChanges();
      (el().querySelector('tbody button') as HTMLButtonElement).click();
      expect(open).toHaveBeenCalledWith('https://www.google.com/maps?q=-8.65,115.21', '_blank', 'noopener');
    });
  });
});
