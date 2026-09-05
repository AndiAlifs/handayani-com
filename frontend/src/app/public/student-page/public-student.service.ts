import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Observable } from 'rxjs';
import { environment } from '../../../environments/environment';

export interface StudentPageSession {
  check_in_time: string;
  check_out_time: string;
  deducted_hours: number;
  notes?: string;
}

export interface StudentPageNextLesson {
  scheduled_date: string;
  start_time: string;
  end_time: string;
}

export interface StudentPage {
  name: string;
  qr_code: string;
  instructor_name: string;
  remaining_quota_hours: number;
  total_quota_hours: number;
  is_active: boolean;
  next_lesson: StudentPageNextLesson | null;
  sessions: StudentPageSession[];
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
}
