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

  const token = localStorage.getItem('token');
  const authReq = token
    ? req.clone({ setHeaders: { Authorization: `Bearer ${token}` } })
    : req;
  return next(authReq).pipe(
    catchError((err) => {
      if (err.status === 401) {
        // Clear the cached profile too, not only the token: AuthService reads
        // it back on the next page load and would otherwise restore a
        // signed-out user's name and role into the UI.
        localStorage.removeItem('token');
        localStorage.removeItem('handayani_auth_user');
        router.navigate(['/login']);
      }
      return throwError(() => err);
    }),
  );
};
