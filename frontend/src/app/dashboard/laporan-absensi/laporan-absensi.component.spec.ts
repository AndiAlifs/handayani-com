import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { LaporanAbsensiComponent } from './laporan-absensi.component';
import { AttendanceService } from '../../core/services/attendance.service';

/** A row of /api/admin/records. Times carry no offset, so they parse as the
 *  browser's local time and every day key below is timezone-independent. */
function rec(over: Record<string, unknown> = {}): any {
  return {
    id: 1,
    user_id: 10,
    clock_in_time: '2026-10-01T07:05:00+08:00',
    clock_out_time: '2026-10-01T15:35:00+08:00',
    status: 'approved',
    distance: 50,
    work_hours: 8.5,
    is_late: false,
    minutes_late: 0,
    approved_office_id: 1,
    user: { id: 10, username: 'budi', full_name: 'Budi Santoso', role: 'employee', office_id: 1 },
    ...over,
  };
}

// A: in radius, on time, enough hours. First of the month at 07:05 — the row
// a `new Date('YYYY-MM-DD')` (UTC) range check would drop in WITA.
const A = rec();
// B: in radius, late, short of the minimum.
const B = rec({
  id: 2, user_id: 11, clock_in_time: '2026-10-06T08:15:00+08:00', clock_out_time: '2026-10-06T15:30:00+08:00',
  distance: 30, work_hours: 7.25, is_late: true, minutes_late: 15, approved_office_id: 2,
  user: { id: 11, username: 'ani', full_name: 'Ani Wijaya', role: 'employee', office_id: 2 },
});
// C: same employee as A, out of radius, still clocked in, pending. Belongs to
// office 1 only through the employee's home office.
const C = rec({
  id: 3, clock_in_time: '2026-10-07T09:00:00+08:00', clock_out_time: null, distance: 2400,
  work_hours: null, status: 'pending', approved_office_id: null,
});
// D: an instructor (no radius check) with no GPS, home office 3 that the
// manager's office list does not carry, rejected.
const D = rec({
  id: 4, user_id: 12, clock_in_time: '2026-10-08T10:00:00+08:00', clock_out_time: '2026-10-08T16:00:00+08:00',
  distance: -1, work_hours: 6, status: 'rejected', approved_office_id: null,
  user: { id: 12, username: 'rudi', role: 'instructor', office_id: 3 },
});
// E: the day before the range, no user preloaded, no office at all.
const E = rec({
  id: 5, user_id: 11, clock_in_time: '2026-09-30T23:00:00+08:00', approved_office_id: null, user: undefined,
});
// F: the day after "today".
const F = rec({ id: 6, clock_in_time: '2026-10-29T08:00:00+08:00', clock_out_time: '2026-10-29T16:00:00+08:00' });

const ALL = [A, B, C, D, E, F];

const OFFICES = [{ id: 1, name: 'Kantor Pusat' }, { id: 2, name: 'Cabang Gowa' }];

/** Splits one CSV line of fully quoted cells back into values. */
function cells(line: string): string[] {
  return (line.match(/"(?:[^"]|"")*"/g) ?? []).map(c => c.slice(1, -1).replace(/""/g, '"'));
}

/** The expected clock time: WITA, as the screen shows it, whatever the zone
 *  of the machine running the tests. */
function time(value: string): string {
  return new Date(value).toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Makassar' });
}

describe('LaporanAbsensiComponent', () => {
  let api: jasmine.SpyObj<AttendanceService>;
  let fixture: ComponentFixture<LaporanAbsensiComponent>;
  let c: LaporanAbsensiComponent;

  beforeEach(() => {
    jasmine.clock().install();
    jasmine.clock().mockDate(new Date(2026, 9, 28, 10, 0, 0)); // 28 Oct 2026, local
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'getAllRecords', 'getAllOffices', 'getMinimumWorkHours', 'updateMinimumWorkHours',
    ]);
    api.getAllRecords.and.returnValue(of({ data: ALL }));
    api.getAllOffices.and.returnValue(of({ data: OFFICES }));
    api.getMinimumWorkHours.and.returnValue(of({ minimum_work_hours: 8 }));
    TestBed.configureTestingModule({
      imports: [LaporanAbsensiComponent],
      providers: [{ provide: AttendanceService, useValue: api }],
    });
  });

  afterEach(() => jasmine.clock().uninstall());

  function create(): void {
    fixture = TestBed.createComponent(LaporanAbsensiComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  function text(): string {
    return (fixture.nativeElement as HTMLElement).textContent ?? '';
  }

  describe('loading', () => {
    it('defaults the range to the current month up to today and loads every source once', () => {
      create();
      expect(c.fromDate()).toBe('2026-10-01');
      expect(c.toDate()).toBe('2026-10-28');
      expect(api.getAllRecords).toHaveBeenCalledTimes(1);
      expect(api.getAllOffices).toHaveBeenCalledTimes(1);
      expect(api.getMinimumWorkHours).toHaveBeenCalledTimes(1);
      expect(c.records().length).toBe(6);
      expect(c.offices()).toEqual(OFFICES);
      expect(c.loading()).toBeFalse();
      expect(c.error()).toBe('');
    });

    it('renders the rows in range with their verdicts and the summary tiles', () => {
      create();
      const rows = (fixture.nativeElement as HTMLElement).querySelectorAll('tbody tr');
      expect(rows.length).toBe(4);
      expect(rows[0].textContent).toContain('Budi Santoso');
      expect(rows[0].textContent).toContain('Cukup');
      expect(rows[1].textContent).toContain('Kurang 0,75 jam');
      expect(rows[1].textContent).toContain('Terlambat 15 menit');
      expect(rows[2].textContent).toContain('Di luar radius');
      expect(rows[2].textContent).toContain('Menunggu');
      expect(rows[3].textContent).toContain('Instruktur, tanpa cek radius');
      expect(rows[3].textContent).toContain('Ditolak');
      expect(text()).toContain('Menampilkan 4 dari 6 catatan absensi.');
      expect(text()).toContain('2 absensi tidak dinilai ketepatan waktunya');
    });

    it('keeps the table on "Memuat…" until both records and the minimum have arrived', () => {
      const records$ = new Subject<any>();
      const minimum$ = new Subject<any>();
      api.getAllRecords.and.returnValue(records$);
      api.getMinimumWorkHours.and.returnValue(minimum$);
      create();
      expect(c.loading()).toBeTrue();
      expect(text()).toContain('Memuat…');

      records$.next({ data: [A] });
      expect(c.loadingRecords()).toBeFalse();
      expect(c.loading()).toBeTrue();

      minimum$.next({ minimum_work_hours: 7 });
      fixture.detectChanges();
      expect(c.loading()).toBeFalse();
      expect(c.minimumWorkHours()).toBe(7);
      expect(text()).not.toContain('Memuat…');
    });

    it('treats a records response without a data array as no records', () => {
      api.getAllRecords.and.returnValue(of({ data: 'nope' }));
      create();
      expect(c.records()).toEqual([]);
      expect(text()).toContain('Belum ada data absensi untuk kantor Anda.');
    });

    it('treats a null records response as no records', () => {
      api.getAllRecords.and.returnValue(of(null));
      create();
      expect(c.records()).toEqual([]);
    });

    it('shows the gateway message when records fail to load', () => {
      api.getAllRecords.and.returnValue(throwError(() => ({ status: 500, error: { error: 'DB down' } })));
      create();
      expect(c.loadingRecords()).toBeFalse();
      expect(c.error()).toBe('DB down');
      expect(text()).toContain('DB down');
    });

    it('falls back to a generic message when a records failure carries none', () => {
      api.getAllRecords.and.returnValue(throwError(() => ({ status: 0 })));
      create();
      expect(c.error()).toBe('Data absensi tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('treats an office response without a data array as no offices', () => {
      api.getAllOffices.and.returnValue(of(null));
      create();
      expect(c.offices()).toEqual([]);
      expect(c.officeName(1)).toBe('Kantor #1');
    });

    it('reports an office failure without blocking the report', () => {
      api.getAllOffices.and.returnValue(throwError(() => ({ error: { error: 'no offices' } })));
      create();
      expect(c.error()).toBe('no offices');
      expect(c.filtered().length).toBe(4);
    });

    it('falls back to a generic message when an office failure carries none', () => {
      api.getAllOffices.and.returnValue(throwError(() => undefined));
      create();
      expect(c.error()).toBe('Daftar kantor tidak bisa dimuat, jadi sebagian kantor tampil sebagai nomor. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('uses the default 8 hours when the stored minimum is missing or not positive', () => {
      api.getMinimumWorkHours.and.returnValue(of({ minimum_work_hours: 0 }));
      create();
      expect(c.minimumWorkHours()).toBe(8);
      expect(c.minimumDraft()).toBe(8);
      expect(c.loadingMinimum()).toBeFalse();
    });

    it('uses the default 8 hours when the minimum response is null', () => {
      api.getMinimumWorkHours.and.returnValue(of(null));
      create();
      expect(c.minimumWorkHours()).toBe(8);
    });

    it('reports a minimum failure and judges against the default meanwhile', () => {
      api.getMinimumWorkHours.and.returnValue(throwError(() => ({ error: { error: 'forbidden' } })));
      create();
      expect(c.loadingMinimum()).toBeFalse();
      expect(c.error()).toBe('forbidden');
      expect(c.minimumWorkHours()).toBe(8);
    });

    it('explains the default when a minimum failure carries no message', () => {
      api.getMinimumWorkHours.and.returnValue(throwError(() => ({})));
      create();
      expect(c.error()).toBe('Minimum jam kerja tidak bisa dimuat. Untuk sementara, penilaian memakai 8 jam.');
    });

    it('reload clears the error and requests everything again', () => {
      api.getAllRecords.and.returnValue(throwError(() => ({ error: { error: 'boom' } })));
      create();
      expect(c.error()).toBe('boom');

      api.getAllRecords.and.returnValue(of({ data: [A] }));
      c.reload();
      expect(c.error()).toBe('');
      expect(api.getAllRecords).toHaveBeenCalledTimes(2);
      expect(api.getAllOffices).toHaveBeenCalledTimes(2);
      expect(api.getMinimumWorkHours).toHaveBeenCalledTimes(2);
      expect(c.records()).toEqual([A]);
    });
  });

  describe('filters', () => {
    beforeEach(() => create());

    it('keeps a first-of-month clock-in before 08:00 and drops days outside the range', () => {
      expect(c.filtered().map(r => r.id)).toEqual([1, 2, 3, 4]);
    });

    it('shows every row, unparsable dates included, when both dates are cleared', () => {
      c.records.set([...ALL, rec({ id: 7, clock_in_time: 'not-a-date' }), rec({ id: 8, clock_in_time: '' })]);
      c.fromDate.set('');
      c.toDate.set('');
      expect(c.rangeInvalid()).toBeFalse();
      expect(c.filtered().map(r => r.id)).toEqual([1, 2, 3, 4, 5, 6, 7, 8]);
    });

    it('drops an unparsable date while a start date is set', () => {
      c.records.set([rec({ id: 7, clock_in_time: 'not-a-date' })]);
      expect(c.filtered()).toEqual([]);
    });

    it('applies only the end date when the start is blank', () => {
      c.fromDate.set('');
      expect(c.filtered().map(r => r.id)).toEqual([1, 2, 3, 4, 5]);
    });

    it('applies only the start date when the end is blank', () => {
      c.toDate.set('');
      expect(c.filtered().map(r => r.id)).toEqual([1, 2, 3, 4, 6]);
    });

    it('shows nothing and flags the range when the start falls after the end', () => {
      c.fromDate.set('2026-10-20');
      c.toDate.set('2026-10-10');
      fixture.detectChanges();
      expect(c.rangeInvalid()).toBeTrue();
      expect(c.filtered()).toEqual([]);
      expect(text()).toContain('"Dari tanggal" lebih lambat dari "Sampai tanggal". Ubah salah satunya.');
      expect(text()).toContain('Tidak ada absensi yang cocok dengan filter ini.');
    });

    it('filters by employee', () => {
      c.employeeId.set(10);
      expect(c.filtered().map(r => r.id)).toEqual([1, 3]);
    });

    it('files an out-of-radius row under the employee home office', () => {
      c.officeId.set(1);
      expect(c.filtered().map(r => r.id)).toEqual([1, 3]);
      c.officeId.set(3);
      expect(c.filtered().map(r => r.id)).toEqual([4]);
    });

    it('filters by status', () => {
      c.statusFilter.set('pending');
      expect(c.filtered().map(r => r.id)).toEqual([3]);
      c.statusFilter.set('rejected');
      expect(c.filtered().map(r => r.id)).toEqual([4]);
    });

    it('resetFilters restores this month and clears the pickers', () => {
      c.fromDate.set('2025-01-01');
      c.toDate.set('2025-01-31');
      c.employeeId.set(10);
      c.officeId.set(2);
      c.statusFilter.set('approved');
      c.resetFilters();
      expect(c.fromDate()).toBe('2026-10-01');
      expect(c.toDate()).toBe('2026-10-28');
      expect(c.employeeId()).toBeNull();
      expect(c.officeId()).toBeNull();
      expect(c.statusFilter()).toBe('all');
    });

    it('lists each employee once, by name', () => {
      expect(c.employeeOptions()).toEqual([
        { id: 11, name: 'Ani Wijaya' },
        { id: 10, name: 'Budi Santoso' },
        { id: 12, name: 'rudi' },
      ]);
    });

    it('adds offices that only records point at, so every row stays reachable', () => {
      expect(c.officeOptions()).toEqual([
        { id: 2, name: 'Cabang Gowa' },
        { id: 3, name: 'Kantor #3' },
        { id: 1, name: 'Kantor Pusat' },
      ]);
    });
  });

  describe('summary', () => {
    beforeEach(() => create());

    it('summarises exactly the filtered rows', () => {
      expect(c.summary()).toEqual({
        total: 4,
        employees: 3,
        onTime: 1,
        late: 1,
        unrated: 2,
        onTimePct: 50,
        avgLateMinutes: 15,
        worked: 3,
        totalHours: 21.75,
        avgHours: 7.25,
        belowMinimum: 2,
      });
    });

    it('re-judges against a new minimum', () => {
      c.minimumWorkHours.set(6);
      expect(c.summary().belowMinimum).toBe(0);
    });

    it('is all zeros when nothing matches', () => {
      c.statusFilter.set('pending');
      c.officeId.set(2);
      expect(c.summary()).toEqual({
        total: 0, employees: 0, onTime: 0, late: 0, unrated: 0, onTimePct: 0,
        avgLateMinutes: 0, worked: 0, totalHours: 0, avgHours: 0, belowMinimum: 0,
      });
    });

    it('counts a late row with no minutes as zero minutes late', () => {
      c.records.set([rec({ is_late: true, minutes_late: 0 }), rec({ id: 2, is_late: true, minutes_late: 10 })]);
      expect(c.summary().late).toBe(2);
      expect(c.summary().avgLateMinutes).toBe(5);
    });
  });

  describe('minimum work hours', () => {
    beforeEach(() => create());

    it('refuses an empty value before the round trip', () => {
      c.minimumDraft.set(null);
      c.saveMinimum();
      expect(c.minimumError()).toBe('Isi angka antara 1 dan 24 jam.');
      expect(api.updateMinimumWorkHours).not.toHaveBeenCalled();
    });

    it('refuses a value that is not a number', () => {
      c.minimumDraft.set('abc' as unknown as number);
      c.saveMinimum();
      expect(c.minimumError()).toBe('Isi angka antara 1 dan 24 jam.');
      expect(api.updateMinimumWorkHours).not.toHaveBeenCalled();
    });

    it('refuses values below 1 and above 24', () => {
      c.minimumDraft.set(0.5);
      c.saveMinimum();
      expect(c.minimumError()).toBe('Isi angka antara 1 dan 24 jam.');
      c.minimumDraft.set(25);
      c.saveMinimum();
      expect(c.minimumError()).toBe('Isi angka antara 1 dan 24 jam.');
      expect(api.updateMinimumWorkHours).not.toHaveBeenCalled();
    });

    it('saves, then judges by the value the gateway stored', () => {
      api.updateMinimumWorkHours.and.returnValue(of({ minimum_work_hours: 7.5 }));
      c.minimumError.set('old');
      c.minimumDraft.set(7);
      c.saveMinimum();
      fixture.detectChanges();
      expect(api.updateMinimumWorkHours).toHaveBeenCalledOnceWith({ minimum_work_hours: 7 });
      expect(c.minimumWorkHours()).toBe(7.5);
      expect(c.minimumDraft()).toBe(7.5);
      expect(c.savingMinimum()).toBeFalse();
      expect(c.minimumError()).toBe('');
      expect(c.minimumSaved()).toBe('Tersimpan. Penilaian kini memakai minimum 7,5 jam.');
      expect(text()).toContain('Tersimpan. Penilaian kini memakai minimum 7,5 jam.');
    });

    it('falls back to the typed value when the gateway echoes nothing usable', () => {
      api.updateMinimumWorkHours.and.returnValue(of(null));
      c.minimumDraft.set(6);
      c.saveMinimum();
      expect(c.minimumWorkHours()).toBe(6);
      expect(c.summary().belowMinimum).toBe(0);
    });

    it('shows the gateway error and keeps the old minimum', () => {
      api.updateMinimumWorkHours.and.returnValue(throwError(() => ({ error: { error: 'max=24' } })));
      c.minimumDraft.set(9);
      c.saveMinimum();
      expect(c.savingMinimum()).toBeFalse();
      expect(c.minimumError()).toBe('max=24');
      expect(c.minimumWorkHours()).toBe(8);
    });

    it('falls back to a generic error message', () => {
      api.updateMinimumWorkHours.and.returnValue(throwError(() => null));
      c.minimumDraft.set(9);
      c.saveMinimum();
      expect(c.minimumError()).toBe('Minimum jam kerja belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    });

    it('ignores a second save while one is in flight', () => {
      const pending$ = new Subject<any>();
      api.updateMinimumWorkHours.and.returnValue(pending$);
      c.minimumDraft.set(9);
      c.saveMinimum();
      c.saveMinimum();
      expect(api.updateMinimumWorkHours).toHaveBeenCalledTimes(1);
      expect(c.savingMinimum()).toBeTrue();
    });
  });

  describe('row helpers', () => {
    beforeEach(() => create());

    it('officeIdOf prefers the validating office, then the home office', () => {
      expect(c.officeIdOf(A)).toBe(1);
      expect(c.officeIdOf(C)).toBe(1);
      expect(c.officeIdOf(E)).toBeNull();
      expect(c.officeIdOf(rec({ approved_office_id: null, user: { id: 1, username: 'x' } }))).toBeNull();
    });

    it('officeName names known offices and labels unknown ones', () => {
      expect(c.officeName(null)).toBe('—');
      expect(c.officeName(2)).toBe('Cabang Gowa');
      expect(c.officeName(9)).toBe('Kantor #9');
    });

    it('lateRated is true only inside a radius', () => {
      expect(c.lateRated(A)).toBeTrue();
      expect(c.lateRated(C)).toBeFalse();
    });

    it('locationNote explains why a row has no office', () => {
      expect(c.locationNote(A)).toBe('');
      expect(c.locationNote(D)).toBe('Instruktur, tanpa cek radius');
      expect(c.locationNote(rec({ approved_office_id: null, distance: -1 }))).toBe('Tanpa GPS');
      expect(c.locationNote(C)).toBe('Di luar radius');
    });

    it('verdict and verdictLabel judge work hours against the minimum', () => {
      expect(c.verdict(A)).toBe('ok');
      expect(c.verdictLabel(A)).toBe('Cukup');
      expect(c.verdict(B)).toBe('short');
      expect(c.verdictLabel(B)).toBe('Kurang 0,75 jam');
      expect(c.verdict(C)).toBe('none');
      expect(c.verdictLabel(C)).toBe('—');
      expect(c.verdict(rec({ work_hours: 8 }))).toBe('ok');
    });

    it('personName prefers the full name, then the username', () => {
      expect(c.personName(A.user)).toBe('Budi Santoso');
      expect(c.personName(D.user)).toBe('rudi');
      expect(c.personName(undefined)).toBe('—');
    });

    it('statusLabel translates every status', () => {
      expect(c.statusLabel('approved')).toBe('Disetujui');
      expect(c.statusLabel('rejected')).toBe('Ditolak');
      expect(c.statusLabel('pending')).toBe('Menunggu');
    });

    it('dateText formats a valid date and dashes a missing one', () => {
      const expected = new Date(A.clock_in_time).toLocaleDateString('id-ID', {
        weekday: 'short', day: 'numeric', month: 'short', year: 'numeric',
      });
      expect(c.dateText(A.clock_in_time)).toBe(expected);
      expect(c.dateText(null)).toBe('—');
      expect(c.dateText('garbage')).toBe('—');
    });

    // The CSV's date column follows the table and the filter (WITA), not the
    // machine's zone: 00:30 WITA on 1 Oct is still 30 Sep in WIB and UTC.
    it('csvDate names the WITA day and its weekday', () => {
      expect((c as any).csvDate('2026-10-01T00:30:00+08:00')).toBe('Kamis, 01/10/2026');
      expect((c as any).csvDate('2026-09-30T23:59:00+08:00')).toBe('Rabu, 30/09/2026');
      expect((c as any).csvDate('')).toBe('');
    });

    it('timeText formats a time and uses the given placeholder otherwise', () => {
      expect(c.timeText(A.clock_in_time)).toBe(time(A.clock_in_time));
      expect(c.timeText(undefined)).toBe('—');
      expect(c.timeText(null, '')).toBe('');
    });

    it('hoursText keeps up to two decimals', () => {
      expect(c.hoursText(8)).toBe('8');
      expect(c.hoursText(7.5)).toBe('7,5');
      expect(c.hoursText(7.999)).toBe('8');
      expect(c.hoursText(7.99)).toBe('7,99');
    });

    it('workHoursText dashes a row without a clock-out', () => {
      expect(c.workHoursText(A)).toBe('8,5 jam');
      expect(c.workHoursText(C)).toBe('—');
    });

    it('distanceText uses metres below a kilometre and dashes instructors and no-GPS rows', () => {
      expect(c.distanceText(A)).toBe('50 m');
      expect(c.distanceText(rec({ distance: 349.6 }))).toBe('350 m');
      expect(c.distanceText(C)).toBe('2,4 km');
      expect(c.distanceText(D)).toBe('—');
      expect(c.distanceText(rec({ distance: -1 }))).toBe('—');
      expect(c.distanceText(rec({ distance: 30, user: { id: 1, username: 'i', role: 'instructor' } }))).toBe('—');
    });

    it('numberText defaults to one decimal', () => {
      expect(c.numberText(33.333)).toBe('33,3');
      expect(c.numberText(7.256, 2)).toBe('7,26');
    });
  });

  describe('CSV export', () => {
    let createUrl: jasmine.Spy;
    let revokeUrl: jasmine.Spy;
    let clicked: HTMLAnchorElement[];

    beforeEach(() => {
      createUrl = spyOn(URL, 'createObjectURL').and.returnValue('blob:report');
      revokeUrl = spyOn(URL, 'revokeObjectURL');
      clicked = [];
      spyOn(HTMLAnchorElement.prototype, 'click').and.callFake(function (this: HTMLAnchorElement) {
        clicked.push(this);
      });
    });

    async function exported(): Promise<{ bytes: Uint8Array; lines: string[]; blob: Blob }> {
      const blob = createUrl.calls.mostRecent().args[0] as Blob;
      const bytes = new Uint8Array(await blob.arrayBuffer());
      const body = new TextDecoder('utf-8', { ignoreBOM: true }).decode(bytes);
      return { bytes, blob, lines: body.slice(1).split('\r\n') };
    }

    it('does nothing when no row matches', () => {
      create();
      c.statusFilter.set('pending');
      c.officeId.set(2);
      c.exportCsv();
      expect(createUrl).not.toHaveBeenCalled();
      expect(clicked.length).toBe(0);
    });

    it('downloads the filtered rows in the payroll column order', async () => {
      create();
      c.exportCsv();

      expect(clicked.length).toBe(1);
      expect(clicked[0].href).toBe('blob:report');
      expect(clicked[0].download).toBe('Laporan_Absensi_2026-10-01_sd_2026-10-28.csv');
      expect(document.body.contains(clicked[0])).toBeFalse();

      expect(revokeUrl).not.toHaveBeenCalled();
      jasmine.clock().tick(1);
      expect(revokeUrl).toHaveBeenCalledOnceWith('blob:report');

      const { bytes, blob, lines } = await exported();
      expect(blob.type).toBe('text/csv;charset=utf-8');
      expect(Array.from(bytes.slice(0, 3))).toEqual([0xef, 0xbb, 0xbf]);
      expect(lines.length).toBe(6); // header + 4 rows + trailing CRLF
      expect(lines[5]).toBe('');
      expect(cells(lines[0])).toEqual([
        'Nama', 'Tanggal', 'Jam Masuk', 'Jam Keluar', 'Total Jam Kerja',
        'Jam Kerja', 'Kantor', 'Ketepatan', 'Jarak (m)', 'Status',
      ]);
      expect(cells(lines[1])).toEqual([
        'Budi Santoso', 'Kamis, 01/10/2026', time(A.clock_in_time), time(A.clock_out_time), '8.50',
        'Terpenuhi', 'Kantor Pusat', 'Tepat Waktu', '50', 'Disetujui',
      ]);
      expect(cells(lines[2])).toEqual([
        'Ani Wijaya', 'Selasa, 06/10/2026', time(B.clock_in_time), time(B.clock_out_time), '7.25',
        'Tidak Terpenuhi (Kurang 0.75 jam)', 'Cabang Gowa', 'Terlambat 15 menit', '30', 'Disetujui',
      ]);
      expect(cells(lines[3])).toEqual([
        'Budi Santoso', 'Rabu, 07/10/2026', time(C.clock_in_time), '', '',
        '-', 'Kantor Pusat (di luar radius)', '-', '2400', 'Menunggu',
      ]);
      expect(cells(lines[4])).toEqual([
        'rudi', 'Kamis, 08/10/2026', time(D.clock_in_time), time(D.clock_out_time), '6.00',
        'Tidak Terpenuhi (Kurang 2 jam)', 'Kantor #3 (instruktur, tanpa cek radius)', '-', '', 'Ditolak',
      ]);
    });

    it('defuses formulas, escapes quotes and names an open-ended range', async () => {
      create();
      c.records.set([
        rec({
          id: 1, clock_in_time: 'not-a-date', clock_out_time: null, work_hours: null,
          approved_office_id: null, distance: -1,
          user: { id: 13, username: 'x', full_name: '=SUM(A1)', role: 'employee' },
        }),
        rec({ id: 2, user: { id: 14, username: 'b', full_name: 'Budi "Bud" S', office_id: 1 } }),
      ]);
      c.fromDate.set('');
      c.toDate.set('');
      c.exportCsv();

      expect(clicked[0].download).toBe('Laporan_Absensi_awal_sd_sekarang.csv');
      const { lines } = await exported();
      expect(cells(lines[1])).toEqual([
        "'=SUM(A1)", '', '', '', '', '-', 'Tanpa kantor (tanpa gps)', '-', '', 'Disetujui',
      ]);
      expect(lines[2]).toContain('"Budi ""Bud"" S"');
      expect(cells(lines[2])[0]).toBe('Budi "Bud" S');
    });
  });
});
