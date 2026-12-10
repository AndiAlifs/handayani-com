import { Injectable, signal, inject } from '@angular/core';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Router } from '@angular/router';
import { Observable, of, throwError } from 'rxjs';
import { map, catchError } from 'rxjs/operators';
import { environment } from '../../../environments/environment';

export type UserRole = 'employee' | 'instructor' | 'manager';

export interface AuthUser {
  id: number;
  username: string;
  name: string;
  role: UserRole;
  isSuperAdmin: boolean;
  officeId?: number | null;
}

@Injectable({ providedIn: 'root' })
export class AuthService {
  private http = inject(HttpClient);
  private router = inject(Router);
  private readonly USER_KEY = 'handayani_auth_user';
  private readonly TOKEN_KEY = 'token';
  private readonly _currentUser = signal<AuthUser | null>(null);
  readonly currentUser = this._currentUser.asReadonly();

  constructor() {
    const stored = this.readStorage(this.USER_KEY);
    if (stored) {
      try { this._currentUser.set(JSON.parse(stored)); }
      catch { this.removeStorage(this.USER_KEY); }
    }
  }

  /**
   * Emits true on success and false for rejected credentials (a 401, or a
   * response without a token). Any other HTTP failure is passed on as an
   * error: the gateway's 429 lockout and an unreachable server used to read
   * as "wrong password", so a locked-out user kept retrying.
   */
  login(username: string, password: string): Observable<boolean> {
    return this.http.post<any>(`${environment.apiBaseUrl}/api/auth/login`, { username, password }).pipe(
      map((res) => {
        // Support both nested { user: {...} } and flat { id, username, full_name, role, ... }
        const u = res.user ?? res;
        const user: AuthUser = {
          id: u.id,
          username: u.username,
          name: u.full_name ?? u.username,
          role: (u.role ?? 'employee') as UserRole,
          isSuperAdmin: !!u.is_super_admin,
          officeId: u.office_id ?? null,
        };
        if (!res.token) throw new Error('missing token');
        this.writeStorage(this.TOKEN_KEY, res.token);
        this.writeStorage(this.USER_KEY, JSON.stringify(user));
        this._currentUser.set(user);
        return true;
      }),
      catchError(err =>
        err instanceof HttpErrorResponse && err.status !== 401 ? throwError(() => err) : of(false)),
    );
  }

  logout(): void {
    this._currentUser.set(null);
    this.removeStorage(this.TOKEN_KEY);
    this.removeStorage(this.USER_KEY);
    this.router.navigate(['/login']);
  }

  token(): string | null { return this.readStorage(this.TOKEN_KEY); }
  isAuthenticated(): boolean {
    const token = this.token();
    if (!token || this.currentUser() === null) return false;
    return !this.isTokenExpired(token);
  }

  /** True if the JWT is malformed or its exp claim is in the past. */
  private isTokenExpired(token: string): boolean {
    try {
      // JWT segments are base64url (RFC 7515): '-' and '_' instead of '+' and
      // '/', and unpadded. atob() only reads standard base64, so a payload
      // containing either character threw and a fresh token read as expired.
      const b64 = (token.split('.')[1] ?? '').replace(/-/g, '+').replace(/_/g, '/');
      const payload = JSON.parse(atob(b64.padEnd(Math.ceil(b64.length / 4) * 4, '=')));
      if (typeof payload.exp !== 'number') return false; // no exp → treat as non-expiring
      return payload.exp * 1000 <= Date.now();
    } catch {
      return true; // malformed token → treat as expired
    }
  }
  isManager(): boolean { return this.currentUser()?.role === 'manager'; }
  isInstructor(): boolean { return this.currentUser()?.role === 'instructor'; }
  isSuperAdmin(): boolean { return this.isManager() && !!this.currentUser()?.isSuperAdmin; }
  /** @deprecated Use isManager() instead. Kept for template compatibility. */
  isAdmin(): boolean { return this.isManager(); }
  /**
   * The first dashboard screen for the signed-in role. Overview is a manager /
   * instructor screen, absent from an employee's sidebar, so everyone else
   * starts on their own attendance, which every signed-in role may open.
   *
   * Allow-listed, not "employee goes elsewhere": the overview's roleGuard
   * bounces to this route, so any role it refuses (an older build cached
   * 'admin') must never be sent back to '/dashboard', or the guard loops.
   */
  homeRoute(): string {
    const role = this.currentUser()?.role;
    return role === 'manager' || role === 'instructor' ? '/dashboard' : '/dashboard/absensi';
  }

  hasRole(roles: UserRole[]): boolean {
    const r = this.currentUser()?.role;
    return !!r && roles.includes(r);
  }

  private readStorage(key: string): string | null {
    try { return localStorage.getItem(key); }
    catch { return null; }
  }

  private writeStorage(key: string, value: string): void {
    try { localStorage.setItem(key, value); }
    catch { /* Blocked storage: keep session in memory for this visit. */ }
  }

  private removeStorage(key: string): void {
    try { localStorage.removeItem(key); }
    catch { /* Nothing could have been stored either. */ }
  }
}
