import { HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, throwError } from 'rxjs';

export const authInterceptor: HttpInterceptorFn = (req, next) => {
  const router = inject(Router);

  // Only attach staff JWTs to authenticated /api/ calls. Static assets (such
  // as /i18n/*.json) and the public student page must never receive a staff
  // token, and a wrong last-4 (401) on /api/public/ must reach the student
  // page rather than redirecting to the staff login.
  if (!req.url.includes('/api/') || req.url.includes('/api/public/')) {
    return next(req);
  }

  // Guarded: a browser with site data blocked throws on any localStorage
  // access. Unguarded, every request through here failed for those visitors,
  // the landing page's catalogue reads included, so they saw the bundled
  // sample instead of the real courses. With no storage there is no token.
  let token: string | null = null;
  try {
    token = localStorage.getItem('token');
  } catch {
    token = null;
  }
  const authReq = token
    ? req.clone({ setHeaders: { Authorization: `Bearer ${token}` } })
    : req;
  return next(authReq).pipe(
    catchError((err) => {
      if (err.status === 401) {
        // Clear the cached profile too, not only the token: AuthService reads
        // it back on the next page load and would otherwise restore a
        // signed-out user's name and role into the UI.
        try {
          localStorage.removeItem('token');
          localStorage.removeItem('handayani_auth_user');
        } catch {
          // Nothing could have been stored either.
        }
        router.navigate(['/login']);
      }
      return throwError(() => err);
    }),
  );
};
