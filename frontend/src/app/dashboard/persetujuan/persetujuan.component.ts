import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { AttendanceService } from '../../core/services/attendance.service';
import { BUSINESS_TIME_ZONE } from '../../core/utils/business-time';

type Tab = 'clockin' | 'leave';
type Decision = 'approved' | 'rejected';
type LeaveStatus = 'pending' | 'approved' | 'rejected';
type LeaveFilter = LeaveStatus | 'all';

interface PersonRef {
  id: number;
  username: string;
  full_name?: string;
}

/** A clock-in recorded outside every office radius, waiting for a decision. */
interface PendingClockIn {
  id: number;
  clock_in_time: string;
  latitude: number;
  longitude: number;
  /** Meters from the nearest office. */
  distance: number;
  is_late: boolean;
  minutes_late: number;
  user: PersonRef;
}

interface LeaveRow {
  id: number;
  start_date: string;
  end_date: string;
  reason: string;
  status: LeaveStatus;
  created_at?: string;
  user: PersonRef;
}

/**
 * Manager approvals: leave requests, and any clock-in still marked pending.
 *
 * Leave is the main queue: employees could already submit it, and nothing
 * let a manager answer it.
 *
 * ClockIn no longer creates pending records — it approves every clock-in and
 * records whether it fell inside an office radius (NYAMPE dropped clock-in
 * approval; absence_alip 9d05b5dc). The clock-in queue holds only records
 * from before that, so they can be decided instead of sitting pending
 * forever. Out-of-radius clock-ins are reviewed on Laporan Absensi.
 *
 * Both decisions are final: the gateway only lets a pending record move to
 * approved or rejected, once.
 */
@Component({
  selector: 'app-persetujuan',
  standalone: true,
  imports: [CommonModule],
  templateUrl: './persetujuan.component.html',
  styleUrl: './persetujuan.component.css',
})
export class PersetujuanComponent implements OnInit {
  private api = inject(AttendanceService);

  /** Leave first: it is the queue that actually fills. */
  tab = signal<Tab>('leave');

  clockIns = signal<PendingClockIn[]>([]);
  loadingClockIns = signal(true);

  leaves = signal<LeaveRow[]>([]);
  loadingLeaves = signal(true);
  leaveFilter = signal<LeaveFilter>('pending');

  error = signal('');
  /** The row whose decision is in flight, so a double click cannot send two. */
  busyKey = signal<string | null>(null);

  pendingLeaveCount = computed(() => this.leaves().filter(l => l.status === 'pending').length);

  filteredLeaves = computed(() => {
    const filter = this.leaveFilter();
    return filter === 'all' ? this.leaves() : this.leaves().filter(l => l.status === filter);
  });

  ngOnInit(): void {
    this.loadClockIns();
    this.loadLeaves();
  }

  loadClockIns(): void {
    this.loadingClockIns.set(true);
    this.api.getPendingClockIns().subscribe({
      next: r => {
        this.clockIns.set(r?.data ?? []);
        this.loadingClockIns.set(false);
      },
      error: e => {
        this.loadingClockIns.set(false);
        this.error.set(e?.error?.error || 'Absensi yang menunggu persetujuan tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
      },
    });
  }

  loadLeaves(): void {
    this.loadingLeaves.set(true);
    this.api.getAllLeaveRequests().subscribe({
      next: r => {
        this.leaves.set(r?.data ?? []);
        this.loadingLeaves.set(false);
      },
      error: e => {
        this.loadingLeaves.set(false);
        this.error.set(e?.error?.error || 'Pengajuan cuti tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
      },
    });
  }

  reload(): void {
    this.error.set('');
    this.loadClockIns();
    this.loadLeaves();
  }

  // ── Decisions ────────────────────────────────

  decideClockIn(row: PendingClockIn, status: Decision): void {
    if (this.busyKey()) return;
    if (status === 'rejected' &&
        !confirm(`Tolak absensi ${this.personName(row.user)}? Keputusan ini tidak bisa diubah.`)) {
      return;
    }
    this.busyKey.set(`c${row.id}`);
    this.error.set('');
    this.api.updateClockInStatus(row.id, status).subscribe({
      next: () => {
        this.busyKey.set(null);
        // Decided rows leave the queue; this list is pending-only.
        this.clockIns.update(list => list.filter(c => c.id !== row.id));
      },
      error: e => {
        this.busyKey.set(null);
        this.error.set(e?.error?.error || 'Keputusan absensi belum tersimpan. Daftarnya sudah dimuat ulang. Periksa statusnya, lalu coba lagi.');
        // Someone else may have decided it first; the list is re-read either way.
        this.loadClockIns();
      },
    });
  }

  decideLeave(row: LeaveRow, status: Decision): void {
    if (this.busyKey()) return;
    if (status === 'rejected' &&
        !confirm(`Tolak cuti ${this.personName(row.user)}? Keputusan ini tidak bisa diubah.`)) {
      return;
    }
    this.busyKey.set(`l${row.id}`);
    this.error.set('');
    this.api.updateLeaveStatus(row.id, status).subscribe({
      next: () => {
        this.busyKey.set(null);
        this.leaves.update(list => list.map(l => (l.id === row.id ? { ...l, status } : l)));
      },
      error: e => {
        this.busyKey.set(null);
        this.error.set(e?.error?.error || 'Keputusan cuti belum tersimpan. Daftarnya sudah dimuat ulang. Periksa statusnya, lalu coba lagi.');
        this.loadLeaves();
      },
    });
  }

  // ── Display helpers ──────────────────────────

  personName(u: PersonRef | undefined): string {
    return u?.full_name || u?.username || '—';
  }

  /** Meters below a kilometre, kilometres above — "350 m", "2,4 km". */
  distanceText(meters: number): string {
    if (!meters && meters !== 0) return '—';
    if (meters < 1000) return `${Math.round(meters)} m`;
    return `${(meters / 1000).toLocaleString('id-ID', { maximumFractionDigits: 1 })} km`;
  }

  mapsUrl(row: PendingClockIn): string {
    return `https://www.google.com/maps?q=${row.latitude},${row.longitude}`;
  }

  /**
   * A leave day, from the calendar date the gateway sent. Leave dates are
   * date-only values serialised as midnight in the server's zone; through
   * `new Date()` a browser west of it showed every leave a day early.
   */
  dateText(value: string | undefined): string {
    if (!value || !/^\d{4}-\d{2}-\d{2}/.test(value)) return value || '—';
    const day = new Date(Date.UTC(+value.slice(0, 4), +value.slice(5, 7) - 1, +value.slice(8, 10)));
    return day.toLocaleDateString('id-ID', {
      weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC',
    });
  }

  dateTimeText(value: string | undefined): string {
    if (!value) return '—';
    const d = new Date(value);
    if (Number.isNaN(d.getTime())) return value;
    return d.toLocaleString('id-ID', {
      day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: BUSINESS_TIME_ZONE,
    });
  }

  /**
   * Inclusive day count. Read from the calendar date the gateway sent rather
   * than through Date arithmetic, so a timezone offset on the timestamps
   * cannot shift a one-day leave into zero or two.
   */
  leaveDays(row: LeaveRow): number {
    const day = (v: string) => Date.UTC(+v.slice(0, 4), +v.slice(5, 7) - 1, +v.slice(8, 10));
    const days = Math.round((day(row.end_date) - day(row.start_date)) / 86_400_000) + 1;
    return days > 0 ? days : 1;
  }

  leaveStatusLabel(status: LeaveStatus): string {
    return status === 'approved' ? 'Disetujui' : status === 'rejected' ? 'Ditolak' : 'Menunggu';
  }
}
