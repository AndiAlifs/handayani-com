import { TestBed } from '@angular/core/testing';
import { ThemeService } from './theme.service';

describe('ThemeService', () => {
  const KEY = 'user_theme';
  const root = document.documentElement;

  beforeEach(() => {
    localStorage.removeItem(KEY);
    root.classList.remove('dark');
    TestBed.configureTestingModule({});
  });

  afterEach(() => {
    localStorage.removeItem(KEY);
    root.classList.remove('dark');
  });

  it('starts light with nothing stored', () => {
    root.classList.add('dark'); // a stale class must be removed
    const s = TestBed.inject(ThemeService);
    expect(s.isDarkMode()).toBeFalse();
    expect(root.classList.contains('dark')).toBeFalse();
  });

  it('restores a stored dark preference', () => {
    localStorage.setItem(KEY, 'dark');
    const s = TestBed.inject(ThemeService);
    expect(s.isDarkMode()).toBeTrue();
    expect(root.classList.contains('dark')).toBeTrue();
  });

  it('treats a stored light preference as light', () => {
    localStorage.setItem(KEY, 'light');
    expect(TestBed.inject(ThemeService).isDarkMode()).toBeFalse();
  });

  it('toggles both ways and persists each choice', () => {
    const s = TestBed.inject(ThemeService);
    s.toggleTheme();
    expect(s.isDarkMode()).toBeTrue();
    expect(root.classList.contains('dark')).toBeTrue();
    expect(localStorage.getItem(KEY)).toBe('dark');

    s.toggleTheme();
    expect(s.isDarkMode()).toBeFalse();
    expect(root.classList.contains('dark')).toBeFalse();
    expect(localStorage.getItem(KEY)).toBe('light');
  });

  // Site data blocked: every localStorage call throws. The service is created
  // by the landing page's hero and navbar, so a throw here took the public
  // page down.
  it('works, unremembered, when storage is blocked', () => {
    const blocked = () => { throw new DOMException('Access is denied', 'SecurityError'); };
    spyOn(Storage.prototype, 'getItem').and.callFake(blocked);
    spyOn(Storage.prototype, 'setItem').and.callFake(blocked);

    let s!: ThemeService;
    expect(() => (s = TestBed.inject(ThemeService))).not.toThrow();
    expect(s.isDarkMode()).toBeFalse();
    expect(() => s.toggleTheme()).not.toThrow();
    expect(s.isDarkMode()).toBeTrue();
    expect(root.classList.contains('dark')).toBeTrue();
  });
});
