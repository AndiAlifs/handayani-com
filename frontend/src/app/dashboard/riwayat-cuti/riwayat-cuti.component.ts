import { Component, OnInit, signal, inject } from '@angular/core';
import { CommonModule } from '@angular/common';
import { AttendanceService } from '../../core/services/attendance.service';
import { idDate } from '../../core/utils/id-date';

@Component({
  selector: 'app-riwayat-cuti',
  standalone: true,
  imports: [CommonModule],
  templateUrl: './riwayat-cuti.component.html',
  styleUrl: './riwayat-cuti.component.css',
})
export class RiwayatCutiComponent implements OnInit {
  private api = inject(AttendanceService);
  readonly idDate = idDate;

  leaveHistory = signal<any[]>([]);
  loading = signal(false);
  errorMessage = signal('');

  ngOnInit() { this.load(); }

  load() {
    this.loading.set(true);
    this.errorMessage.set('');
    this.api.getMyLeaveHistory().subscribe({
      next: (response) => {
        this.leaveHistory.set(response.data || []);
        this.loading.set(false);
      },
      error: () => {
        this.errorMessage.set('Riwayat cuti tidak bisa dimuat. Periksa koneksi Anda, lalu muat ulang halaman.');
        this.loading.set(false);
      },
    });
  }


  statusText(status: string): string {
    switch (status) {
      case 'approved': return 'Disetujui';
      case 'rejected': return 'Ditolak';
      case 'pending':  return 'Menunggu';
      default:         return status.toUpperCase();
    }
  }


  calculateDuration(startDate: string, endDate: string): number {
    const start = new Date(startDate);
    const end = new Date(endDate);
    return Math.ceil(Math.abs(end.getTime() - start.getTime()) / (1000 * 60 * 60 * 24)) + 1;
  }
}
