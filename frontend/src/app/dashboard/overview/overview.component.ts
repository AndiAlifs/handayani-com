import { Component, OnInit } from '@angular/core';
import { CommonModule } from '@angular/common';
import { Observable, forkJoin, of } from 'rxjs';
import { catchError } from 'rxjs/operators';
import { ApiService } from '../../core/services/api.service';
import { AuthService } from '../../core/services/auth.service';
import { StudentCrm } from '../../core/models/student-crm.model';
import { Session } from '../../core/models/session.model';

/** A figure the screen could not read is null and shows as "—". */
interface OverviewStats {
  activeStudents: number | null;
  leads: number | null;
  completed: number | null;
  upcomingSessions: number | null;
}

@Component({
  selector: 'app-overview',
  standalone: true,
  imports: [CommonModule],
  templateUrl: './overview.component.html',
  styleUrl: './overview.component.css'
})
export class OverviewComponent implements OnInit {
  students: StudentCrm[] = [];
  sessions: Session[] = [];

  stats: OverviewStats = {
    activeStudents: 0,
    leads: 0,
    completed: 0,
    upcomingSessions: 0
  };

  /** The CRM is manager-only on the gateway. An instructor (the other role
   *  this screen is offered to) would only ever get a 403, so their three
   *  student figures are not shown at all. */
  readonly canSeeCrm: boolean;

  constructor(private api: ApiService, auth: AuthService) {
    this.canSeeCrm = auth.isManager();
  }

  ngOnInit() {
    // These are business figures, not landing-page content, so they are read
    // without the bundled mock fallback: a failed read shows "—", never the
    // demo data's counts presented as the school's own.
    const failedAsNull = <T>(read$: Observable<T>) => read$.pipe(catchError(() => of(null)));
    // Wait for both reads before computing, so stats are never derived against a
    // half-loaded view (which briefly showed wrong counts when one resolved first).
    forkJoin({
      students: this.canSeeCrm ? failedAsNull(this.api.getStudentsCrmForAdmin()) : of(null),
      sessions: failedAsNull(this.api.getSessionsForAdmin()),
    }).subscribe(({ students, sessions }) => {
      this.students = students ?? [];
      this.sessions = sessions ?? [];
      this.calculateStats(students !== null, sessions !== null);
    });
  }

  private calculateStats(haveStudents: boolean, haveSessions: boolean) {
    const count = (status: StudentCrm['status']) =>
      haveStudents ? this.students.filter(s => s.status === status).length : null;
    this.stats.activeStudents = count('active');
    this.stats.leads = count('lead');
    this.stats.completed = count('completed');

    const now = new Date();
    this.stats.upcomingSessions = haveSessions
      ? this.sessions.filter(s => s.status === 'scheduled' && new Date(s.startTime) >= now).length
      : null;
  }
}
