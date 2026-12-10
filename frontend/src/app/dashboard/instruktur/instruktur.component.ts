import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ApiService } from '../../core/services/api.service';
import { Instructor, InstructorInput, ScheduleSlot } from '../../core/models/instructor.model';
import { Course } from '../../core/models/course.model';

/**
 * Manager screen for instructors: profile, the courses they teach, and the
 * weekly availability grid the landing page publishes.
 *
 * Two things changed here. This screen used to edit bundled mock data against
 * routes that did not exist — the schedule PUT 404'd and ApiService's
 * catchError echoed the payload back, so the modal closed looking saved while
 * nothing was written, and the landing page went on rendering four mock
 * instructors. And an instructor is now a real staff account (a user with
 * role='instructor'), the same row that opens sessions and deducts quota, so
 * the form asks for a username and password.
 *
 * The grid's rows and columns are derived from the saved schedule rather than
 * hardcoded, which is the other half of the same bug: a slot added server-side
 * would otherwise never appear here.
 */
@Component({
  selector: 'app-instruktur',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './instruktur.component.html',
  styleUrl: './instruktur.component.css'
})
export class InstrukturComponent implements OnInit {
  private api = inject(ApiService);

  instructors = signal<Instructor[]>([]);
  courses = signal<Course[]>([]);
  loading = signal(true);
  saving = signal(false);
  error = signal('');
  loadError = signal('');

  // Profile form modal
  isFormOpen = false;
  editingInstructor: Instructor | null = null;
  formData: Partial<InstructorInput> = {};
  selectedCourseIds = signal<number[]>([]);

  // Schedule grid modal
  isScheduleOpen = false;
  scheduleInstructor: Instructor | null = null;
  /** Each slot's status when the grid was opened, keyed "day|timeSlot". */
  private scheduleOpened = new Map<string, string>();
  editingCell: { day: string; timeSlot: string } | null = null;
  cellValue = '';

  ngOnInit() {
    this.load();
    this.api.getCoursesForAdmin().subscribe({
      next: list => this.courses.set(list ?? []),
      error: () => this.loadError.set('Gagal memuat daftar kursus, jadi kursus yang diajar belum bisa dipilih. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  private load() {
    this.loading.set(true);
    this.loadError.set('');
    this.api.getInstructorSchedules().subscribe({
      next: data => {
        this.instructors.set(data ?? []);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.loadError.set('Gagal memuat daftar instruktur. Muat ulang halaman untuk mencoba lagi.');
      },
    });
  }

  courseLabel(c: Course): string {
    return [c.category, c.specifics].filter(Boolean).join(' — ');
  }

  /** Course names for the table cell, so the mapping is visible without
   *  opening the form. */
  taughtCourses(inst: Instructor): string {
    const ids = inst.courseIds ?? [];
    if (!ids.length) return 'Semua kursus';
    return this.courses()
      .filter(c => ids.includes(c.id))
      .map(c => this.courseLabel(c))
      .join(', ') || '—';
  }

  // ── Profile CRUD ─────────────────────────────
  openAddModal() {
    this.editingInstructor = null;
    this.error.set('');
    this.formData = {
      name: '', username: '', password: '', whatsapp: '',
      gender: 'Laki-laki', transmission: 'Manual', vehicle: '', age: undefined as any,
      isPublic: true,
    };
    this.selectedCourseIds.set([]);
    this.isFormOpen = true;
  }

  openEditModal(instructor: Instructor) {
    this.editingInstructor = instructor;
    this.error.set('');
    this.formData = {
      name: instructor.name,
      username: instructor.username,
      // Always blank: the form is never sent the current password, so a blank
      // submission means "leave it alone".
      password: '',
      whatsapp: instructor.whatsapp ?? '',
      gender: instructor.gender || 'Laki-laki',
      age: instructor.age,
      vehicle: instructor.vehicle,
      transmission: instructor.transmission || 'Manual',
      isPublic: instructor.isPublic ?? true,
    };
    this.selectedCourseIds.set([...(instructor.courseIds ?? [])]);
    this.isFormOpen = true;
  }

  closeForm() {
    this.isFormOpen = false;
  }

  isCourseSelected(id: number): boolean {
    return this.selectedCourseIds().includes(id);
  }

  toggleCourse(id: number) {
    this.selectedCourseIds.update(ids =>
      ids.includes(id) ? ids.filter(x => x !== id) : [...ids, id],
    );
  }

  saveInstructor() {
    if (this.saving()) return;
    this.saving.set(true);
    this.error.set('');

    const payload: InstructorInput = {
      name: (this.formData.name ?? '').trim(),
      username: (this.formData.username ?? '').trim(),
      whatsapp: (this.formData.whatsapp ?? '').trim(),
      gender: this.formData.gender ?? '',
      age: Number(this.formData.age) || 0,
      vehicle: (this.formData.vehicle ?? '').trim(),
      transmission: this.formData.transmission ?? '',
      isPublic: this.formData.isPublic ?? true,
      courseIds: this.selectedCourseIds(),
    };
    // Only sent when the box has something in it.
    if (this.formData.password) payload.password = this.formData.password;

    const write$ = this.editingInstructor
      ? this.api.updateInstructor(this.editingInstructor.id, payload)
      : this.api.createInstructor(payload);

    write$.subscribe({
      next: () => {
        this.saving.set(false);
        this.isFormOpen = false;
        this.load();
      },
      error: (e) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Data instruktur belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  deleteInstructor(instructor: Instructor) {
    if (!confirm(`Hapus instruktur "${instructor.name}"? Akunnya ikut dihapus, jadi dia tidak bisa masuk lagi.`)) return;
    this.api.deleteInstructor(instructor.id).subscribe({
      next: () => this.load(),
      error: (e) =>
        this.loadError.set(e?.error?.error || 'Instruktur belum terhapus. Periksa koneksi Anda, lalu coba lagi.'),
    });
  }

  // ── Weekly schedule grid ─────────────────────
  /**
   * Rows and columns come from the saved schedule, in the order the gateway
   * returned it. Hardcoding them here (and again on the landing page) is why
   * a change to the grid would not have shown up even once saving worked.
   */
  days(): string[] {
    return [...new Set((this.scheduleInstructor?.schedule ?? []).map(s => s.day))];
  }

  timeSlots(): string[] {
    return [...new Set((this.scheduleInstructor?.schedule ?? []).map(s => s.timeSlot))];
  }

  openScheduleModal(instructor: Instructor) {
    // A deep clone, so closing without saving discards the edits.
    this.scheduleInstructor = {
      ...instructor,
      schedule: (instructor.schedule ?? []).map(s => ({ ...s })),
    };
    this.scheduleOpened = new Map(
      (instructor.schedule ?? []).map(s => [`${s.day}|${s.timeSlot}`, s.status || 'Tersedia']),
    );
    this.editingCell = null;
    this.error.set('');
    this.isScheduleOpen = true;
  }

  closeSchedule() {
    this.isScheduleOpen = false;
    this.scheduleInstructor = null;
    this.editingCell = null;
  }

  getSlotStatus(day: string, timeSlot: string): string {
    const slot = this.scheduleInstructor?.schedule.find(s => s.day === day && s.timeSlot === timeSlot);
    return slot?.status || 'Tersedia';
  }

  getSlotClass(status: string): string {
    if (status === 'Tersedia') return 'slot-available';
    if (status === 'Libur') return 'slot-holiday';
    return 'slot-booked';
  }

  startEditCell(day: string, timeSlot: string) {
    this.editingCell = { day, timeSlot };
    const current = this.getSlotStatus(day, timeSlot);
    this.cellValue = current === 'Tersedia' ? '' : current;
  }

  isEditing(day: string, timeSlot: string): boolean {
    return this.editingCell?.day === day && this.editingCell?.timeSlot === timeSlot;
  }

  /** Quick-set a slot to "Tersedia" (free) or "Libur" (holiday). */
  setQuickStatus(status: string) {
    this.cellValue = status === 'Tersedia' ? '' : status;
    this.commitCell();
  }

  /** Save the typed student name (or status) into the active slot. */
  commitCell() {
    if (!this.editingCell || !this.scheduleInstructor) return;
    const value = this.cellValue.trim() || 'Tersedia';
    const slot = this.scheduleInstructor.schedule.find(
      s => s.day === this.editingCell!.day && s.timeSlot === this.editingCell!.timeSlot
    );
    if (slot) slot.status = value;
    this.editingCell = null;
    this.cellValue = '';
  }

  /**
   * Sends only the slots edited since the grid was opened. The whole grid, as
   * the list had loaded it, put back every other slot too: a student another
   * manager had booked into a slot meanwhile was wiped back to "Tersedia",
   * and the slot could then be booked twice.
   */
  saveSchedule() {
    if (!this.scheduleInstructor || this.saving()) return;
    const id = this.scheduleInstructor.id;
    const changed = this.scheduleInstructor.schedule.filter(
      s => (s.status || 'Tersedia') !== (this.scheduleOpened.get(`${s.day}|${s.timeSlot}`) ?? 'Tersedia'),
    );
    if (!changed.length) {
      this.closeSchedule();
      return;
    }
    this.saving.set(true);
    this.error.set('');
    this.api.updateInstructorSchedule(id, changed).subscribe({
      next: (saved: ScheduleSlot[]) => {
        this.saving.set(false);
        // The server's answer is the truth: it drops off-grid cells and fills
        // gaps, so echoing the local copy could show a grid that was not saved.
        this.instructors.update(list =>
          list.map(i => (i.id === id ? { ...i, schedule: saved } : i)),
        );
        this.closeSchedule();
      },
      error: (e) => {
        this.saving.set(false);
        this.error.set(e?.error?.error || 'Jadwal belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }
}
