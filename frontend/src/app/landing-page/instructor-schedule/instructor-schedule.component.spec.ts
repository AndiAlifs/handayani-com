import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { InstructorScheduleComponent } from './instructor-schedule.component';
import { ApiService } from '../../core/services/api.service';
import { Instructor } from '../../core/models/instructor.model';

class FakeLoader implements TranslateLoader {
  getTranslation() {
    return of({
      INSTRUCTORS: { AVAILABLE: 'Available', HOLIDAY: 'Day off', BOOKED: 'Booked' },
      DAYS: { SENIN: 'Monday', SELASA: 'Tuesday' },
    });
  }
}

const A: Instructor = {
  id: 1, name: 'Pak Andi', gender: 'L', age: 45, vehicle: 'Avanza', transmission: 'Manual',
  schedule: [
    { day: 'Senin', timeSlot: '08:00', status: 'Tersedia' },
    { day: 'Selasa', timeSlot: '08:00', status: 'Terisi' },
    { day: 'Senin', timeSlot: '10:00', status: 'Libur' },
    { day: 'Minggu', timeSlot: '10:00', status: '' },
  ],
};
const B: Instructor = { id: 2, name: 'Bu Sari', gender: '', age: 0, vehicle: '', transmission: '', schedule: [] };

describe('InstructorScheduleComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<InstructorScheduleComponent>;
  let cmp: InstructorScheduleComponent;

  function setup(data: Instructor[] | null) {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['getPublicInstructorSchedules']);
    api.getPublicInstructorSchedules.and.returnValue(of(data as Instructor[]));
    TestBed.configureTestingModule({
      imports: [InstructorScheduleComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [{ provide: ApiService, useValue: api }],
    });
    TestBed.inject(TranslateService).use('en');
    fixture = TestBed.createComponent(InstructorScheduleComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  }

  const text = (): string => fixture.nativeElement.textContent;

  it('reads the public (masked) roster, selects the first instructor and renders the grid', () => {
    setup([A, B]);
    expect(api.getPublicInstructorSchedules).toHaveBeenCalled();
    expect(cmp.instructors().length).toBe(2);
    expect(cmp.selectedInstructor()).toBe(A);
    expect(text()).toContain('Pak Andi');
    expect(text()).toContain('Monday');
    expect(text()).toContain('Booked');
    expect(fixture.nativeElement.querySelectorAll('.slot-holiday').length).toBeGreaterThan(0);
  });

  it('copes with an empty or missing roster', () => {
    setup(null);
    expect(cmp.instructors()).toEqual([]);
    expect(cmp.selectedInstructor()).toBeNull();
    expect(cmp.days()).toEqual([]);
    expect(cmp.timeSlots()).toEqual([]);
    expect(cmp.getSlotStatus('Senin', '08:00')).toBe('Tersedia');
  });

  it('derives columns and rows from the schedule, in gateway order', () => {
    setup([A, B]);
    expect(cmp.days()).toEqual(['Senin', 'Selasa', 'Minggu']);
    expect(cmp.timeSlots()).toEqual(['08:00', '10:00']);
  });

  it('switches instructor', () => {
    setup([A, B]);
    cmp.selectInstructor(B);
    fixture.detectChanges();
    expect(cmp.selectedInstructor()).toBe(B);
    expect(cmp.days()).toEqual([]);
  });

  it('reads slot status, treating a blank or missing slot as available', () => {
    setup([A]);
    expect(cmp.getSlotStatus('Selasa', '08:00')).toBe('Terisi');
    expect(cmp.getSlotStatus('Minggu', '10:00')).toBe('Tersedia');
    expect(cmp.getSlotStatus('Rabu', '08:00')).toBe('Tersedia');
  });

  it('classes and labels each status without ever showing a name', () => {
    setup([A]);
    expect(cmp.getSlotClass('Tersedia')).toBe('slot-available');
    expect(cmp.getSlotClass('Libur')).toBe('slot-holiday');
    expect(cmp.getSlotClass('Budi Santoso')).toBe('slot-booked');
    expect(cmp.getSlotLabelKey('Tersedia')).toBe('INSTRUCTORS.AVAILABLE');
    expect(cmp.getSlotLabelKey('Libur')).toBe('INSTRUCTORS.HOLIDAY');
    expect(cmp.getSlotLabelKey('Budi Santoso')).toBe('INSTRUCTORS.BOOKED');
    // What the template renders through | translate, in the visitor's language.
    const t = TestBed.inject(TranslateService);
    expect(t.instant(cmp.getSlotLabelKey('Tersedia'))).toBe('Available');
    expect(t.instant(cmp.getSlotLabelKey('Libur'))).toBe('Day off');
    expect(t.instant(cmp.getSlotLabelKey('Budi Santoso'))).toBe('Booked');
  });

  it('translates known day names and passes unknown ones through', () => {
    setup([A]);
    expect(cmp.dayLabel('Senin')).toBe('Monday');
    expect(cmp.dayLabel('Minggu')).toBe('Minggu');
  });
});
