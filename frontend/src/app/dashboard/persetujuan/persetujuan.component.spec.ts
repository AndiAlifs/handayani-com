import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Observable, Subject, of, throwError } from 'rxjs';
import { PersetujuanComponent } from './persetujuan.component';
import { AttendanceService } from '../../core/services/attendance.service';

describe('PersetujuanComponent', () => {
  let fixture: ComponentFixture<PersetujuanComponent>;
  let component: PersetujuanComponent;
  let api: jasmine.SpyObj<AttendanceService>;

  const el = () => fixture.nativeElement as HTMLElement;
  const qa = (sel: string) => Array.from(el().querySelectorAll(sel)) as HTMLElement[];
  const httpError = (body?: any) => throwError(() => ({ status: 500, error: body }));

  const clockIn = (over: any = {}) => ({
    id: 1,
    clock_in_time: '2026-11-27T08:10:00+08:00',
    latitude: -8.65,
    longitude: 115.21,
    distance: 350.4,
    is_late: false,
    minutes_late: 0,
    user: { id: 10, username: 'budi', full_name: 'Budi Santoso' },
    ...over,
  });

  const leave = (over: any = {}) => ({
    id: 1,
    start_date: '2026-12-01',
    end_date: '2026-12-01',
    reason: 'Keluarga',
    status: 'pending',
    created_at: '2026-11-27T09:00:00+08:00',
    user: { id: 10, username: 'budi', full_name: 'Budi Santoso' },
    ...over,
  });

  function setup(opts: { clockIns?: Observable<any>; leaves?: Observable<any> } = {}) {
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'getPendingClockIns', 'getAllLeaveRequests', 'updateClockInStatus', 'updateLeaveStatus',
    ]);
    api.getPendingClockIns.and.returnValue(opts.clockIns ?? of({ data: [] }));
    api.getAllLeaveRequests.and.returnValue(opts.leaves ?? of({ data: [] }));
    TestBed.configureTestingModule({
      imports: [PersetujuanComponent],
      providers: [{ provide: AttendanceService, useValue: api }],
    });
    fixture = TestBed.createComponent(PersetujuanComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  }

  afterEach(() => fixture?.destroy());

  describe('loading', () => {
    it('opens on the leave tab with both queues loaded', () => {
      setup({
        clockIns: of({ data: [clockIn()] }),
        leaves: of({ data: [leave(), leave({ id: 2, status: 'approved' })] }),
      });
      expect(component.tab()).toBe('leave');
      expect(component.loadingClockIns()).toBeFalse();
      expect(component.loadingLeaves()).toBeFalse();
      expect(component.clockIns().length).toBe(1);
      expect(component.leaves().length).toBe(2);
      expect(component.pendingLeaveCount()).toBe(1);
      // The default filter is pending-only.
      expect(component.filteredLeaves().map(l => l.id)).toEqual([1]);

      const counts = qa('.segment .count').map(c => c.textContent!.trim());
      expect(counts).toEqual(['1', '1']);
      const rows = qa('tbody tr');
      expect(rows.length).toBe(1);
      expect(rows[0].textContent).toContain('Budi Santoso');
      expect(rows[0].textContent).toContain('budi');
      expect(rows[0].textContent).toContain('1 hari');
      expect(rows[0].textContent).toContain('Menunggu');
    });

    it('treats a missing body as empty queues', () => {
      setup({ clockIns: of(null), leaves: of({}) });
      expect(component.clockIns()).toEqual([]);
      expect(component.leaves()).toEqual([]);
      expect(el().textContent).toContain('Tidak ada pengajuan cuti di sini.');
    });

    it('shows the gateway error when the clock-in queue fails, or a default', () => {
      setup({ clockIns: httpError({ error: 'Akses ditolak' }) });
      expect(component.loadingClockIns()).toBeFalse();
      expect(component.error()).toBe('Akses ditolak');
      expect(el().querySelector('.form-error')!.textContent).toContain('Akses ditolak');

      api.getPendingClockIns.and.returnValue(throwError(() => null));
      component.loadClockIns();
      expect(component.error()).toBe('Absensi yang menunggu persetujuan tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('shows the gateway error when the leave queue fails, or a default', () => {
      setup({ leaves: httpError({ error: 'Server sibuk' }) });
      expect(component.loadingLeaves()).toBeFalse();
      expect(component.error()).toBe('Server sibuk');

      api.getAllLeaveRequests.and.returnValue(httpError());
      component.loadLeaves();
      expect(component.error()).toBe('Pengajuan cuti tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('marks each queue as loading while its read is in flight', () => {
      const clockIns$ = new Subject<any>();
      const leaves$ = new Subject<any>();
      setup({ clockIns: clockIns$, leaves: leaves$ });
      expect(component.loadingClockIns()).toBeTrue();
      expect(component.loadingLeaves()).toBeTrue();
      const reload = el().querySelector('.header-actions button') as HTMLButtonElement;
      expect(reload.disabled).toBeTrue();
      expect(reload.textContent).toContain('Memuat');
      expect(el().textContent).toContain('Memuat…');

      clockIns$.next({ data: [] });
      leaves$.next({ data: [] });
      fixture.detectChanges();
      expect(reload.disabled).toBeFalse();
      expect(reload.textContent).toContain('Muat ulang');
    });

    it('reload clears the error and re-reads both queues', () => {
      setup();
      component.error.set('lama');
      api.getPendingClockIns.calls.reset();
      api.getAllLeaveRequests.calls.reset();
      (el().querySelector('.header-actions button') as HTMLButtonElement).click();
      expect(component.error()).toBe('');
      expect(api.getPendingClockIns).toHaveBeenCalledTimes(1);
      expect(api.getAllLeaveRequests).toHaveBeenCalledTimes(1);
    });
  });

  describe('leave filter', () => {
    beforeEach(() => setup({ leaves: of({ data: [
      leave({ id: 1, status: 'pending' }),
      leave({ id: 2, status: 'approved' }),
      leave({ id: 3, status: 'rejected' }),
    ] }) }));

    it('filters by status and shows everything under "Semua"', () => {
      const chips = qa('.filter-chip');
      expect(chips.map(c => c.textContent!.trim())).toEqual(['Menunggu', 'Disetujui', 'Ditolak', 'Semua']);

      chips[1].click();
      fixture.detectChanges();
      expect(component.leaveFilter()).toBe('approved');
      expect(component.filteredLeaves().map(l => l.id)).toEqual([2]);
      // Decided rows have no action buttons.
      expect(qa('tbody .approve').length).toBe(0);

      chips[2].click();
      expect(component.filteredLeaves().map(l => l.id)).toEqual([3]);

      chips[3].click();
      fixture.detectChanges();
      expect(component.filteredLeaves().map(l => l.id)).toEqual([1, 2, 3]);
      expect(qa('tbody tr').length).toBe(3);
    });
  });

  describe('clock-in tab', () => {
    it('lists pending clock-ins with distance, map link and lateness', () => {
      setup({ clockIns: of({ data: [
        clockIn(),
        clockIn({ id: 2, distance: 2400, is_late: true, minutes_late: 12, user: { id: 11, username: 'ani' } }),
      ] }) });
      qa('.segment')[1].click();
      fixture.detectChanges();
      expect(component.tab()).toBe('clockin');
      const rows = qa('tbody tr');
      expect(rows.length).toBe(2);
      expect(rows[0].textContent).toContain('350 m');
      expect(rows[0].textContent).toContain('Tepat waktu');
      expect(rows[0].querySelector('a.map-link')!.getAttribute('href'))
        .toBe('https://www.google.com/maps?q=-8.65,115.21');
      expect(rows[1].textContent).toContain('2,4 km');
      expect(rows[1].textContent).toContain('Terlambat 12 menit');
      expect(rows[1].textContent).toContain('ani');
      expect(rows[1].querySelector('.sub-line')).toBeNull();
    });

    it('shows the empty state when nothing is pending', () => {
      setup();
      component.tab.set('clockin');
      fixture.detectChanges();
      expect(el().textContent).toContain('Tidak ada absensi yang menunggu persetujuan.');
    });
  });

  describe('deciding a clock-in', () => {
    beforeEach(() => setup({ clockIns: of({ data: [clockIn(), clockIn({ id: 2 })] }) }));

    it('approves without asking and drops the row from the queue', () => {
      const confirmSpy = spyOn(window, 'confirm');
      api.updateClockInStatus.and.returnValue(of({}));
      component.tab.set('clockin');
      fixture.detectChanges();
      (qa('tbody .approve')[0]).click();
      expect(confirmSpy).not.toHaveBeenCalled();
      expect(api.updateClockInStatus).toHaveBeenCalledWith(1, 'approved');
      expect(component.busyKey()).toBeNull();
      expect(component.clockIns().map(c => c.id)).toEqual([2]);
    });

    it('asks before rejecting, and does nothing when the manager backs out', () => {
      const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
      component.decideClockIn(component.clockIns()[0], 'rejected');
      expect(confirmSpy).toHaveBeenCalledWith('Tolak absensi Budi Santoso? Keputusan ini tidak bisa diubah.');
      expect(api.updateClockInStatus).not.toHaveBeenCalled();
      expect(component.busyKey()).toBeNull();
    });

    it('rejects after confirmation', () => {
      spyOn(window, 'confirm').and.returnValue(true);
      api.updateClockInStatus.and.returnValue(of({}));
      component.error.set('lama');
      component.decideClockIn(component.clockIns()[1], 'rejected');
      expect(api.updateClockInStatus).toHaveBeenCalledWith(2, 'rejected');
      expect(component.error()).toBe('');
      expect(component.clockIns().map(c => c.id)).toEqual([1]);
    });

    it('ignores a second decision while one is in flight', () => {
      const pending = new Subject<any>();
      api.updateClockInStatus.and.returnValue(pending.asObservable());
      component.decideClockIn(component.clockIns()[0], 'approved');
      expect(component.busyKey()).toBe('c1');
      component.decideClockIn(component.clockIns()[1], 'approved');
      expect(api.updateClockInStatus).toHaveBeenCalledTimes(1);

      component.tab.set('clockin');
      fixture.detectChanges();
      const buttons = qa('tbody tr')[0].querySelectorAll('button');
      expect((buttons[0] as HTMLButtonElement).disabled).toBeTrue();
      expect((buttons[1] as HTMLButtonElement).disabled).toBeTrue();
    });

    it('shows the error and re-reads the queue when the decision fails', () => {
      api.getPendingClockIns.calls.reset();
      api.updateClockInStatus.and.returnValue(httpError({ error: 'Sudah diputuskan' }));
      component.decideClockIn(component.clockIns()[0], 'approved');
      expect(component.busyKey()).toBeNull();
      expect(component.error()).toBe('Sudah diputuskan');
      expect(api.getPendingClockIns).toHaveBeenCalledTimes(1);

      api.updateClockInStatus.and.returnValue(httpError());
      component.decideClockIn(component.clockIns()[0], 'approved');
      expect(component.error()).toBe('Keputusan absensi belum tersimpan. Daftarnya sudah dimuat ulang. Periksa statusnya, lalu coba lagi.');
    });
  });

  describe('deciding a leave', () => {
    beforeEach(() => setup({ leaves: of({ data: [leave(), leave({ id: 2, user: { id: 11, username: 'ani' } })] }) }));

    it('approves and keeps the row with its new status', () => {
      api.updateLeaveStatus.and.returnValue(of({}));
      qa('tbody .approve')[0].click();
      expect(api.updateLeaveStatus).toHaveBeenCalledWith(1, 'approved');
      expect(component.busyKey()).toBeNull();
      expect(component.leaves().map(l => [l.id, l.status])).toEqual([[1, 'approved'], [2, 'pending']]);
      expect(component.pendingLeaveCount()).toBe(1);
    });

    it('asks before rejecting, naming the employee by username when there is no full name', () => {
      const confirmSpy = spyOn(window, 'confirm').and.returnValue(false);
      qa('tbody .danger')[1].click();
      expect(confirmSpy).toHaveBeenCalledWith('Tolak cuti ani? Keputusan ini tidak bisa diubah.');
      expect(api.updateLeaveStatus).not.toHaveBeenCalled();
    });

    it('rejects after confirmation', () => {
      spyOn(window, 'confirm').and.returnValue(true);
      api.updateLeaveStatus.and.returnValue(of({}));
      component.decideLeave(component.leaves()[1], 'rejected');
      expect(api.updateLeaveStatus).toHaveBeenCalledWith(2, 'rejected');
      expect(component.leaves()[1].status).toBe('rejected');
    });

    it('ignores a second decision while one is in flight', () => {
      api.updateLeaveStatus.and.returnValue(new Subject<any>().asObservable());
      component.decideLeave(component.leaves()[0], 'approved');
      expect(component.busyKey()).toBe('l1');
      component.decideLeave(component.leaves()[1], 'approved');
      expect(api.updateLeaveStatus).toHaveBeenCalledTimes(1);
    });

    it('shows the error and re-reads the list when the decision fails', () => {
      api.getAllLeaveRequests.calls.reset();
      api.updateLeaveStatus.and.returnValue(httpError({ error: 'Sudah diputuskan' }));
      component.decideLeave(component.leaves()[0], 'approved');
      expect(component.busyKey()).toBeNull();
      expect(component.error()).toBe('Sudah diputuskan');
      expect(api.getAllLeaveRequests).toHaveBeenCalledTimes(1);

      api.updateLeaveStatus.and.returnValue(httpError());
      component.decideLeave(component.leaves()[0], 'approved');
      expect(component.error()).toBe('Keputusan cuti belum tersimpan. Daftarnya sudah dimuat ulang. Periksa statusnya, lalu coba lagi.');
    });
  });

  describe('display helpers', () => {
    beforeEach(() => setup());

    it('personName prefers the full name, then the username, then a dash', () => {
      expect(component.personName({ id: 1, username: 'budi', full_name: 'Budi S' })).toBe('Budi S');
      expect(component.personName({ id: 1, username: 'budi', full_name: '' })).toBe('budi');
      expect(component.personName({ id: 1, username: '' })).toBe('—');
      expect(component.personName(undefined)).toBe('—');
    });

    it('distanceText uses metres below a kilometre and kilometres above', () => {
      expect(component.distanceText(0)).toBe('0 m');
      expect(component.distanceText(350.6)).toBe('351 m');
      expect(component.distanceText(999)).toBe('999 m');
      expect(component.distanceText(2400)).toBe('2,4 km');
      expect(component.distanceText(1000)).toBe('1 km');
      expect(component.distanceText(null as any)).toBe('—');
      expect(component.distanceText(undefined as any)).toBe('—');
    });

    it('mapsUrl points at the recorded coordinates', () => {
      expect(component.mapsUrl(clockIn({ latitude: 1.5, longitude: -2.25 }) as any))
        .toBe('https://www.google.com/maps?q=1.5,-2.25');
    });

    it('dateText reads the calendar date, so a zone offset cannot shift the day', () => {
      const plain = component.dateText('2026-12-01');
      expect(plain).toContain('1');
      expect(plain).toContain('Des');
      expect(plain).toContain('2026');
      // Midnight in the server zone, east of UTC: still 1 December.
      expect(component.dateText('2026-12-01T00:00:00+08:00')).toBe(plain);
      expect(component.dateText('2026-12-01T00:00:00Z')).toBe(plain);
    });

    it('dateText passes through what is not a date and dashes what is missing', () => {
      expect(component.dateText(undefined)).toBe('—');
      expect(component.dateText('')).toBe('—');
      expect(component.dateText('besok')).toBe('besok');
    });

    it('dateTimeText formats a timestamp, passes through junk and dashes a gap', () => {
      const out = component.dateTimeText('2026-11-27T09:05:00+08:00');
      expect(out).toContain('27');
      expect(out).toContain('Nov');
      expect(out).toContain('2026');
      expect(out).toMatch(/09.05/);
      expect(component.dateTimeText('bukan tanggal')).toBe('bukan tanggal');
      expect(component.dateTimeText(undefined)).toBe('—');
      expect(component.dateTimeText('')).toBe('—');
    });

    it('leaveDays counts inclusively and never below one', () => {
      expect(component.leaveDays(leave() as any)).toBe(1);
      expect(component.leaveDays(leave({ start_date: '2026-12-01', end_date: '2026-12-03' }) as any)).toBe(3);
      expect(component.leaveDays(leave({ start_date: '2026-12-31T00:00:00+08:00', end_date: '2027-01-02T00:00:00+08:00' }) as any)).toBe(3);
      expect(component.leaveDays(leave({ start_date: '2026-12-05', end_date: '2026-12-01' }) as any)).toBe(1);
    });

    it('a multi-day leave shows its end date under the start', () => {
      fixture.destroy();
      TestBed.resetTestingModule();
      setup({ leaves: of({ data: [leave({ end_date: '2026-12-03', reason: '' })] }) });
      const row = qa('tbody tr')[0];
      expect(row.textContent).toContain('3 hari');
      expect(row.textContent).toContain('sampai');
      expect(row.querySelector('.reason-cell')!.textContent!.trim()).toBe('—');
    });

    it('leaveStatusLabel names each status', () => {
      expect(component.leaveStatusLabel('approved')).toBe('Disetujui');
      expect(component.leaveStatusLabel('rejected')).toBe('Ditolak');
      expect(component.leaveStatusLabel('pending')).toBe('Menunggu');
    });
  });
});
