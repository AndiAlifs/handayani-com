import { Injectable } from '@angular/core';
import { HttpClient, HttpParams } from '@angular/common/http';
import { Observable, of } from 'rxjs';
import { catchError, map } from 'rxjs/operators';
import { Course } from '../models/course.model';
import { Instructor, ScheduleSlot } from '../models/instructor.model';
import { Mechanism } from '../models/mechanism.model';
import { StudentCrm } from '../models/student-crm.model';
import { Session } from '../models/session.model';
import {
  WhatsAppStatus,
  WhatsAppMessage,
  WhatsAppConfig,
  WhatsAppConfigInput,
  WhatsAppConfigTest,
  WhatsAppMessageFilter
} from '../models/whatsapp.model';
import {
  MOCK_COURSES,
  MOCK_INSTRUCTORS,
  MOCK_MECHANISMS,
  MOCK_STUDENTS_CRM,
  MOCK_SESSIONS,
  MOCK_WHATSAPP_STATUS,
  MOCK_WHATSAPP_MESSAGES
} from './mock-data';
import { environment } from '../../../environments/environment';

/**
 * ApiService talks to the Golang backend documented in the PRD (Epic 2-5).
 * Every call degrades gracefully: if the backend is unreachable the read
 * methods fall back to bundled mock data and the write methods echo the
 * payload back (assigning a client-side id for creates) so the dashboard
 * stays fully functional for offline demos.
 */
@Injectable({
  providedIn: 'root'
})
export class ApiService {
  private baseUrl = environment.apiBaseUrl;

  constructor(private http: HttpClient) {}

  // ──────────────────────────────────────────
  // COURSES  (Epic 2)
  // ──────────────────────────────────────────
  getCourses(): Observable<Course[]> {
    return this.http.get<Course[]>(`${this.baseUrl}/api/courses`).pipe(
      catchError(() => of(MOCK_COURSES))
    );
  }

  createCourse(course: Course): Observable<Course> {
    return this.http.post<Course>(`${this.baseUrl}/api/courses`, course).pipe(
      catchError(() => of({ ...course, id: course.id || Date.now() }))
    );
  }

  updateCourse(course: Course): Observable<Course> {
    return this.http.put<Course>(`${this.baseUrl}/api/courses/${course.id}`, course).pipe(
      catchError(() => of(course))
    );
  }

  deleteCourse(id: number): Observable<boolean> {
    return this.http.delete<void>(`${this.baseUrl}/api/courses/${id}`).pipe(
      map(() => true),
      catchError(() => of(true))
    );
  }

  // ──────────────────────────────────────────
  // INSTRUCTORS & SCHEDULES  (Epic 3)
  // ──────────────────────────────────────────
  getInstructorSchedules(): Observable<Instructor[]> {
    return this.http.get<Instructor[]>(`${this.baseUrl}/api/instructors/schedule`).pipe(
      catchError(() => of(MOCK_INSTRUCTORS))
    );
  }

  /**
   * Public landing-page read. Booked slots carry the student's name, which must
   * never be exposed publicly — the backend `/schedule/public` endpoint masks
   * them to "Terisi", and we re-mask here so the mock-data fallback (used when
   * the backend is down) stays private too.
   */
  getPublicInstructorSchedules(): Observable<Instructor[]> {
    return this.http.get<Instructor[]>(`${this.baseUrl}/api/instructors/schedule/public`).pipe(
      catchError(() => of(MOCK_INSTRUCTORS)),
      map(list => this.maskBookedSlots(list))
    );
  }

  /** Returns a copy with booked statuses masked — never mutates the shared mock. */
  private maskBookedSlots(instructors: Instructor[]): Instructor[] {
    return instructors.map(inst => ({
      ...inst,
      schedule: inst.schedule.map(slot => ({
        ...slot,
        status: slot.status === 'Tersedia' || slot.status === 'Libur' ? slot.status : 'Terisi'
      }))
    }));
  }

  createInstructor(instructor: Instructor): Observable<Instructor> {
    return this.http.post<Instructor>(`${this.baseUrl}/api/instructors`, instructor).pipe(
      catchError(() => of({ ...instructor, id: instructor.id || Date.now() }))
    );
  }

  updateInstructor(instructor: Instructor): Observable<Instructor> {
    return this.http.put<Instructor>(`${this.baseUrl}/api/instructors/${instructor.id}`, instructor).pipe(
      catchError(() => of(instructor))
    );
  }

  deleteInstructor(id: number): Observable<boolean> {
    return this.http.delete<void>(`${this.baseUrl}/api/instructors/${id}`).pipe(
      map(() => true),
      catchError(() => of(true))
    );
  }

  /** Persist the full weekly schedule matrix for one instructor (Epic 3, AC2/AC3). */
  updateInstructorSchedule(id: number, schedule: ScheduleSlot[]): Observable<ScheduleSlot[]> {
    return this.http.put<ScheduleSlot[]>(`${this.baseUrl}/api/instructors/${id}/schedule`, schedule).pipe(
      catchError(() => of(schedule))
    );
  }

  // ──────────────────────────────────────────
  // MECHANISMS  (Epic 4)
  // ──────────────────────────────────────────
  getMechanisms(): Observable<Mechanism[]> {
    return this.http.get<Mechanism[]>(`${this.baseUrl}/api/mechanisms`).pipe(
      catchError(() => of(MOCK_MECHANISMS))
    );
  }

  createMechanism(mechanism: Mechanism): Observable<Mechanism> {
    return this.http.post<Mechanism>(`${this.baseUrl}/api/mechanisms`, mechanism).pipe(
      catchError(() => of({ ...mechanism, id: mechanism.id || Date.now() }))
    );
  }

  updateMechanism(mechanism: Mechanism): Observable<Mechanism> {
    return this.http.put<Mechanism>(`${this.baseUrl}/api/mechanisms/${mechanism.id}`, mechanism).pipe(
      catchError(() => of(mechanism))
    );
  }

  deleteMechanism(id: number): Observable<boolean> {
    return this.http.delete<void>(`${this.baseUrl}/api/mechanisms/${id}`).pipe(
      map(() => true),
      catchError(() => of(true))
    );
  }

  // ──────────────────────────────────────────
  // CRM & SESSIONS  (internal admin tooling)
  // ──────────────────────────────────────────
  getStudentsCrm(): Observable<StudentCrm[]> {
    return this.http.get<StudentCrm[]>(`${this.baseUrl}/api/crm/students`).pipe(
      catchError(() => of(MOCK_STUDENTS_CRM))
    );
  }

  getSessions(): Observable<Session[]> {
    return this.http.get<Session[]>(`${this.baseUrl}/api/sessions`).pipe(
      catchError(() => of(MOCK_SESSIONS))
    );
  }

  /**
   * Sends raw instructor notes for AI analysis. On HTTP error (backend down)
   * falls back to a locally-computed mock analysis so the demo keeps working.
   */
  analyzeSession(session: Session, rawNotes: string): Observable<Session> {
    return this.http.post<Session>(`${this.baseUrl}/api/sessions/${session.id}/analyze`, { rawNotes }).pipe(
      catchError(() => of(this.mockAnalyze(session, rawNotes)))
    );
  }

  // ──────────────────────────────────────────
  // WHATSAPP (WAHA) — manager-only admin
  // ──────────────────────────────────────────
  getWhatsAppStatus(): Observable<WhatsAppStatus> {
    return this.http.get<WhatsAppStatus>(`${this.baseUrl}/api/admin/whatsapp/status`).pipe(
      catchError(() => of(MOCK_WHATSAPP_STATUS))
    );
  }

  startWhatsApp(): Observable<WhatsAppStatus> {
    return this.http.post<WhatsAppStatus>(`${this.baseUrl}/api/admin/whatsapp/start`, {}).pipe(
      catchError(() => of(MOCK_WHATSAPP_STATUS))
    );
  }

  stopWhatsApp(): Observable<WhatsAppStatus> {
    return this.http.post<WhatsAppStatus>(`${this.baseUrl}/api/admin/whatsapp/stop`, {}).pipe(
      catchError(() => of(MOCK_WHATSAPP_STATUS))
    );
  }

  restartWhatsApp(): Observable<WhatsAppStatus> {
    return this.http.post<WhatsAppStatus>(`${this.baseUrl}/api/admin/whatsapp/restart`, {}).pipe(
      catchError(() => of(MOCK_WHATSAPP_STATUS))
    );
  }

  logoutWhatsApp(): Observable<WhatsAppStatus> {
    return this.http.post<WhatsAppStatus>(`${this.baseUrl}/api/admin/whatsapp/logout`, {}).pipe(
      catchError(() => of(MOCK_WHATSAPP_STATUS))
    );
  }

  /** QR image for pairing. Binary — no mock fallback (the UI hides it when offline). */
  getWhatsAppQR(): Observable<Blob> {
    return this.http.get(`${this.baseUrl}/api/admin/whatsapp/qr`, { responseType: 'blob' });
  }

  sendTestMessage(phone: string, text: string): Observable<WhatsAppMessage | null> {
    return this.http.post<WhatsAppMessage>(`${this.baseUrl}/api/admin/whatsapp/send-test`, { phone, text }).pipe(
      catchError(() => of(null))
    );
  }

  /**
   * Filtering happens server-side: the endpoint is capped at a page of rows, so
   * filtering in the browser would only ever search what was already fetched
   * and would silently hide older matches. `before` is an id cursor for paging.
   */
  getMessageLog(
    filter?: Partial<WhatsAppMessageFilter>,
    page?: { before?: number; limit?: number }
  ): Observable<WhatsAppMessage[]> {
    let params = new HttpParams();
    for (const [k, v] of Object.entries(filter ?? {})) {
      if (v) params = params.set(k, String(v));
    }
    if (page?.before) params = params.set('before', String(page.before));
    if (page?.limit) params = params.set('limit', String(page.limit));

    return this.http
      .get<WhatsAppMessage[]>(`${this.baseUrl}/api/admin/whatsapp/messages`, { params })
      .pipe(catchError(() => of(MOCK_WHATSAPP_MESSAGES)));
  }

  // ──────────────────────────────────────────
  // WAHA CONNECTION SETTINGS — manager-only
  //
  // Note these four deliberately break the mock-data fallback pattern used
  // everywhere else in this service. A settings screen that invents plausible
  // values when the gateway is down would tell you the connection is configured
  // one way while it is really configured another — the same reasoning that
  // keeps the public student page off this service. Errors surface instead.
  // ──────────────────────────────────────────

  getWhatsAppConfig(): Observable<WhatsAppConfig> {
    return this.http.get<WhatsAppConfig>(`${this.baseUrl}/api/admin/whatsapp/config`);
  }

  saveWhatsAppConfig(input: WhatsAppConfigInput): Observable<WhatsAppConfig> {
    return this.http.put<WhatsAppConfig>(`${this.baseUrl}/api/admin/whatsapp/config`, input);
  }

  /** Drops every override, reverting to the environment. Also the only way to clear a stored key. */
  resetWhatsAppConfig(): Observable<WhatsAppConfig> {
    return this.http.delete<WhatsAppConfig>(`${this.baseUrl}/api/admin/whatsapp/config`);
  }

  /** Probes a candidate configuration without saving it. */
  testWhatsAppConfig(input: WhatsAppConfigInput): Observable<WhatsAppConfigTest> {
    return this.http.post<WhatsAppConfigTest>(`${this.baseUrl}/api/admin/whatsapp/config/test`, input);
  }

  private mockAnalyze(session: Session, rawNotes: string): Session {
    const nearEnd = session.sessionNumber >= session.totalSessions - 2;
    return {
      ...session,
      rawNotes,
      status: 'completed',
      aiAnalysis: {
        strengths: ['Kontrol kemudi dasar', 'Kepatuhan instruksi'],
        weaknesses: ['Perlu perbaikan pada saat parkir', 'Masih ragu saat perpindahan gigi'],
        recommendedNextFocus: 'Fokus pada teknik parkir paralel dan mundur di area sempit.',
        upsellRecommendation: nearEnd
          ? 'Siswa hampir menyelesaikan paket namun masih ada kekurangan teknis. Tawarkan paket top-up 3 sesi tambahan.'
          : undefined
      }
    };
  }
}
