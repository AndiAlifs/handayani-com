import { Component, OnInit } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ApiService } from '../../core/services/api.service';
import { Mechanism } from '../../core/models/mechanism.model';

@Component({
  selector: 'app-mekanisme',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './mekanisme.component.html',
  styleUrl: './mekanisme.component.css'
})
export class MekanismeComponent implements OnInit {
  mechanisms: Mechanism[] = [];
  isModalOpen = false;
  editingMechanism: Mechanism | null = null;
  formData: Partial<Mechanism> = {};
  saving = false;
  /** The modal's own failure, shown inside it. */
  error = '';
  /** A delete that failed, shown above the table. */
  loadError = '';

  constructor(private api: ApiService) {}

  ngOnInit() {
    this.load();
  }

  private load() {
    this.api.getMechanismsForAdmin().subscribe({
      next: data => (this.mechanisms = data ?? []),
      error: (e) => (this.loadError = e?.error?.error || 'Gagal memuat langkah SIM. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  formatPrice(price: number): string {
    if (price === 0) return 'Gratis';
    return new Intl.NumberFormat('id-ID', { style: 'currency', currency: 'IDR', minimumFractionDigits: 0 }).format(price);
  }

  openAddModal() {
    this.editingMechanism = null;
    this.error = '';
    this.formData = { cost: 0 };
    this.isModalOpen = true;
  }

  openEditModal(mechanism: Mechanism) {
    this.editingMechanism = mechanism;
    this.error = '';
    this.formData = { ...mechanism };
    this.isModalOpen = true;
  }

  closeModal() {
    this.isModalOpen = false;
  }

  /**
   * The modal closes only once the gateway has accepted the write, and the
   * table is re-read from it. It used to close immediately and patch the
   * local list from whatever ApiService echoed back — which on a failed save
   * was the form itself, so the row looked saved and vanished on reload.
   */
  saveMechanism() {
    if (this.saving) return;
    this.saving = true;
    this.error = '';

    const write$ = this.editingMechanism
      ? this.api.updateMechanism({ ...this.editingMechanism, ...this.formData } as Mechanism)
      : this.api.createMechanism({ ...(this.formData as Mechanism), id: 0 });

    write$.subscribe({
      next: () => {
        this.saving = false;
        this.isModalOpen = false;
        this.load();
      },
      error: (e) => {
        this.saving = false;
        this.error = e?.error?.error || 'Gagal menyimpan langkah. Coba lagi.';
      },
    });
  }

  deleteMechanism(id: number) {
    if (!confirm('Apakah Anda yakin ingin menghapus langkah ini?')) return;
    this.loadError = '';
    this.api.deleteMechanism(id).subscribe({
      next: () => (this.mechanisms = this.mechanisms.filter(m => m.id !== id)),
      error: (e) => (this.loadError = e?.error?.error || 'Gagal menghapus langkah.'),
    });
  }
}
