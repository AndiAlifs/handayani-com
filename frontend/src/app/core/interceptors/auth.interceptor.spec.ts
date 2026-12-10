import { TestBed } from '@angular/core/testing';
import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Router, provideRouter } from '@angular/router';
import { authInterceptor } from './auth.interceptor';

describe('authInterceptor', () => {
  let http: HttpClient;
  let ctrl: HttpTestingController;
  let router: Router;

  beforeEach(() => {
    localStorage.setItem('token', 'jwt-xyz');
    TestBed.configureTestingModule({
      providers: [
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
        provideRouter([]),
      ],
    });
    http = TestBed.inject(HttpClient);
    ctrl = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    spyOn(router, 'navigate').and.resolveTo(true);
  });

  afterEach(() => {
    localStorage.clear();
    ctrl.verify();
  });

  it('adds Authorization header', () => {
    http.get('/api/attendance/my-attendance/today').subscribe();
    const req = ctrl.expectOne('/api/attendance/my-attendance/today');
    expect(req.request.headers.get('Authorization')).toBe('Bearer jwt-xyz');
    req.flush({});
  });

  it('sends the request untouched when there is no token', () => {
    localStorage.removeItem('token');
    http.get('/api/courses').subscribe();
    const req = ctrl.expectOne('/api/courses');
    expect(req.request.headers.has('Authorization')).toBeFalse();
    req.flush([]);
  });

  // A staff member opening a student's link must not hand their JWT to an
  // unauthenticated endpoint.
  it('never attaches the staff token to /api/public/*', () => {
    http.post('http://localhost:8080/api/public/students/tok/unlock', { last4: '1234' }).subscribe();
    const req = ctrl.expectOne('http://localhost:8080/api/public/students/tok/unlock');
    expect(req.request.headers.has('Authorization')).toBeFalse();
    req.flush({});
  });

  it('never attaches the staff token to non-API asset requests', () => {
    http.get('/i18n/id.json').subscribe();
    const req = ctrl.expectOne('/i18n/id.json');
    expect(req.request.headers.has('Authorization')).toBeFalse();
    req.flush({});
  });

  it('on a 401 clears the token and cached user, redirects to /login and still rethrows', () => {
    localStorage.setItem('handayani_auth_user', JSON.stringify({ id: 1, role: 'manager' }));
    let status = 0;
    http.get('/api/admin/students').subscribe({ error: e => (status = e.status) });
    ctrl.expectOne('/api/admin/students').flush({ error: 'expired' }, { status: 401, statusText: 'Unauthorized' });
    expect(localStorage.getItem('token')).toBeNull();
    expect(localStorage.getItem('handayani_auth_user')).toBeNull();
    expect(router.navigate).toHaveBeenCalledWith(['/login']);
    expect(status).toBe(401);
  });

  it('passes other errors through without logging out', () => {
    let status = 0;
    http.get('/api/admin/students').subscribe({ error: e => (status = e.status) });
    ctrl.expectOne('/api/admin/students').flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
    expect(status).toBe(500);
    expect(localStorage.getItem('token')).toBe('jwt-xyz');
    expect(router.navigate).not.toHaveBeenCalled();
  });

  // The unlock endpoint answers a wrong last-4 with 401; that must reach the
  // student page as an error, not bounce the student to the staff login.
  it('does not redirect or clear the token on a public 401', () => {
    let status = 0;
    http.post('http://localhost:8080/api/public/students/tok/unlock', { last4: '0000' })
      .subscribe({ error: e => (status = e.status) });
    ctrl.expectOne('http://localhost:8080/api/public/students/tok/unlock')
      .flush({ error: 'wrong' }, { status: 401, statusText: 'Unauthorized' });
    expect(status).toBe(401);
    expect(localStorage.getItem('token')).toBe('jwt-xyz');
    expect(router.navigate).not.toHaveBeenCalled();
  });

  // Site data blocked: every localStorage call throws. The landing page's
  // catalogue reads pass through here, and they failed outright.
  describe('with storage blocked', () => {
    const blocked = () => { throw new DOMException('Access is denied', 'SecurityError'); };

    it('still sends the request, with no token', () => {
      spyOn(Storage.prototype, 'getItem').and.callFake(blocked);
      let ok = false;
      http.get('/api/courses').subscribe(() => (ok = true));
      const req = ctrl.expectOne('/api/courses');
      expect(req.request.headers.has('Authorization')).toBeFalse();
      req.flush([]);
      expect(ok).toBeTrue();
    });

    it('still redirects and rethrows on a 401', () => {
      spyOn(Storage.prototype, 'getItem').and.callFake(blocked);
      spyOn(Storage.prototype, 'removeItem').and.callFake(blocked);
      let status = 0;
      http.get('/api/attendance/history').subscribe({ error: e => (status = e.status) });
      ctrl.expectOne('/api/attendance/history').flush({}, { status: 401, statusText: 'Unauthorized' });
      expect(status).toBe(401);
      expect(router.navigate).toHaveBeenCalledWith(['/login']);
    });
  });
});
