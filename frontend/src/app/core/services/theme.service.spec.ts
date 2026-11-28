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
});
