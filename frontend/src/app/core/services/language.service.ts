import { Injectable, inject, signal } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

export const SUPPORTED_LANGS = ['id', 'en'] as const;
export type AppLang = (typeof SUPPORTED_LANGS)[number];

const STORAGE_KEY = 'handayani.lang';
const DEFAULT_LANG: AppLang = 'id';

/**
 * Owns the active language and makes the choice survive a reload.
 *
 * AppComponent used to call `translate.use('id')` unconditionally in its
 * constructor, so switching to English lasted exactly until the next
 * navigation that reloaded the app — which is most of why the switcher read as
 * broken. The choice is stored here instead, and applied once on boot.
 *
 * localStorage is wrapped because it throws outright in some contexts
 * (private windows with site data blocked, embedded webviews). A visitor who
 * cannot store a preference should still get a working page in the default
 * language rather than a blank one.
 */
@Injectable({ providedIn: 'root' })
export class LanguageService {
  private translate = inject(TranslateService);

  /** Mirrors the active language as a signal, for templates that react to it. */
  readonly current = signal<AppLang>(DEFAULT_LANG);

  /** Called once from AppComponent. */
  init(): void {
    this.translate.addLangs([...SUPPORTED_LANGS]);
    this.translate.setFallbackLang(DEFAULT_LANG);
    this.use(this.stored() ?? DEFAULT_LANG);
  }

  use(lang: string): void {
    const next = (SUPPORTED_LANGS as readonly string[]).includes(lang)
      ? (lang as AppLang)
      : DEFAULT_LANG;
    this.translate.use(next);
    this.current.set(next);
    this.persist(next);
    // Keeps <html lang> honest, which is what screen readers and the
    // browser's own translation prompt read.
    document.documentElement.lang = next;
  }

  private stored(): AppLang | null {
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      return (SUPPORTED_LANGS as readonly string[]).includes(raw ?? '')
        ? (raw as AppLang)
        : null;
    } catch {
      return null;
    }
  }

  private persist(lang: AppLang): void {
    try {
      localStorage.setItem(STORAGE_KEY, lang);
    } catch {
      // A preference that cannot be saved is a lost convenience, not an error
      // worth surfacing — the page still works in the chosen language for
      // this visit.
    }
  }
}
