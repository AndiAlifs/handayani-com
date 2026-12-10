import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { Subject, throwError } from 'rxjs';
import { LoginComponent } from './login.component';
import { AuthService } from '../../core/services/auth.service';
import { ThemeService } from '../../core/services/theme.service';

describe('LoginComponent', () => {
  let auth: jasmine.SpyObj<AuthService>;
  let router: Router;
  let fixture: ComponentFixture<LoginComponent>;
  let cmp: LoginComponent;

  function create(alreadySignedIn = false, home = '/dashboard') {
    auth = jasmine.createSpyObj<AuthService>('AuthService', ['isAuthenticated', 'login', 'homeRoute']);
    auth.homeRoute.and.returnValue(home);
    auth.isAuthenticated.and.returnValue(alreadySignedIn);
    TestBed.configureTestingModule({
      imports: [LoginComponent],
      providers: [provideRouter([]), { provide: AuthService, useValue: auth }],
    });
    router = TestBed.inject(Router);
    spyOn(router, 'navigate').and.resolveTo(true);
    fixture = TestBed.createComponent(LoginComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  }

  const el = (): HTMLElement => fixture.nativeElement;

  it('sends an already signed-in user straight to the dashboard', () => {
    create(true);
    expect(router.navigate).toHaveBeenCalledWith(['/dashboard']);
  });

  it("sends an employee to their own home screen, not the overview", () => {
    create(true, '/dashboard/absensi');
    expect(router.navigate).toHaveBeenCalledWith(['/dashboard/absensi']);
  });

  it('stays on the form for a signed-out visitor', () => {
    create(false);
    expect(router.navigate).not.toHaveBeenCalled();
    expect(el().querySelector('#login-form')).not.toBeNull();
  });

  it('refuses empty fields without calling the gateway', () => {
    create();
    cmp.username = 'admin';
    cmp.password = '';
    cmp.onLogin();
    fixture.detectChanges();
    expect(auth.login).not.toHaveBeenCalled();
    expect(cmp.errorMessage()).toBe('Isi nama pengguna dan kata sandi Anda.');
    expect(el().textContent).toContain('Isi nama pengguna dan kata sandi');

    cmp.username = '';
    cmp.password = 'x';
    cmp.onLogin();
    expect(auth.login).not.toHaveBeenCalled();
  });

  it('logs in and goes to the dashboard', () => {
    create();
    const result = new Subject<boolean>();
    auth.login.and.returnValue(result);
    cmp.username = 'manager1';
    cmp.password = 'secret';
    cmp.errorMessage.set('old');
    cmp.onLogin();
    expect(auth.login).toHaveBeenCalledWith('manager1', 'secret');
    expect(cmp.isLoading()).toBeTrue();
    expect(cmp.errorMessage()).toBe('');
    result.next(true);
    expect(cmp.isLoading()).toBeFalse();
    expect(router.navigate).toHaveBeenCalledWith(['/dashboard']);
  });

  it('explains a rejected login and stays put', () => {
    create();
    const result = new Subject<boolean>();
    auth.login.and.returnValue(result);
    cmp.username = 'manager1';
    cmp.password = 'wrong';
    cmp.onLogin();
    result.next(false);
    fixture.detectChanges();
    expect(cmp.isLoading()).toBeFalse();
    expect(cmp.errorMessage()).toBe('Nama pengguna atau kata sandi tidak cocok. Periksa keduanya, lalu coba lagi.');
    expect(router.navigate).not.toHaveBeenCalled();
  });

  it('tells a locked-out user to wait, and an unreachable server apart from a wrong password', () => {
    create();
    cmp.username = 'manager1';
    cmp.password = 'secret';
    auth.login.and.returnValue(throwError(() => ({ status: 429, error: { error: 'Terlalu banyak percobaan masuk. Coba lagi dalam 15 menit.' } })));
    cmp.onLogin();
    expect(cmp.isLoading()).toBeFalse();
    expect(cmp.errorMessage()).toBe('Terlalu banyak percobaan masuk. Coba lagi dalam 15 menit.');

    auth.login.and.returnValue(throwError(() => ({ status: 0 })));
    cmp.onLogin();
    expect(cmp.errorMessage()).toContain('Tidak dapat terhubung ke server');
    expect(router.navigate).not.toHaveBeenCalled();
  });

  it('shows and hides the password', () => {
    create();
    const toggle = el().querySelector<HTMLButtonElement>('.input-toggle')!;
    toggle.click();
    expect(cmp.showPassword()).toBeTrue();
    toggle.click();
    expect(cmp.showPassword()).toBeFalse();
  });
  it('the theme button switches light and dark through ThemeService', () => {
    create();
    const theme = TestBed.inject(ThemeService);
    spyOn(theme, 'toggleTheme');
    el().querySelector<HTMLButtonElement>('#login-theme-toggle')!.click();
    expect(theme.toggleTheme).toHaveBeenCalledTimes(1);
  });

  it('links back to the site and to the student area', () => {
    create();
    const hrefs = Array.from(el().querySelectorAll('.form-links a')).map(a => a.getAttribute('href'));
    expect(hrefs).toEqual(['/', '/murid']);
  });

  it('shows no emoji in the feature list', () => {
    create();
    const text = el().querySelector('.brand-features')!.textContent!;
    expect(/\p{Extended_Pictographic}/u.test(text)).toBeFalse();
    expect(el().querySelectorAll('.brand-features svg').length).toBe(4);
  });
  it('keeps the global focus ring on the submit button (a navy ring vanished on the dark card)', () => {
    create();
    const overrides: string[] = [];
    for (const sheet of Array.from(document.styleSheets)) {
      for (const r of Array.from(sheet.cssRules)) {
        if (r instanceof CSSStyleRule && /btn-login[^,\s]*:focus-visible/.test(r.selectorText)) overrides.push(r.cssText);
      }
    }
    expect(overrides).toEqual([]);
  });
});
