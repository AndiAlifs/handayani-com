import { Injectable, signal } from '@angular/core';

/**
 * Light or dark, remembered in localStorage.
 *
 * Every storage call is guarded, as LanguageService's are. A browser with
 * site data blocked throws on any localStorage access, and this service is
 * created by the landing page's hero and navbar: unguarded, that throw took
 * the whole public page down for those visitors. Without storage the theme
 * still toggles; it is just not remembered.
 */
@Injectable({
  providedIn: 'root'
})
export class ThemeService {
  private readonly THEME_KEY = 'user_theme';
  public isDarkMode = signal<boolean>(false);

  constructor() {
    this.initTheme();
  }

  private initTheme() {
    this.apply(this.stored() === 'dark');
  }

  public toggleTheme() {
    this.isDarkMode.update(dark => !dark);
    this.apply(this.isDarkMode());
    this.persist(this.isDarkMode() ? 'dark' : 'light');
  }

  private apply(dark: boolean): void {
    this.isDarkMode.set(dark);
    document.documentElement.classList.toggle('dark', dark);
  }

  private stored(): string | null {
    try {
      return localStorage.getItem(this.THEME_KEY);
    } catch {
      return null;
    }
  }

  private persist(theme: 'dark' | 'light'): void {
    try {
      localStorage.setItem(this.THEME_KEY, theme);
    } catch {
      // Storage blocked: the choice lasts for this page only.
    }
  }
}
