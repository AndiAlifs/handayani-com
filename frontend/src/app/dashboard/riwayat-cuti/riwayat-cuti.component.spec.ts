import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { RiwayatCutiComponent } from './riwayat-cuti.component';
import { environment } from '../../../environments/environment';

const historyUrl = `${environment.apiBaseUrl}/api/attendance/my-leave/history`;

describe('RiwayatCutiComponent', () => {
  beforeEach(() => TestBed.configureTestingModule({
    imports: [RiwayatCutiComponent],
    providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
  }));
  it('renders', () => {
    const f = TestBed.createComponent(RiwayatCutiComponent);
    f.detectChanges();
    expect(f.componentInstance).toBeTruthy();
  });

  describe('behaviour', () => {
    let fixture: ComponentFixture<RiwayatCutiComponent>;
    let component: RiwayatCutiComponent;
    let http: HttpTestingController;
    const el = () => fixture.nativeElement as HTMLElement;

    beforeEach(() => {
      http = TestBed.inject(HttpTestingController);
      fixture = TestBed.createComponent(RiwayatCutiComponent);
      component = fixture.componentInstance;
      fixture.detectChanges();
    });

    afterEach(() => http.verify());

    it('loads and lists the leave history with status and duration', () => {
      expect(component.loading()).toBeTrue();
      expect(el().textContent).toContain('Memuat data…');
      const req = http.expectOne(historyUrl);
      expect(req.request.method).toBe('GET');
      req.flush({ data: [
        { id: 3, start_date: '2026-12-01', end_date: '2026-12-03', reason: 'Keluarga', status: 'approved' },
        { id: 4, start_date: '2026-12-10', end_date: '2026-12-10', reason: 'Sakit', status: 'pending' },
      ] });
      fixture.detectChanges();

      expect(component.loading()).toBeFalse();
      expect(component.leaveHistory().length).toBe(2);
      const rows = el().querySelectorAll('tbody tr');
      expect(rows.length).toBe(2);
      expect(rows[0].textContent).toContain('1 Desember 2026');
      expect(rows[0].textContent).toContain('3 hari');
      expect(rows[0].textContent).toContain('Disetujui');
      expect(rows[0].querySelector('.status-pill')!.classList).toContain('is-ok');
      expect(rows[1].textContent).toContain('1 hari');
      expect(rows[1].textContent).toContain('Menunggu');
    });

    it('shows the empty state when the body has no data', () => {
      http.expectOne(historyUrl).flush({});
      fixture.detectChanges();
      expect(component.leaveHistory()).toEqual([]);
      expect(el().textContent).toContain('Belum ada riwayat cuti.');
    });

    it('shows an error message when the read fails', () => {
      http.expectOne(historyUrl).flush(null, { status: 500, statusText: 'Server Error' });
      fixture.detectChanges();
      expect(component.loading()).toBeFalse();
      expect(component.errorMessage()).toBe('Riwayat cuti tidak bisa dimuat. Periksa koneksi Anda, lalu muat ulang halaman.');
      expect(el().querySelector('.form-error')!.textContent).toContain('Riwayat cuti tidak bisa dimuat.');
    });

    it('a reload clears the previous error', () => {
      http.expectOne(historyUrl).flush(null, { status: 500, statusText: 'Server Error' });
      component.load();
      expect(component.errorMessage()).toBe('');
      http.expectOne(historyUrl).flush({ data: [] });
    });

    it('statusText names each status in Indonesian and upper-cases anything else', () => {
      http.expectOne(historyUrl).flush({ data: [] });
      expect(component.statusText('approved')).toBe('Disetujui');
      expect(component.statusText('rejected')).toBe('Ditolak');
      expect(component.statusText('pending')).toBe('Menunggu');
      expect(component.statusText('cancelled')).toBe('CANCELLED');
    });

    it('calculateDuration counts both ends', () => {
      http.expectOne(historyUrl).flush({ data: [] });
      expect(component.calculateDuration('2026-12-01', '2026-12-01')).toBe(1);
      expect(component.calculateDuration('2026-12-01', '2026-12-05')).toBe(5);
      expect(component.calculateDuration('2026-12-05', '2026-12-01')).toBe(5);
    });
  });
});
