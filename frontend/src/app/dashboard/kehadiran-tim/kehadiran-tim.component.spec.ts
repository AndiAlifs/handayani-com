import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { KehadiranTimComponent } from './kehadiran-tim.component';
import { AttendanceService } from '../../core/services/attendance.service';

describe('KehadiranTimComponent', () => {
  let fixture: ComponentFixture<KehadiranTimComponent>;
  let component: KehadiranTimComponent;
  let api: jasmine.SpyObj<AttendanceService>;

  const el = () => fixture.nativeElement as HTMLElement;
  const defaultSummary = { total: 0, present_ontime: 0, present_late: 0, present_outside: 0, on_leave: 0, absent: 0 };

  function create() {
    fixture = TestBed.createComponent(KehadiranTimComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', ['getDailyAttendance']);
    TestBed.configureTestingModule({
      imports: [KehadiranTimComponent],
      providers: [{ provide: AttendanceService, useValue: api }],
    });
  });

  afterEach(() => fixture?.destroy());

  it('shows the day\'s summary, the configured minimum and one row per employee', () => {
    api.getDailyAttendance.and.returnValue(of({
      data: [
        { user_id: 1, username: 'budi', full_name: 'Budi Santoso', status: 'present_ontime',
          clock_in_time: '2026-11-27T07:55:00', clock_out_time: '2026-11-27T16:30:00',
          work_hours: 8.58, work_hours_status: 'Terpenuhi' },
        { user_id: 2, username: 'ani', status: 'present_late', minutes_late: 20,
          clock_in_time: '2026-11-27T08:20:00', work_hours: 5, work_hours_status: 'Kurang' },
        { user_id: 3, username: 'citra', full_name: 'Citra', status: 'on_leave',
          leave_reason: 'Sakit', leave_status: 'approved' },
        { user_id: 4, username: 'dodi', status: 'on_leave', leave_reason: 'Keluarga' },
        { user_id: 5, username: 'eka', status: 'absent' },
      ],
      summary: { total: 5, present_ontime: 1, present_late: 1, on_leave: 2, absent: 1 },
      minimum_work_hours: 7,
    }));
    create();

    expect(api.getDailyAttendance).toHaveBeenCalledTimes(1);
    expect(component.loading).toBeFalse();
    expect(component.dailyAttendance.length).toBe(5);
    expect(component.dailySummary.on_leave).toBe(2);
    expect(component.minimumWorkHours).toBe(7);

    expect(el().querySelector('.page-subtitle')!.textContent).toContain('minimum 7 jam');
    const tiles = Array.from(el().querySelectorAll('.tile-value')).map(t => t.textContent!.trim());
    // Total, on time, late, outside the radius (absent from an older body: 0), leave, absent.
    expect(tiles).toEqual(['5', '1', '1', '0', '2', '1']);

    const rows = el().querySelectorAll('tbody tr');
    expect(rows.length).toBe(5);
    expect(rows[0].textContent).toContain('Budi Santoso');
    expect(rows[0].textContent).toContain('Tepat waktu');
    expect(rows[0].textContent).toContain('07:55');
    expect(rows[0].textContent).toContain('8.6 jam');
    expect(rows[0].querySelector('.sub-line.under')).toBeNull();
    expect(rows[1].textContent).toContain('Terlambat 20 menit');
    expect(rows[1].querySelector('.under')!.textContent).toContain('Kurang');
    expect(rows[2].textContent).toContain('Status cuti: disetujui');
    expect(rows[3].textContent).toContain('Keluarga');
    expect(rows[3].textContent).not.toContain('Status cuti');
    expect(rows[4].textContent).toContain('Belum absen');
  });

  // Pass 35: outside every office radius is its own state, never "on time".
  it('shows a clock-in outside every radius as such, with its own tile', () => {
    api.getDailyAttendance.and.returnValue(of({
      data: [{ user_id: 6, username: 'fajar', status: 'present_outside', clock_in_time: '2026-11-27T11:00:00' }],
      summary: { total: 1, present_ontime: 0, present_late: 0, present_outside: 1, on_leave: 0, absent: 0 },
    }));
    create();
    const tiles = Array.from(el().querySelectorAll('.tile-value')).map(t => t.textContent!.trim());
    expect(tiles).toEqual(['1', '0', '0', '1', '0', '0']);
    const row = el().querySelector('tbody tr')!;
    expect(row.textContent).toContain('Di luar radius');
    expect(row.textContent).not.toContain('Tepat waktu');
    expect(row.textContent).not.toContain('Belum absen');
  });

  it('keeps the defaults when the body carries no data, summary or minimum', () => {
    api.getDailyAttendance.and.returnValue(of({}));
    create();
    expect(component.dailyAttendance).toEqual([]);
    expect(component.dailySummary).toEqual(defaultSummary);
    expect(component.minimumWorkHours).toBe(8);
    expect(el().textContent).toContain('Belum ada data pegawai untuk kantor Anda hari ini.');
  });

  it('shows an error when the read fails', () => {
    api.getDailyAttendance.and.returnValue(throwError(() => ({ status: 500 })));
    create();
    expect(component.loading).toBeFalse();
    expect(component.error).toBe('Data absensi hari ini tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
    expect(el().querySelector('.form-error')!.textContent).toContain('Data absensi hari ini tidak bisa dimuat.');
  });

  it('reload re-reads, showing the loading state and clearing the old error', () => {
    api.getDailyAttendance.and.returnValue(throwError(() => ({ status: 500 })));
    create();
    const pending = new Subject<any>();
    api.getDailyAttendance.and.returnValue(pending);

    const btn = el().querySelector('.header-actions button') as HTMLButtonElement;
    btn.click();
    fixture.detectChanges();
    expect(component.loading).toBeTrue();
    expect(component.error).toBe('');
    expect(btn.disabled).toBeTrue();
    expect(btn.textContent).toContain('Memuat…');
    expect(el().textContent).toContain('Memuat data…');

    pending.next({ data: [] });
    fixture.detectChanges();
    expect(component.loading).toBeFalse();
    expect(btn.textContent).toContain('Muat ulang');
  });
});
