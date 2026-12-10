import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { BUSINESS_TIME_ZONE, businessDayKey } from '../../core/utils/business-time';
import { FormsModule } from '@angular/forms';
import { AttendanceService } from '../../core/services/attendance.service';

type AttendanceStatus = 'approved' | 'pending' | 'rejected';
type StatusFilter = AttendanceStatus | 'all';
type Verdict = 'ok' | 'short' | 'none';

interface RecordUser {
  id: number;
  username: string;
  full_name?: string;
  role?: string;
  /** The employee's home office. Omitted by the gateway when unset. */
  office_id?: number | null;
}

/** One row of /api/admin/records — models.Attendance with `user` preloaded. */
interface AttendanceRecord {
  id: number;
  user_id: number;
  clock_in_time: string;
  clock_out_time?: string | null;
  status: AttendanceStatus;
  /** Meters to the nearest office. -1 when the clock-in carried no GPS. */
  distance: number;
  /** Null until the employee clocks out. */
  work_hours?: number | null;
  is_late: boolean;
  minutes_late: number;
  /** The office whose radius validated the clock-in; null when none did. */
  approved_office_id?: number | null;
  user?: RecordUser;
}

interface OfficeOption {
  id: number;
  name: string;
}

interface EmployeeOption {
  id: number;
  name: string;
}

interface ReportSummary {
  total: number;
  employees: number;
  onTime: number;
  late: number;
  /** Rows whose lateness the gateway never evaluated (see lateRated). */
  unrated: number;
  onTimePct: number;
  avgLateMinutes: number;
  /** Rows with a clock-out, i.e. with work hours to judge. */
  worked: number;
  totalHours: number;
  avgHours: number;
  belowMinimum: number;
}

/** Day names for the CSV date column, indexed by Date.getDay(). */
const DAY_NAMES = ['Minggu', 'Senin', 'Selasa', 'Rabu', 'Kamis', 'Jumat', 'Sabtu'];

/** The gateway's own fallback when a manager has never set a minimum. */
const DEFAULT_MINIMUM_HOURS = 8;

/**
 * Manager attendance report: every clock-in across a date range, judged
 * against the manager's minimum work hours, exportable to CSV.
 *
 * Kehadiran Tim answers "who is in today"; this answers "how did the month
 * go". The gateway has served /api/admin/records and the minimum-work-hours
 * setting since NYAMPE, but no screen read them, so the only way to get a
 * monthly report out was the old absence_alip app.
 *
 * Filtering is client-side. /admin/records takes no parameters and returns
 * the manager's whole history in one response, already scoped to their
 * offices, so a date change costs no request.
 */
@Component({
  selector: 'app-laporan-absensi',
  standalone: true,
  imports: [FormsModule],
  templateUrl: './laporan-absensi.component.html',
  styleUrl: './laporan-absensi.component.css',
})
export class LaporanAbsensiComponent implements OnInit {
  private api = inject(AttendanceService);

  records = signal<AttendanceRecord[]>([]);
  offices = signal<OfficeOption[]>([]);
  loadingRecords = signal(true);
  loadingMinimum = signal(true);
  error = signal('');

  // ── Filters ──────────────────────────────────
  // Day keys are 'YYYY-MM-DD' in the browser's local date, the same shape a
  // date input produces, so the range check is a plain string comparison.
  // Default range: the current month up to today.
  fromDate = signal(this.monthStartKey());
  toDate = signal(this.dayKeyOf(new Date()));
  employeeId = signal<number | null>(null);
  officeId = signal<number | null>(null);
  statusFilter = signal<StatusFilter>('all');

  // ── Minimum work hours ───────────────────────
  /** The value in effect: what every verdict on this screen is judged by. */
  minimumWorkHours = signal(DEFAULT_MINIMUM_HOURS);
  /** The input's value, kept apart so typing does not re-judge the table. */
  minimumDraft = signal<number | null>(DEFAULT_MINIMUM_HOURS);
  savingMinimum = signal(false);
  minimumError = signal('');
  minimumSaved = signal('');

  /** Verdicts depend on the minimum, so the table waits for both rather than
   *  flashing judgements against the default 8 and then changing them. */
  loading = computed(() => this.loadingRecords() || this.loadingMinimum());

  rangeInvalid = computed(() => {
    const from = this.fromDate();
    const to = this.toDate();
    return !!from && !!to && from > to;
  });

  private officeNames = computed(() => new Map(this.offices().map(o => [o.id, o.name])));

  /**
   * Built from the records rather than getAllEmployees: an employee with no
   * attendance has nothing to filter to, and one request fewer is one fewer
   * way for the screen to half-load.
   */
  employeeOptions = computed<EmployeeOption[]>(() => {
    const seen = new Map<number, string>();
    for (const r of this.records()) {
      if (!seen.has(r.user_id)) seen.set(r.user_id, this.personName(r.user));
    }
    return [...seen.entries()]
      .map(([id, name]) => ({ id, name }))
      .sort((a, b) => a.name.localeCompare(b.name, 'id'));
  });

  /**
   * The manager's offices, plus any office a record points at that the list
   * does not carry (an employee validated by another manager's office), so
   * no row is unreachable through the filter.
   */
  officeOptions = computed<OfficeOption[]>(() => {
    const options = [...this.offices()];
    const known = new Set(options.map(o => o.id));
    for (const r of this.records()) {
      const id = this.officeIdOf(r);
      if (id != null && !known.has(id)) {
        known.add(id);
        options.push({ id, name: this.officeName(id) });
      }
    }
    return options.sort((a, b) => a.name.localeCompare(b.name, 'id'));
  });

  filtered = computed<AttendanceRecord[]>(() => {
    if (this.rangeInvalid()) return [];
    const from = this.fromDate();
    const to = this.toDate();
    const employee = this.employeeId();
    const office = this.officeId();
    const status = this.statusFilter();
    return this.records().filter(r => {
      const day = this.dayKey(r.clock_in_time);
      if (from && day < from) return false;
      if (to && day > to) return false;
      if (employee != null && r.user_id !== employee) return false;
      if (office != null && this.officeIdOf(r) !== office) return false;
      if (status !== 'all' && r.status !== status) return false;
      return true;
    });
  });

  summary = computed<ReportSummary>(() => {
    const rows = this.filtered();
    const minimum = this.minimumWorkHours();
    const late = rows.filter(r => r.is_late);
    const onTime = rows.filter(r => !r.is_late && this.lateRated(r));
    const worked = rows.filter(r => r.work_hours != null);
    const totalHours = worked.reduce((sum, r) => sum + (r.work_hours ?? 0), 0);
    const lateMinutes = late.reduce((sum, r) => sum + (r.minutes_late || 0), 0);
    const rated = onTime.length + late.length;
    return {
      total: rows.length,
      employees: new Set(rows.map(r => r.user_id)).size,
      onTime: onTime.length,
      late: late.length,
      unrated: rows.length - rated,
      onTimePct: rated ? (onTime.length / rated) * 100 : 0,
      avgLateMinutes: late.length ? lateMinutes / late.length : 0,
      worked: worked.length,
      totalHours,
      avgHours: worked.length ? totalHours / worked.length : 0,
      belowMinimum: worked.filter(r => (r.work_hours ?? 0) < minimum).length,
    };
  });

  ngOnInit(): void {
    this.loadRecords();
    this.loadOffices();
    this.loadMinimum();
  }

  loadRecords(): void {
    this.loadingRecords.set(true);
    this.api.getAllRecords().subscribe({
      next: r => {
        this.records.set(Array.isArray(r?.data) ? r.data : []);
        this.loadingRecords.set(false);
      },
      error: e => {
        this.loadingRecords.set(false);
        this.error.set(e?.error?.error || 'Data absensi tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
      },
    });
  }

  /** Only needed for office names. The report still works without it — rows
   *  fall back to "Kantor #id" — so a failure is reported, not fatal. */
  loadOffices(): void {
    this.api.getAllOffices().subscribe({
      next: r => this.offices.set(Array.isArray(r?.data) ? r.data : []),
      error: e => this.error.set(e?.error?.error || 'Daftar kantor tidak bisa dimuat, jadi sebagian kantor tampil sebagai nomor. Pilih Muat ulang untuk mencoba lagi.'),
    });
  }

  loadMinimum(): void {
    this.loadingMinimum.set(true);
    this.api.getMinimumWorkHours().subscribe({
      next: r => {
        const value = Number(r?.minimum_work_hours);
        const minimum = value > 0 ? value : DEFAULT_MINIMUM_HOURS;
        this.minimumWorkHours.set(minimum);
        this.minimumDraft.set(minimum);
        this.loadingMinimum.set(false);
      },
      error: e => {
        this.loadingMinimum.set(false);
        this.error.set(
          e?.error?.error ||
          `Minimum jam kerja tidak bisa dimuat. Untuk sementara, penilaian memakai ${DEFAULT_MINIMUM_HOURS} jam.`,
        );
      },
    });
  }

  reload(): void {
    this.error.set('');
    this.loadRecords();
    this.loadOffices();
    this.loadMinimum();
  }

  resetFilters(): void {
    this.fromDate.set(this.monthStartKey());
    this.toDate.set(this.dayKeyOf(new Date()));
    this.employeeId.set(null);
    this.officeId.set(null);
    this.statusFilter.set('all');
  }

  // ── Minimum work hours setting ───────────────

  saveMinimum(): void {
    if (this.savingMinimum()) return;
    this.minimumError.set('');
    this.minimumSaved.set('');
    const value = Number(this.minimumDraft());
    // Mirrors the gateway's binding (required, min=1, max=24) so the manager
    // hears about it before the round trip rather than after.
    if (this.minimumDraft() == null || !Number.isFinite(value) || value < 1 || value > 24) {
      this.minimumError.set('Isi angka antara 1 dan 24 jam.');
      return;
    }
    this.savingMinimum.set(true);
    this.api.updateMinimumWorkHours({ minimum_work_hours: value }).subscribe({
      next: r => {
        const saved = Number(r?.minimum_work_hours) > 0 ? Number(r.minimum_work_hours) : value;
        this.minimumWorkHours.set(saved);
        this.minimumDraft.set(saved);
        this.savingMinimum.set(false);
        this.minimumSaved.set(`Tersimpan. Penilaian kini memakai minimum ${this.hoursText(saved)} jam.`);
      },
      error: e => {
        this.savingMinimum.set(false);
        this.minimumError.set(e?.error?.error || 'Minimum jam kerja belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  // ── Row interpretation ───────────────────────

  /**
   * The office a row belongs to: the one whose radius validated it, else the
   * employee's home office. Without the fallback, filtering by a branch
   * would hide exactly the out-of-radius clock-ins of that branch's staff —
   * the rows a manager most wants to look at.
   */
  officeIdOf(r: AttendanceRecord): number | null {
    return r.approved_office_id ?? r.user?.office_id ?? null;
  }

  officeName(id: number | null): string {
    if (id == null) return '—';
    return this.officeNames().get(id) ?? `Kantor #${id}`;
  }

  private isInstructor(r: AttendanceRecord): boolean {
    return r.user?.role === 'instructor';
  }

  /**
   * Whether the gateway judged this clock-in's punctuality at all. ClockIn
   * compares against an office's start time only when the employee is inside
   * that office's radius; out-of-radius, no-GPS and instructor clock-ins are
   * stored with is_late=false regardless of the hour, so showing them as
   * "on time" would be a claim nobody checked.
   */
  lateRated(r: AttendanceRecord): boolean {
    return r.approved_office_id != null;
  }

  /** Why a row has no validating office, in the words shown under the
   *  distance. Empty when it was inside a radius. */
  locationNote(r: AttendanceRecord): string {
    if (r.approved_office_id != null) return '';
    if (this.isInstructor(r)) return 'Instruktur, tanpa cek radius';
    if (r.distance < 0) return 'Tanpa GPS';
    return 'Di luar radius';
  }

  verdict(r: AttendanceRecord): Verdict {
    if (r.work_hours == null) return 'none';
    return r.work_hours >= this.minimumWorkHours() ? 'ok' : 'short';
  }

  private shortfall(r: AttendanceRecord): number {
    return Math.max(0, this.minimumWorkHours() - (r.work_hours ?? 0));
  }

  verdictLabel(r: AttendanceRecord): string {
    switch (this.verdict(r)) {
      case 'ok': return 'Cukup';
      case 'short': return `Kurang ${this.hoursText(this.shortfall(r))} jam`;
      default: return '—';
    }
  }

  // ── Display helpers ──────────────────────────

  personName(u: RecordUser | undefined): string {
    return u?.full_name || u?.username || '—';
  }

  statusLabel(status: AttendanceStatus): string {
    return status === 'approved' ? 'Disetujui' : status === 'rejected' ? 'Ditolak' : 'Menunggu';
  }

  dateText(value: string | null | undefined): string {
    const d = this.parse(value);
    if (!d) return '—';
    return d.toLocaleDateString('id-ID', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', timeZone: BUSINESS_TIME_ZONE });
  }

  timeText(value: string | null | undefined, empty = '—'): string {
    const d = this.parse(value);
    if (!d) return empty;
    return d.toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit', timeZone: BUSINESS_TIME_ZONE });
  }

  /** "8", "7,5", "7,99" — up to two decimals, because the column is
   *  decimal(10,2) and rounding 7,99 up to "8,0" next to "Kurang" reads as a
   *  contradiction. */
  hoursText(hours: number): string {
    return hours.toLocaleString('id-ID', { maximumFractionDigits: 2 });
  }

  workHoursText(r: AttendanceRecord): string {
    return r.work_hours == null ? '—' : `${this.hoursText(r.work_hours)} jam`;
  }

  /** Meters below a kilometre, kilometres above — "350 m", "2,4 km". */
  distanceText(r: AttendanceRecord): string {
    if (this.isInstructor(r) || r.distance < 0) return '—';
    if (r.distance < 1000) return `${Math.round(r.distance)} m`;
    return `${(r.distance / 1000).toLocaleString('id-ID', { maximumFractionDigits: 1 })} km`;
  }

  numberText(value: number, digits = 1): string {
    return value.toLocaleString('id-ID', { maximumFractionDigits: digits });
  }

  // ── CSV export ───────────────────────────────

  /**
   * Columns follow absence_alip's export, which payroll already reads: the
   * date sits right after the name as "Hari, dd/mm/yyyy". Status is appended
   * last because, unlike absence_alip, this screen can export rejected
   * clock-ins, and without it they would be indistinguishable from real ones.
   */
  exportCsv(): void {
    const rows = this.filtered();
    if (!rows.length) return;

    const header = [
      'Nama', 'Tanggal', 'Jam Masuk', 'Jam Keluar', 'Total Jam Kerja',
      'Jam Kerja', 'Kantor', 'Ketepatan', 'Jarak (m)', 'Status',
    ];
    const lines = rows.map(r => [
      this.csvText(this.personName(r.user)),
      this.csvDate(r.clock_in_time),
      this.timeText(r.clock_in_time, ''),
      this.timeText(r.clock_out_time, ''),
      r.work_hours == null ? '' : r.work_hours.toFixed(2),
      this.csvVerdict(r),
      this.csvText(this.csvOffice(r)),
      r.is_late ? `Terlambat ${r.minutes_late} menit` : this.lateRated(r) ? 'Tepat Waktu' : '-',
      this.isInstructor(r) || r.distance < 0 ? '' : String(Math.round(r.distance)),
      this.statusLabel(r.status),
    ]);

    const csv = [header, ...lines]
      .map(cells => cells.map(c => `"${c.replace(/"/g, '""')}"`).join(','))
      .join('\r\n');

    // The BOM is what makes Excel read the file as UTF-8; without it Excel
    // falls back to the system codepage and any non-ASCII letter in a name
    // or office arrives garbled.
    const blob = new Blob(['﻿' + csv + '\r\n'], { type: 'text/csv;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = `Laporan_Absensi_${this.fromDate() || 'awal'}_sd_${this.toDate() || 'sekarang'}.csv`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    // Revoked a tick later: some browsers start the download only after
    // click() returns, and a revoked URL downloads nothing.
    setTimeout(() => URL.revokeObjectURL(url), 0);
  }

  /** "Selasa, 28/10/2026". Assembled by hand rather than through Intl, whose
   *  id-ID output joins the weekday and the numeric date differently across
   *  browsers — and this column is parsed by whoever opens the sheet. */
  private csvDate(value: string): string {
    const d = this.parse(value);
    if (!d) return '';
    // The WITA day, like the table and the date filter: built from the
    // browser's getDate() a WIB laptop filed 00:30 WITA under the day before.
    const key = businessDayKey(d);
    const [y, m, day] = key.split('-');
    const weekday = new Date(Date.UTC(+y, +m - 1, +day)).getUTCDay();
    return `${DAY_NAMES[weekday]}, ${day}/${m}/${y}`;
  }

  /** Same wording as the gateway's getWorkHoursStatus and absence_alip. */
  private csvVerdict(r: AttendanceRecord): string {
    switch (this.verdict(r)) {
      case 'ok': return 'Terpenuhi';
      case 'short': return `Tidak Terpenuhi (Kurang ${+this.shortfall(r).toFixed(2)} jam)`;
      default: return '-';
    }
  }

  /** The office the row is filtered under, with the reason when no radius
   *  validated it — so an export filtered to one branch explains its
   *  out-of-radius rows instead of showing a bare "-". */
  private csvOffice(r: AttendanceRecord): string {
    const id = this.officeIdOf(r);
    const name = id == null ? 'Tanpa kantor' : this.officeName(id);
    const note = this.locationNote(r);
    return note ? `${name} (${note.toLowerCase()})` : name;
  }

  /** Names are typed by people; a leading = + - @ would run as a formula
   *  when the sheet is opened. */
  private csvText(value: string): string {
    return /^[=+\-@\t\r]/.test(value) ? `'${value}` : value;
  }

  // ── Dates ────────────────────────────────────

  private parse(value: string | null | undefined): Date | null {
    if (!value) return null;
    const d = new Date(value);
    return Number.isNaN(d.getTime()) ? null : d;
  }

  /**
   * The record's calendar day in WITA — the zone the table shows it in —
   * compared against
   * the date inputs as strings. Never `new Date('YYYY-MM-DD')`: that parses
   * as UTC midnight, which is 08:00 in WITA, so every clock-in before 08:00
   * on the first day fell out of the range — the bug absence_alip fixed in
   * 1bb0e2cd.
   */
  private dayKey(value: string): string {
    const d = this.parse(value);
    return d ? this.dayKeyOf(d) : '';
  }

  private monthStartKey(): string {
    return `${this.dayKeyOf(new Date()).slice(0, 8)}01`;
  }

  /** In WITA, not the browser's zone: a laptop on WIB filed a 00:30 WITA
   *  clock-in under the previous day while the table showed the right one. */
  private dayKeyOf(d: Date): string {
    return businessDayKey(d);
  }
}
