import { TestBed } from '@angular/core/testing';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideHttpClient } from '@angular/common/http';
import { provideRouter } from '@angular/router';
import { AuthService } from './auth.service';

/**
 * Builds a structurally valid HS256-shaped JWT with the given exp.
 *
 * The fixture has to be a real three-segment token: isAuthenticated() parses
 * the payload and treats an unparseable token as expired, so a placeholder
 * like 'jwt-abc' makes a successful login look unauthenticated. The Go gateway
 * always issues a real JWT, so the placeholder was testing a shape that cannot
 * occur.
 */
function jwt(expSecondsFromNow: number, claims: Record<string, unknown> = {}): string {
  const header = btoa(JSON.stringify({ alg: 'HS256', typ: 'JWT' }));
  const payload = btoa(JSON.stringify({
    sub: 3,
    role: 'employee',
    exp: Math.floor(Date.now() / 1000) + expSecondsFromNow,
    ...claims,
  }));
  return `${header}.${payload}.signature-not-verified-client-side`;
}

describe('AuthService', () => {
  let service: AuthService;
  let http: HttpTestingController;

  beforeEach(() => {
    localStorage.clear();
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    });
    service = TestBed.inject(AuthService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    http.verify();
    localStorage.clear();
  });

  it('stores token + user on successful login', (done) => {
    const token = jwt(3600);
    service.login('karyawan1', 'karyawan1').subscribe((ok) => {
      expect(ok).toBeTrue();
      expect(localStorage.getItem('token')).toBe(token);
      expect(service.currentUser()?.role).toBe('employee');
      expect(service.isAuthenticated()).toBeTrue();
      done();
    });
    const req = http.expectOne('http://localhost:8080/api/auth/login');
    expect(req.request.body).toEqual({ username: 'karyawan1', password: 'karyawan1' });
    req.flush({
      token,
      user: { id: 3, username: 'karyawan1', full_name: 'Karyawan 1', role: 'employee', is_super_admin: false },
    });
  });

  // Pins the behaviour the old placeholder fixture was accidentally hiding.
  // Trusting a token whose payload will not parse would be a security
  // regression, so this must keep failing closed.
  it('treats a malformed token as unauthenticated', (done) => {
    service.login('karyawan1', 'karyawan1').subscribe((ok) => {
      expect(ok).toBeTrue(); // login itself succeeded and stored what it was given
      expect(service.isAuthenticated()).toBeFalse();
      done();
    });
    http.expectOne('http://localhost:8080/api/auth/login').flush({
      token: 'not-a-jwt',
      user: { id: 3, username: 'karyawan1', role: 'employee' },
    });
  });

  it('treats an expired token as unauthenticated', (done) => {
    service.login('karyawan1', 'karyawan1').subscribe(() => {
      expect(service.isAuthenticated()).toBeFalse();
      done();
    });
    http.expectOne('http://localhost:8080/api/auth/login').flush({
      token: jwt(-3600),
      user: { id: 3, username: 'karyawan1', role: 'employee' },
    });
  });

  // A token with no exp claim is deliberately treated as non-expiring rather
  // than rejected, so a gateway that omits exp does not lock everyone out.
  it('accepts a token with no exp claim', (done) => {
    const header = btoa(JSON.stringify({ alg: 'HS256', typ: 'JWT' }));
    const payload = btoa(JSON.stringify({ sub: 3, role: 'employee' }));
    service.login('karyawan1', 'karyawan1').subscribe(() => {
      expect(service.isAuthenticated()).toBeTrue();
      done();
    });
    http.expectOne('http://localhost:8080/api/auth/login').flush({
      token: `${header}.${payload}.sig`,
      user: { id: 3, username: 'karyawan1', role: 'employee' },
    });
  });

  it('returns false and stores nothing when the response has no token', (done) => {
    service.login('karyawan1', 'wrong').subscribe((ok) => {
      expect(ok).toBeFalse();
      expect(localStorage.getItem('token')).toBeNull();
      expect(service.isAuthenticated()).toBeFalse();
      done();
    });
    http.expectOne('http://localhost:8080/api/auth/login')
      .flush({ user: { id: 3, username: 'karyawan1', role: 'employee' } });
  });

  it('isManager true for manager+super admin', () => {
    (service as any)._currentUser.set({ id: 1, username: 'admin', name: 'Admin', role: 'manager', isSuperAdmin: true });
    expect(service.isManager()).toBeTrue();
    expect(service.isSuperAdmin()).toBeTrue();
  });
});
