import { TestBed } from '@angular/core/testing';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideHttpClient } from '@angular/common/http';
import { Router, provideRouter } from '@angular/router';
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

  // Real JWTs are base64url: '-'/'_' and no padding. A payload whose encoding
  // contains those must still parse, or a fresh token reads as expired.
  it('accepts a base64url-encoded payload with - or _ and no padding', (done) => {
    const toB64Url = (o: unknown) =>
      btoa(JSON.stringify(o)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    const header = toB64Url({ alg: 'HS256', typ: 'JWT' });
    const payload = toB64Url({ sub: 3, role: 'employee', note: '???>>>~~~', exp: Math.floor(Date.now() / 1000) + 3600 });
    expect(/[-_]/.test(payload)).withContext('fixture must exercise base64url characters').toBeTrue();
    service.login('karyawan1', 'karyawan1').subscribe(() => {
      expect(service.isAuthenticated()).toBeTrue();
      done();
    });
    http.expectOne('http://localhost:8080/api/auth/login').flush({
      token: `${header}.${payload}.sig`,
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

describe('AuthService (session restore, roles, logout)', () => {
  let http: HttpTestingController;
  let router: Router;

  function make(): AuthService {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    });
    http = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    spyOn(router, 'navigate').and.resolveTo(true);
    return TestBed.inject(AuthService);
  }

  const asUser = (s: AuthService, role: 'employee' | 'manager' | 'instructor', isSuperAdmin = false) =>
    (s as any)._currentUser.set({ id: 1, username: 'u', name: 'U', role, isSuperAdmin });

  beforeEach(() => localStorage.clear());
  afterEach(() => {
    http?.verify();
    localStorage.clear();
  });

  it('restores the stored user on construction', () => {
    localStorage.setItem('handayani_auth_user', JSON.stringify({ id: 9, username: 'mgr', name: 'Mgr', role: 'manager', isSuperAdmin: false }));
    localStorage.setItem('token', jwt(3600));
    const s = make();
    expect(s.currentUser()?.username).toBe('mgr');
    expect(s.isAuthenticated()).toBeTrue();
  });

  it('drops a corrupt stored user instead of crashing', () => {
    localStorage.setItem('handayani_auth_user', '{not json');
    const s = make();
    expect(s.currentUser()).toBeNull();
    expect(localStorage.getItem('handayani_auth_user')).toBeNull();
  });

  it('is not authenticated with a token but no user', () => {
    localStorage.setItem('token', jwt(3600));
    const s = make();
    expect(s.isAuthenticated()).toBeFalse();
    expect(s.token()).toBe(localStorage.getItem('token'));
  });

  it('accepts a flat login response and fills defaults', (done) => {
    const s = make();
    const token = jwt(3600);
    s.login('pegawai', 'pw').subscribe(ok => {
      expect(ok).toBeTrue();
      const u = s.currentUser()!;
      expect(u).toEqual({ id: 4, username: 'pegawai', name: 'pegawai', role: 'employee', isSuperAdmin: false, officeId: null });
      expect(JSON.parse(localStorage.getItem('handayani_auth_user')!)).toEqual(u);
      done();
    });
    http.expectOne('http://localhost:8080/api/auth/login').flush({ token, id: 4, username: 'pegawai' });
  });

  it('keeps full_name, super-admin flag and office id from a nested response', (done) => {
    const s = make();
    s.login('boss', 'pw').subscribe(() => {
      expect(s.currentUser()).toEqual({ id: 1, username: 'boss', name: 'Big Boss', role: 'manager', isSuperAdmin: true, officeId: 2 });
      expect(s.isSuperAdmin()).toBeTrue();
      done();
    });
    http.expectOne('http://localhost:8080/api/auth/login').flush({
      token: jwt(3600),
      user: { id: 1, username: 'boss', full_name: 'Big Boss', role: 'manager', is_super_admin: true, office_id: 2 },
    });
  });

  it('reports false when the login request fails', (done) => {
    const s = make();
    s.login('x', 'y').subscribe(ok => {
      expect(ok).toBeFalse();
      expect(s.currentUser()).toBeNull();
      done();
    });
    http.expectOne('http://localhost:8080/api/auth/login').flush({ error: 'bad' }, { status: 401, statusText: 'Unauthorized' });
  });

  it('passes a lockout or a server failure on as an error, not as a wrong password', () => {
    const s = make();
    for (const status of [429, 500, 0]) {
      let ok: boolean | undefined;
      let err: any;
      s.login('x', 'y').subscribe({ next: v => (ok = v), error: e => (err = e) });
      http.expectOne('http://localhost:8080/api/auth/login')
        .flush({ error: 'Terlalu banyak' }, { status, statusText: 'x' });
      expect(ok).toBeUndefined();
      expect(err?.status).toBe(status);
      expect(s.currentUser()).toBeNull();
    }
  });

  it('logout clears the session and goes to /login', () => {
    localStorage.setItem('token', jwt(3600));
    localStorage.setItem('handayani_auth_user', JSON.stringify({ id: 1, username: 'u', name: 'U', role: 'employee', isSuperAdmin: false }));
    const s = make();
    s.logout();
    expect(s.currentUser()).toBeNull();
    expect(localStorage.getItem('token')).toBeNull();
    expect(localStorage.getItem('handayani_auth_user')).toBeNull();
    expect(router.navigate).toHaveBeenCalledWith(['/login']);
  });

  it('starts each role on a dashboard screen it can open', () => {
    const s = make();
    expect(s.homeRoute()).toBe('/dashboard/absensi'); // nobody signed in
    asUser(s, 'manager', false);
    expect(s.homeRoute()).toBe('/dashboard');
    asUser(s, 'instructor');
    expect(s.homeRoute()).toBe('/dashboard');
    asUser(s, 'employee');
    expect(s.homeRoute()).toBe('/dashboard/absensi');
    // A role the overview's guard refuses must never be sent back there.
    asUser(s, 'admin' as 'employee'); // cast: not a role the type allows
    expect(s.homeRoute()).toBe('/dashboard/absensi');
  });

  it('answers role questions for each role', () => {
    const s = make();
    expect(s.hasRole(['manager'])).toBeFalse(); // nobody signed in
    expect(s.isManager()).toBeFalse();
    expect(s.isSuperAdmin()).toBeFalse();

    asUser(s, 'instructor');
    expect(s.isInstructor()).toBeTrue();
    expect(s.isManager()).toBeFalse();
    expect(s.isAdmin()).toBeFalse();
    expect(s.hasRole(['manager', 'instructor'])).toBeTrue();
    expect(s.hasRole(['manager'])).toBeFalse();

    asUser(s, 'manager', false);
    expect(s.isAdmin()).toBeTrue();
    expect(s.isSuperAdmin()).toBeFalse();

    // The flag alone is not enough: only a manager can be a super admin.
    asUser(s, 'employee', true);
    expect(s.isSuperAdmin()).toBeFalse();
  });
});
