import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { OverviewComponent } from './overview.component';
import { ApiService } from '../../core/services/api.service';
import { AuthService } from '../../core/services/auth.service';
import { StudentCrm } from '../../core/models/student-crm.model';
import { Session } from '../../core/models/session.model';

describe('OverviewComponent', () => {
  let fixture: ComponentFixture<OverviewComponent>;
  let component: OverviewComponent;
  let api: jasmine.SpyObj<ApiService>;
  let isManager: boolean;

  const el = () => fixture.nativeElement as HTMLElement;
  const student = (id: number, status: StudentCrm['status']) => ({ id, name: `S${id}`, status } as StudentCrm);
  const session = (id: number, status: Session['status'], startTime: Date) =>
    ({ id, status, startTime } as Session);

  beforeEach(() => {
    // The fallback variants are spied on only so a test can prove they are
    // never called: the overview must not show the bundled demo figures.
    api = jasmine.createSpyObj<ApiService>('ApiService', [
      'getStudentsCrmForAdmin', 'getSessionsForAdmin', 'getStudentsCrm', 'getSessions',
    ]);
    isManager = true;
    TestBed.configureTestingModule({
      imports: [OverviewComponent],
      providers: [
        { provide: ApiService, useValue: api },
        { provide: AuthService, useValue: { isManager: () => isManager } },
      ],
    });
  });

  afterEach(() => fixture?.destroy());

  it('counts students by status and only future scheduled sessions', () => {
    const hour = 3600_000;
    api.getStudentsCrmForAdmin.and.returnValue(of([
      student(1, 'active'), student(2, 'active'), student(3, 'lead'),
      student(4, 'completed'), student(5, 'active'),
    ]));
    api.getSessionsForAdmin.and.returnValue(of([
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
    api.getStudentsCrmForAdmin.and.returnValue(students$);
    api.getSessionsForAdmin.and.returnValue(sessions$);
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
    api.getStudentsCrmForAdmin.and.returnValue(of([]));
    api.getSessionsForAdmin.and.returnValue(of([]));
    fixture = TestBed.createComponent(OverviewComponent);
    fixture.detectChanges();
    const values = Array.from(el().querySelectorAll('.stat-value')).map(v => v.textContent!.trim());
    expect(values).toEqual(['0', '0', '0', '0']);
  });

  // The CRM is manager-only. An instructor's read was always a 403, and the
  // mock fallback turned it into the demo data's student counts.
  it('shows an instructor only the session figure, and never reads the CRM', () => {
    isManager = false;
    api.getSessionsForAdmin.and.returnValue(of([
      session(1, 'scheduled', new Date(Date.now() + 3600_000)),
    ]));
    fixture = TestBed.createComponent(OverviewComponent);
    fixture.detectChanges();

    expect(api.getStudentsCrmForAdmin).not.toHaveBeenCalled();
    expect(api.getStudentsCrm).not.toHaveBeenCalled();
    const values = Array.from(el().querySelectorAll('.stat-value')).map(v => v.textContent!.trim());
    expect(values).toEqual(['1']);
    expect(el().textContent).not.toContain('Murid aktif');
  });

  it('shows a dash, not demo figures, for a read that failed', () => {
    api.getStudentsCrmForAdmin.and.returnValue(throwError(() => ({ status: 503 })));
    api.getSessionsForAdmin.and.returnValue(of([]));
    fixture = TestBed.createComponent(OverviewComponent);
    fixture.detectChanges();

    expect(api.getStudentsCrm).not.toHaveBeenCalled();
    expect(api.getSessions).not.toHaveBeenCalled();
    const values = Array.from(el().querySelectorAll('.stat-value')).map(v => v.textContent!.trim());
    // Rendered order: active, leads, upcoming sessions, completed.
    expect(values).toEqual(['—', '—', '0', '—']);
  });
  it('shows the figures on the header band and the banner without emoji', () => {
    api.getStudentsCrmForAdmin.and.returnValue(of([]));
    api.getSessionsForAdmin.and.returnValue(of([]));
    fixture = TestBed.createComponent(OverviewComponent);
    fixture.detectChanges();
    expect(el().querySelectorAll('.page-header .stats-grid .stat-card').length).toBe(4);
    const banner = el().querySelector('.welcome-banner')!;
    expect(banner.textContent).not.toContain('\u{1F680}');
    expect(banner.querySelector('.banner-illustration svg')).not.toBeNull();
  });
});
