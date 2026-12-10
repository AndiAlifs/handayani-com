import { Component, OnInit, signal, inject } from '@angular/core';
import { CommonModule } from '@angular/common';
import { AttendanceService } from '../../core/services/attendance.service';
import { attendanceTodayLabel } from '../../core/utils/status-labels';

/**
 * What the employee is told after clocking in. The gateway's message says why
 * a clock-in needs approval ("Masuk diluar radius kantor", "Terlambat 12
 * menit"); showing only the bare status left a pending employee guessing.
 */
export function clockInNotice(r: { message?: string; status?: string }): string {
  const pending = r?.status === 'pending';
  if (!r?.message) {
    return pending ? 'Absen masuk tercatat dan menunggu persetujuan manajer.' : 'Absen masuk tercatat.';
  }
  if (!pending) return r.message;
  // The gateway's message already ends in a full stop; add the wait as its own sentence.
  const reason = r.message.trim().replace(/[.\s]+$/, '');
  return `${reason}. Menunggu persetujuan manajer.`;
}

@Component({
  selector: 'app-absensi',
  standalone: true,
  imports: [CommonModule],
  templateUrl: './absensi.component.html',
  styleUrl: './absensi.component.css',
})
export class AbsensiComponent implements OnInit {
  readonly statusLabel = attendanceTodayLabel;
  private api = inject(AttendanceService);
  today = signal<any>(null);
  loading = signal(false);
  message = signal('');
  error = signal('');

  ngOnInit() { this.refresh(); }

  refresh() {
    this.api.getTodayAttendance().subscribe({
      // The gateway wraps today's record as { data } — { data: null } before
      // the first clock-in. Stored whole, the wrapper was always truthy, so the
      // card never said "Belum absen" and never showed the times.
      next: (r) => this.today.set(r?.data ?? null),
      error: () => this.today.set(null),
    });
  }

  private withPosition(action: (lat: number, lng: number) => void) {
    // Both notices reset, so a failed attempt never shows beside the last
    // attempt's success.
    this.error.set('');
    this.message.set('');
    if (!navigator.geolocation) { this.error.set('Browser ini tidak bisa membaca lokasi. Buka halaman ini di browser lain, misalnya Chrome.'); return; }
    this.loading.set(true);
    navigator.geolocation.getCurrentPosition(
      (pos) => action(pos.coords.latitude, pos.coords.longitude),
      () => { this.loading.set(false); this.error.set('Lokasi Anda belum terbaca. Izinkan akses lokasi di browser, lalu coba lagi.'); },
      { enableHighAccuracy: true, timeout: 10000 },
    );
  }

  clockIn() {
    this.withPosition((latitude, longitude) => {
      this.api.clockIn({ latitude, longitude }).subscribe({
        next: (r) => { this.loading.set(false); this.message.set(clockInNotice(r)); this.refresh(); },
        error: (e) => { this.loading.set(false); this.error.set(e?.error?.error ?? 'Absen masuk belum tercatat. Periksa koneksi Anda, lalu coba lagi.'); },
      });
    });
  }

  clockOut() {
    this.withPosition((latitude, longitude) => {
      this.api.clockOut({ latitude, longitude }).subscribe({
        next: () => { this.loading.set(false); this.message.set('Absen pulang tercatat.'); this.refresh(); },
        error: (e) => { this.loading.set(false); this.error.set(e?.error?.error ?? 'Absen pulang belum tercatat. Periksa koneksi Anda, lalu coba lagi.'); },
      });
    });
  }
}
