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
        localStorage.removeItem('token');
        router.navigate(['/login']);
      }
      return throwError(() => err);
    }),
  );
};
