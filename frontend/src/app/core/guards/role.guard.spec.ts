import { TestBed } from '@angular/core/testing';
import { ActivatedRouteSnapshot, Router, RouterStateSnapshot, provideRouter } from '@angular/router';
import { roleGuard } from './role.guard';
import { AuthService } from '../services/auth.service';

describe('roleGuard', () => {
  let auth: jasmine.SpyObj<AuthService>;
  let router: Router;

  const run = (data: Record<string, unknown> | undefined) => TestBed.runInInjectionContext(
    () => roleGuard({ data } as unknown as ActivatedRouteSnapshot, {} as RouterStateSnapshot));

  beforeEach(() => {
    auth = jasmine.createSpyObj<AuthService>('AuthService', ['isAuthenticated', 'hasRole']);
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: AuthService, useValue: auth }],
    });
    router = TestBed.inject(Router);
    spyOn(router, 'navigate').and.resolveTo(true);
  });

  it('sends a signed-out visitor to /login before looking at roles', () => {
    auth.isAuthenticated.and.returnValue(false);
    expect(run({ roles: ['manager'] })).toBeFalse();
    expect(router.navigate).toHaveBeenCalledWith(['/login']);
    expect(auth.hasRole).not.toHaveBeenCalled();
  });

  it('admits a user whose role is listed', () => {
    auth.isAuthenticated.and.returnValue(true);
    auth.hasRole.and.returnValue(true);
    expect(run({ roles: ['manager', 'instructor'] })).toBeTrue();
    expect(auth.hasRole).toHaveBeenCalledWith(['manager', 'instructor']);
    expect(router.navigate).not.toHaveBeenCalled();
  });

  it('bounces a user whose role is not listed to the dashboard home', () => {
    auth.isAuthenticated.and.returnValue(true);
    auth.hasRole.and.returnValue(false);
    expect(run({ roles: ['manager'] })).toBeFalse();
    expect(router.navigate).toHaveBeenCalledWith(['/dashboard']);
  });

  it('admits any signed-in user when the route lists no roles', () => {
    auth.isAuthenticated.and.returnValue(true);
    expect(run({})).toBeTrue();
    expect(run(undefined)).toBeTrue();
    expect(auth.hasRole).not.toHaveBeenCalled();
  });
});
