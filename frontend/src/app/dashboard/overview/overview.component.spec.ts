import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of } from 'rxjs';
import { OverviewComponent } from './overview.component';
import { ApiService } from '../../core/services/api.service';
import { StudentCrm } from '../../core/models/student-crm.model';
import { Session } from '../../core/models/session.model';

describe('OverviewComponent', () => {
  let fixture: ComponentFixture<OverviewComponent>;
  let component: OverviewComponent;
  let api: jasmine.SpyObj<ApiService>;

  const el = () => fixture.nativeElement as HTMLElement;
  const student = (id: number, status: StudentCrm['status']) => ({ id, name: `S${id}`, status } as StudentCrm);
  const session = (id: number, status: Session['status'], startTime: Date) =>
    ({ id, status, startTime } as Session);

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['getStudentsCrm', 'getSessions']);
    TestBed.configureTestingModule({
      imports: [OverviewComponent],
      providers: [{ provide: ApiService, useValue: api }],
    });
  });

  afterEach(() => fixture?.destroy());

  it('counts students by status and only future scheduled sessions', () => {
    const hour = 3600_000;
    api.getStudentsCrm.and.returnValue(of([
      student(1, 'active'), student(2, 'active'), student(3, 'lead'),
      student(4, 'completed'), student(5, 'active'),
    ]));
    api.getSessions.and.returnValue(of([
      session(1, 'scheduled', new Date(Date.now() + hour)),
      session(2, 'scheduled', new Date(Date.now() + 48 * hour)),
      session(3, 'scheduled', new Date(Date.now() - hour)),
      session(4, 'completed', new Date(Date.now() + hour)),
      session(5, 'cancelled', new Date(Date.now() + hour)),
    ]));
    fixture = TestBed.createComponent(OverviewComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();

    expect(component.students.length).toBe(5);
    expect(component.sessions.length).toBe(5);
    expect(component.stats).toEqual({ activeStudents: 3, leads: 1, completed: 1, upcomingSessions: 2 });
    const values = Array.from(el().querySelectorAll('.stat-value')).map(v => v.textContent!.trim());
    // Rendered order: active, leads, upcoming sessions, completed.
    expect(values).toEqual(['3', '1', '2', '1']);
  });

  // Stats wait for both reads, so a half-loaded view never shows wrong counts.
  it('computes nothing until both reads have arrived', () => {
    const students$ = new Subject<StudentCrm[]>();
    const sessions$ = new Subject<Session[]>();
    api.getStudentsCrm.and.returnValue(students$);
    api.getSessions.and.returnValue(sessions$);
    fixture = TestBed.createComponent(OverviewComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();

    students$.next([student(1, 'active')]);
    students$.complete();
    expect(component.students).toEqual([]);
    expect(component.stats.activeStudents).toBe(0);

    sessions$.next([]);
    sessions$.complete();
    expect(component.students.length).toBe(1);
    expect(component.stats).toEqual({ activeStudents: 1, leads: 0, completed: 0, upcomingSessions: 0 });
  });

  it('shows zeros when there is nothing yet', () => {
    api.getStudentsCrm.and.returnValue(of([]));
    api.getSessions.and.returnValue(of([]));
    fixture = TestBed.createComponent(OverviewComponent);
    fixture.detectChanges();
    const values = Array.from(el().querySelectorAll('.stat-value')).map(v => v.textContent!.trim());
    expect(values).toEqual(['0', '0', '0', '0']);
  });
});
