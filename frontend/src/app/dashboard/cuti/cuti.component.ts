import { Component, signal, inject } from '@angular/core';
import { CommonModule } from '@angular/common';
import { AbstractControl, ReactiveFormsModule, FormBuilder, ValidationErrors, Validators } from '@angular/forms';
import { AttendanceService } from '../../core/services/attendance.service';

/** End on or after start, as the gateway requires (SubmitLeave). Checked
 *  here so the button stays off instead of the gateway answering with its
 *  field names. YYYY-MM-DD strings compare correctly as text. */
export function leaveRangeValidator(group: AbstractControl): ValidationErrors | null {
  const start = group.get('start_date')?.value;
  const end = group.get('end_date')?.value;
  return start && end && end < start ? { endBeforeStart: true } : null;
}

@Component({
  selector: 'app-cuti',
  standalone: true,
  imports: [CommonModule, ReactiveFormsModule],
  templateUrl: './cuti.component.html',
  styleUrl: './cuti.component.css',
})
export class CutiComponent {
  private api = inject(AttendanceService);
  private fb = inject(FormBuilder);

  form = this.fb.group({
    start_date: ['', Validators.required],
    end_date: ['', Validators.required],
    reason: ['', Validators.required],
  }, { validators: leaveRangeValidator });

  submitting = signal(false);
  message = signal('');
  isError = signal(false);

  onSubmit() {
    if (this.form.invalid) return;
    this.submitting.set(true);
    this.message.set('');

    this.api.submitLeave(this.form.value).subscribe({
      next: () => {
        this.message.set('Permohonan cuti terkirim. Pantau statusnya di Riwayat cuti.');
        this.isError.set(false);
        this.submitting.set(false);
        this.form.reset();
      },
      error: (e) => {
        this.message.set(e?.error?.error ?? 'Permohonan cuti belum terkirim. Periksa koneksi Anda, lalu coba lagi.');
        this.isError.set(true);
        this.submitting.set(false);
      },
    });
  }
}
