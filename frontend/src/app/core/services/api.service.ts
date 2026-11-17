import { Injectable } from '@angular/core';
import { HttpClient, HttpParams } from '@angular/common/http';
import { Observable, of } from 'rxjs';
import { catchError, map } from 'rxjs/operators';
import { Course } from '../models/course.model';
import { Instructor, InstructorInput, ScheduleSlot } from '../models/instructor.model';
import { CourseCategory } from '../models/course-category.model';
import { Mechanism } from '../models/mechanism.model';
import { LeadSignupInput, LeadSignupResult, StudentCrm } from '../models/student-crm.model';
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
  MOCK_COURSE_CATEGORIES,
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
  /**
   * The catalogue with no mock fallback, for screens that edit courses or
   * write a course id. The bundled courses reuse ids 1–13, so a fallback after
   * one failed read would offer rows whose writes land on different real
   * courses. The landing page reads getCoursesForLanding instead.
   */
  getCoursesForAdmin(): Observable<Course[]> {
    return this.http.get<Course[]>(`${this.baseUrl}/api/courses`);
  }

  /**
   * The landing page's catalogue: falls back to the bundled sample so the page
   * renders with the gateway down, and says which one it is. The sign-up form
   * needs the difference — a sample course id written into a real lead would
   * file the prospect under whatever real course shares that id.
   */
  getCoursesForLanding(): Observable<{ courses: Course[]; live: boolean }> {
    return this.getCoursesForAdmin().pipe(
      map(courses => ({ courses: courses ?? [], live: true })),
      catchError(() => of({ courses: MOCK_COURSES, live: false }))
    );
  }

  // Admin writes surface their errors instead of echoing the payload back.
  // The echo made a failed save indistinguishable from a successful one: the
  // modal closed, the screen re-read the list, and the change was simply not
  // there — which reads as "this screen cannot create/edit/delete". On a
  // create it also handed back a Date.now() id, so a queued image upload then
  // 404'd against a course that never existed. Reads still fall back.
  createCourse(course: Course): Observable<Course> {
    return this.http.post<Course>(`${this.baseUrl}/api/courses`, course);
  }

  updateCourse(course: Course): Observable<Course> {
    return this.http.put<Course>(`${this.baseUrl}/api/courses/${course.id}`, course);
  }

  deleteCourse(id: number): Observable<void> {
    return this.http.delete<void>(`${this.baseUrl}/api/courses/${id}`);
  }

  /**
   * Uploads a course's catalogue photograph. No mock fallback: pretending an
   * upload succeeded would leave the manager believing the image is live while
   * the catalogue still shows the old one.
   */
  uploadCourseImage(id: number, file: File): Observable<Course> {
    const form = new FormData();
    form.append('file', file);
    return this.http.post<Course>(`${this.baseUrl}/api/courses/${id}/image`, form);
  }

  /**
   * The catalogue image URL for a course. `imageName` is included as a cache
   * buster: the stored name changes on every replacement, so a new upload
   * arrives under a new URL and the browser cannot serve the previous one.
   */
  courseImageUrl(course: Course): string {
    return `${this.baseUrl}/api/courses/${course.id}/image?v=${course.imageName}`;
  }

  // ──────────────────────────────────────────
  // COURSE CATEGORIES  (the master behind Course.category)
  // ──────────────────────────────────────────
  getCourseCategories(): Observable<CourseCategory[]> {
    return this.getCourseCategoriesForAdmin().pipe(
      catchError(() => of(MOCK_COURSE_CATEGORIES))
    );
  }

  /**
   * The kategori screen's read, with no mock fallback. Every row it lists is an
   * edit and delete target, and the bundled categories carry ids 1–5 — falling
   * back would offer the manager fabricated rows whose writes land on real ones.
   */
  getCourseCategoriesForAdmin(): Observable<CourseCategory[]> {
    return this.http.get<CourseCategory[]>(`${this.baseUrl}/api/course-categories`);
  }

  createCourseCategory(cat: Partial<CourseCategory>): Observable<CourseCategory> {
    return this.http.post<CourseCategory>(`${this.baseUrl}/api/course-categories`, cat);
  }

  updateCourseCategory(cat: CourseCategory): Observable<CourseCategory> {
    return this.http.put<CourseCategory>(`${this.baseUrl}/api/course-categories/${cat.id}`, cat);
  }

  deleteCourseCategory(id: number): Observable<void> {
    return this.http.delete<void>(`${this.baseUrl}/api/course-categories/${id}`);
  }

  // ──────────────────────────────────────────
  // INSTRUCTORS & SCHEDULES  (Epic 3)
  // ──────────────────────────────────────────
  /**
   * The manager roster, read only by the instruktur screen. No mock fallback:
   * every card there is a staff account you can edit or delete, and the bundled
   * instructors carry ids 1–4 — a fallback would put fabricated people on the
   * screen whose delete button removes whichever real user has that id.
   */
  getInstructorSchedules(): Observable<Instructor[]> {
    return this.http.get<Instructor[]>(`${this.baseUrl}/api/instructors/schedule`);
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

  // The four instructor writes below deliberately break the mock-data echo
  // pattern used for content reads. An instructor is a staff account, and a
  // create that echoed the payload back would report a login that does not
  // exist. This is also what hid the schedule bug: /api/instructors did not
  // exist, the PUT 404'd, and catchError returned the payload — so the grid
  // closed looking saved while nothing was ever written. Errors surface now.
  createInstructor(input: InstructorInput): Observable<Instructor> {
    return this.http.post<Instructor>(`${this.baseUrl}/api/instructors`, input);
  }

  updateInstructor(id: number, input: InstructorInput): Observable<Instructor> {
    return this.http.put<Instructor>(`${this.baseUrl}/api/instructors/${id}`, input);
  }

  deleteInstructor(id: number): Observable<void> {
    return this.http.delete<void>(`${this.baseUrl}/api/instructors/${id}`);
  }

  /** Persist the full weekly schedule matrix for one instructor (Epic 3, AC2/AC3). */
  updateInstructorSchedule(id: number, schedule: ScheduleSlot[]): Observable<ScheduleSlot[]> {
    return this.http.put<ScheduleSlot[]>(`${this.baseUrl}/api/instructors/${id}/schedule`, schedule);
  }

  // ──────────────────────────────────────────
  // MECHANISMS  (Epic 4)
  // ──────────────────────────────────────────
  getMechanisms(): Observable<Mechanism[]> {
    return this.getMechanismsForAdmin().pipe(
      catchError(() => of(MOCK_MECHANISMS))
    );
  }

  /** No mock fallback: the Mekanisme screen edits and deletes these rows by
   *  id, and the bundled ones share ids with real steps. */
  getMechanismsForAdmin(): Observable<Mechanism[]> {
    return this.http.get<Mechanism[]>(`${this.baseUrl}/api/mechanisms`);
  }

  // Writes surface their errors, for the reason given above the course writes.
  createMechanism(mechanism: Mechanism): Observable<Mechanism> {
    return this.http.post<Mechanism>(`${this.baseUrl}/api/mechanisms`, mechanism);
  }

  updateMechanism(mechanism: Mechanism): Observable<Mechanism> {
    return this.http.put<Mechanism>(`${this.baseUrl}/api/mechanisms/${mechanism.id}`, mechanism);
  }

  deleteMechanism(id: number): Observable<void> {
    return this.http.delete<void>(`${this.baseUrl}/api/mechanisms/${id}`);
  }

  // ──────────────────────────────────────────
  // CRM & SESSIONS  (internal admin tooling)
  // ──────────────────────────────────────────
  getStudentsCrm(): Observable<StudentCrm[]> {
    return this.getStudentsCrmForAdmin().pipe(
      catchError(() => of(MOCK_STUDENTS_CRM))
    );
  }

  /** No mock fallback: CRM rows are edited and deleted by id, and the session
   *  form writes their ids into sessions — a mock row would point at a real
   *  stranger. */
  getStudentsCrmForAdmin(): Observable<StudentCrm[]> {
    return this.http.get<StudentCrm[]>(`${this.baseUrl}/api/crm/students`);
  }

  createStudentCrm(student: Partial<StudentCrm>): Observable<StudentCrm> {
    return this.http.post<StudentCrm>(`${this.baseUrl}/api/crm/students`, student);
  }

  updateStudentCrm(student: StudentCrm): Observable<StudentCrm> {
    return this.http.put<StudentCrm>(`${this.baseUrl}/api/crm/students/${student.id}`, student);
  }

  deleteStudentCrm(id: number): Observable<void> {
    return this.http.delete<void>(`${this.baseUrl}/api/crm/students/${id}`);
  }

  /** The landing page's sign-up form. Public (authInterceptor skips
   *  /api/public/*) and, like every write, no fallback: a sign-up that only
   *  looked sent would be a prospect nobody ever calls. */
  submitLeadSignup(input: LeadSignupInput): Observable<LeadSignupResult> {
    return this.http.post<LeadSignupResult>(`${this.baseUrl}/api/public/leads`, input);
  }

  getSessions(): Observable<Session[]> {
    return this.getSessionsForAdmin().pipe(
      catchError(() => of(MOCK_SESSIONS))
    );
  }

  /** No mock fallback, for the manager's Sesi screen: its Ubah/Hapus act by
   *  id, and the bundled sessions share ids 1–3 with real ones. */
  getSessionsForAdmin(): Observable<Session[]> {
    return this.http.get<Session[]>(`${this.baseUrl}/api/sessions`);
  }

  createSession(session: Partial<Session>): Observable<Session> {
    return this.http.post<Session>(`${this.baseUrl}/api/sessions`, session);
  }

  updateSession(id: number, session: Partial<Session>): Observable<Session> {
    return this.http.put<Session>(`${this.baseUrl}/api/sessions/${id}`, session);
  }

  deleteSession(id: number): Observable<void> {
    return this.http.delete<void>(`${this.baseUrl}/api/sessions/${id}`);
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
