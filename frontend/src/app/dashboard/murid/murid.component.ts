import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { AttendanceService } from '../../core/services/attendance.service';

interface StudentRow {
  id: number;
  name: string;
  whatsapp: string;
  total_quota_hours: number;
  remaining_quota_hours: number;
  is_active: boolean;
  gender: string;
  meeting_point?: string;
  instructor?: { id: number; full_name?: string; username?: string };
}

interface InstructorOpt {
  id: number;
  full_name?: string;
  username?: string;
}

/**
 * Manager-only screen to add and list the learners that get a QR + WhatsApp
 * login. Creating one here also mints its public token/QR server-side, so the
 * new student can immediately sign in at /murid with their WhatsApp number.
 */
@Component({
  selector: 'app-murid',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './murid.component.html',
  styleUrl: './murid.component.css',
})
export class MuridComponent implements OnInit {
  private api = inject(AttendanceService);

  students = signal<StudentRow[]>([]);
  instructors = signal<InstructorOpt[]>([]);
  loading = signal(true);
  isModalOpen = false;
  saving = signal(false);
  error = signal('');

  formData: any = {};

  ngOnInit() {
    this.loadInstructors();
    this.loadStudents();
  }

  private loadStudents() {
    this.loading.set(true);
    this.api.getStudents().subscribe({
      next: (r: any) => {
        this.students.set(r?.data ?? []);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
  }

  private loadInstructors() {
    this.api.getAdminInstructors().subscribe({
      next: (r: any) => this.instructors.set(r?.data ?? []),
      error: () => {},
    });
  }

  instructorName(s: StudentRow): string {
    return s.instructor?.full_name || s.instructor?.username || '—';
  }

  openAddModal() {
    this.error.set('');
    this.formData = {
      gender: 'male',
      total_quota_hours: 24,
      instructor_id: this.instructors()[0]?.id,
    };
    this.isModalOpen = true;
  }

  closeModal() {
    this.isModalOpen = false;
  }

  saveStudent() {
    this.saving.set(true);
    this.error.set('');
    const payload = {
      name: this.formData.name,
      instructor_id: Number(this.formData.instructor_id),
      total_quota_hours: Number(this.formData.total_quota_hours),
      whatsapp: this.formData.whatsapp,
      gender: this.formData.gender,
      meeting_point: this.formData.meeting_point || '',
    };
    this.api.createStudent(payload).subscribe({
      next: () => {
        this.saving.set(false);
        this.isModalOpen = false;
        this.loadStudents();
      },
      error: (e) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Gagal menyimpan murid. Coba lagi.');
      },
    });
  }
}
