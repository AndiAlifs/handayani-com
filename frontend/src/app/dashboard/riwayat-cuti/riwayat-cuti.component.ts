import { Component, OnInit, signal, inject } from '@angular/core';
import { CommonModule } from '@angular/common';
import { AttendanceService } from '../../core/services/attendance.service';

@Component({
  selector: 'app-riwayat-cuti',
  standalone: true,
  imports: [CommonModule],
  templateUrl: './riwayat-cuti.component.html',
  styleUrl: './riwayat-cuti.component.css',
})
export class RiwayatCutiComponent implements OnInit {
  private api = inject(AttendanceService);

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
        this.errorMessage.set('Gagal memuat riwayat cuti. Silakan coba lagi.');
        this.loading.set(false);
      },
    });
  }


  statusText(status: string): string {
    switch (status) {
      case 'approved': return 'DISETUJUI';
      case 'rejected': return 'DITOLAK';
      case 'pending':  return 'MENUNGGU';
      default:         return status.toUpperCase();
    }
  }


  calculateDuration(startDate: string, endDate: string): number {
    const start = new Date(startDate);
    const end = new Date(endDate);
    return Math.ceil(Math.abs(end.getTime() - start.getTime()) / (1000 * 60 * 60 * 24)) + 1;
  }
}
