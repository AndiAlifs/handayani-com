import { Component, OnInit, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { ApiService } from '../../core/services/api.service';
import { Instructor } from '../../core/models/instructor.model';

/**
 * The public instructor roster and weekly availability.
 *
 * The days and time slots are derived from the schedule that came back, not
 * from a local constant. They used to be hardcoded here AND in the admin
 * screen, which is the second half of why editing the grid appeared to do
 * nothing: even once saving worked, a slot the dashboard knew about would not
 * have been rendered by a page that only knew three of them.
 */
@Component({
  selector: 'app-instructor-schedule',
  standalone: true,
  imports: [CommonModule, TranslateModule],
  templateUrl: './instructor-schedule.component.html',
  styleUrl: './instructor-schedule.component.css'
})
export class InstructorScheduleComponent implements OnInit {
  private api = inject(ApiService);
  private translate = inject(TranslateService);

  instructors = signal<Instructor[]>([]);
  selectedInstructor = signal<Instructor | null>(null);

  ngOnInit(): void {
    this.api.getPublicInstructorSchedules().subscribe(data => {
      this.instructors.set(data ?? []);
      this.selectedInstructor.set(data?.[0] ?? null);
    });
  }

  selectInstructor(instructor: Instructor): void {
    this.selectedInstructor.set(instructor);
  }

  /** Columns, in the order the gateway returned them. */
  days(): string[] {
    return [...new Set((this.selectedInstructor()?.schedule ?? []).map(s => s.day))];
  }

  /** Rows, likewise. */
  timeSlots(): string[] {
    return [...new Set((this.selectedInstructor()?.schedule ?? []).map(s => s.timeSlot))];
  }

  getSlotStatus(day: string, timeSlot: string): string {
    const slot = this.selectedInstructor()?.schedule?.find(
      s => s.day === day && s.timeSlot === timeSlot
    );
    return slot?.status || 'Tersedia';
  }

  getSlotClass(status: string): string {
    if (status === 'Tersedia') return 'slot-available';
    if (status === 'Libur') return 'slot-holiday';
    return 'slot-booked';
  }

  /**
   * Public page must not leak customer names. The gateway already masks booked
   * slots to "Terisi" and ApiService masks the offline fallback, so this is
   * the third layer — and the one that also renders the label in the visitor's
   * language.
   */
  getSlotLabelKey(status: string): string {
    if (status === 'Tersedia') return 'INSTRUCTORS.AVAILABLE';
    if (status === 'Libur') return 'INSTRUCTORS.HOLIDAY';
    return 'INSTRUCTORS.BOOKED';
  }

  getSlotLabel(status: string): string {
    return this.translate.instant(this.getSlotLabelKey(status));
  }

  /** Day names come from the database as Indonesian, so English visitors get
   *  a lookup rather than a raw column value. Falls through unchanged for a
   *  day name the translations do not know. */
  dayLabel(day: string): string {
    const key = `DAYS.${day.toUpperCase()}`;
    const translated = this.translate.instant(key);
    return translated === key ? day : translated;
  }
}
