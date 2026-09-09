import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Observable } from 'rxjs';
import { environment } from '../../../environments/environment';

export interface StudentPageMaterialFile {
  id: number;
  original_name: string;
  mime_type: string;
  size_bytes: number;
}

/** A curriculum item. Absent entirely for personalized courses. */
export interface StudentPageMaterial {
  id: number;
  sort_order: number;
  title: string;
  description: string;
  files: StudentPageMaterialFile[];
}

export interface StudentPageFeedback {
  rating: number;
  comment: string;
}

export interface StudentPageSession {
  id: number;
  meeting_number: number;
  check_in_time: string;
  check_out_time: string;
  deducted_hours: number;
  /** The instructor's note — the student-visible side of note 8. */
  notes?: string;
  material: StudentPageMaterial | null;
  material_note: string;
  /** Non-null once the student has rated this session; the form hides. */
  feedback: StudentPageFeedback | null;
}

export interface StudentPageNextLesson {
  scheduled_date: string;
  start_time: string;
  end_time: string;
  /** What will be taught, known BEFORE the lesson so it can be pre-read. */
  material: StudentPageMaterial | null;
  material_note: string;
}

export interface StudentPageActiveSession {
  id: number;
  meeting_number: number;
  check_in_time: string;
  source: 'instructor' | 'student';
}

export interface StudentPage {
  name: string;
  qr_code: string;
  instructor_name: string;
  remaining_quota_hours: number;
  total_quota_hours: number;
  /**
   * 'jam' or 'pertemuan'. Sent by the gateway because this page does NOT go
   * through ApiService and has no course catalogue of its own to derive it
   * from. Optional so a cached page from before this field existed still
   * renders — it falls back to hours, which is what those numbers meant.
   */
  quota_unit?: 'jam' | 'pertemuan';
  is_active: boolean;
  next_lesson: StudentPageNextLesson | null;
  sessions: StudentPageSession[];
  /** Which meeting the NEXT session will be. */
  meeting_number: number;
  /** Read-ahead list ("preread sisa") — materials past the next meeting. */
  upcoming_materials: StudentPageMaterial[];
  active_session: StudentPageActiveSession | null;
  can_start_session: boolean;
}

export interface StudentPageGated {
  name_masked: string;
  gate: 'whatsapp_last4';
}

export interface StudentLoginChoice {
  name_masked: string;
  token: string;
}

/** Exactly one match → `token`; a shared number → `students` for a chooser. */
export interface StudentLoginResult {
  token?: string;
  students?: StudentLoginChoice[];
}

export type StudentPageResponse = StudentPage | StudentPageGated;

export function isGated(r: StudentPageResponse): r is StudentPageGated {
  return (r as StudentPageGated).gate !== undefined;
}

/**
 * The student-facing page's only HTTP boundary.
 *
 * Deliberately NOT ApiService: that service falls back to bundled mock data on
 * every error, and showing a student fabricated quota numbers because the
 * gateway was down is worse than showing them an error. Nothing here may catch
 * and substitute a value — errors must reach the component.
 */
@Injectable({ providedIn: 'root' })
export class PublicStudentService {
  private http = inject(HttpClient);
  private base = `${environment.apiBaseUrl}/api/public/students`;

  load(token: string): Observable<StudentPageResponse> {
    // withCredentials so the unlock cookie is sent back on reload — it is
    // HttpOnly and path-scoped, so the page cannot read it itself.
    return this.http.get<StudentPageResponse>(`${this.base}/${token}`, { withCredentials: true });
  }

  unlock(token: string, last4: string): Observable<StudentPage> {
    return this.http.post<StudentPage>(`${this.base}/${token}/unlock`, { last4 }, { withCredentials: true });
  }

  /**
   * Resolve a student by their WhatsApp number. When exactly one student matches,
   * the server sets the signed unlock cookie and returns `{ token }`, so the
   * caller can route to /s/<token> already unlocked. When a number is shared by
   * several students it returns `{ students }` (masked name + token, no cookie)
   * for the caller to show a chooser. withCredentials so the Set-Cookie sticks.
   * No mock fallback here either — a failed login must surface as an error.
   */
  login(whatsapp: string): Observable<StudentLoginResult> {
    return this.http.post<StudentLoginResult>(
      `${environment.apiBaseUrl}/api/public/student-login`,
      { whatsapp },
      { withCredentials: true },
    );
  }

  qrUrl(token: string): string {
    return `${this.base}/${token}/qr.png`;
  }

  /**
   * Opens a session the student starts themselves (release note 2). No quota
   * moves here — check-out stays instructor-only — so the response is just the
   * refreshed page.
   */
  startSession(token: string): Observable<StudentPage> {
    return this.http.post<StudentPage>(
      `${this.base}/${token}/session/start`, {}, { withCredentials: true },
    );
  }

  /** Rates one finished session. Submit-once; a repeat returns 409. */
  submitFeedback(
    token: string, sessionId: number, rating: number, comment: string,
  ): Observable<StudentPage> {
    return this.http.post<StudentPage>(
      `${this.base}/${token}/sessions/${sessionId}/feedback`,
      { rating, comment },
      { withCredentials: true },
    );
  }

  /**
   * URL of a pre-read file. Gated server-side by the unlock cookie AND by the
   * file's material belonging to this student's course, so this is safe to put
   * straight in an href — but the link needs credentials, which a plain
   * navigation only sends same-origin. In production the SPA and the API share
   * one origin (PUBLIC_BASE_URL), which is exactly why that is required.
   */
  materialFileUrl(token: string, fileId: number): string {
    return `${this.base}/${token}/material-files/${fileId}`;
  }
}
