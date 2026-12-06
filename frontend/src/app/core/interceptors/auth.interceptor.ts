import { HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, throwError } from 'rxjs';

export const authInterceptor: HttpInterceptorFn = (req, next) => {
  const router = inject(Router);

  // The public student page is exempt entirely, for two reasons: a staff member
  // opening a student's link must not send their JWT to an unauthenticated
  // endpoint, and the unlock endpoint answers a wrong last-4 with 401 — which
  // the handler below would turn into a redirect to the staff login page.
  if (req.url.includes('/api/public/')) {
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
