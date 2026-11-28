import { TestBed } from '@angular/core/testing';
import { TranslateModule, TranslateLoader, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { LanguageService } from './language.service';

class FakeLoader implements TranslateLoader {
  getTranslation(_lang: string) { return of({}); }
}

const STORAGE_KEY = 'handayani.lang';

describe('LanguageService', () => {
  let service: LanguageService;
  let translate: TranslateService;

  beforeEach(() => {
    localStorage.removeItem(STORAGE_KEY);
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
    });
    service = TestBed.inject(LanguageService);
    translate = TestBed.inject(TranslateService);
  });

  afterEach(() => localStorage.removeItem(STORAGE_KEY));

  it('defaults to Indonesian with nothing stored', () => {
    service.init();
    expect(translate.currentLang).toBe('id');
  });

  // The bug this service exists for: AppComponent used to call use('id')
  // unconditionally on every boot, so choosing English lasted until the next
  // reload.
  it('restores the stored choice on init', () => {
    localStorage.setItem(STORAGE_KEY, 'en');
    service.init();
    expect(translate.currentLang).toBe('en');
    expect(service.current()).toBe('en');
  });

  it('persists a change so the next boot restores it', () => {
    service.init();
    service.use('en');
    expect(localStorage.getItem(STORAGE_KEY)).toBe('en');
  });

  // A stored value from a language that has since been removed, or a hand-
  // edited one, must not leave the app with no translations at all.
  it('falls back to the default for an unsupported language', () => {
    service.init();
    service.use('fr');
    expect(translate.currentLang).toBe('id');
    expect(service.current()).toBe('id');
  });

  it('ignores an unsupported stored value', () => {
    localStorage.setItem(STORAGE_KEY, 'de');
    service.init();
    expect(translate.currentLang).toBe('id');
  });

  // Screen readers and the browser's own translation prompt read this.
  it('keeps the document language in step', () => {
    service.init();
    service.use('en');
    expect(document.documentElement.lang).toBe('en');
  });

  // localStorage throws outright in some contexts (blocked site data,
  // embedded webviews); the page must still come up in a language.
  it('boots in the default language when storage cannot be read', () => {
    spyOn(Storage.prototype, 'getItem').and.throwError('SecurityError');
    service.init();
    expect(translate.currentLang).toBe('id');
    expect(service.current()).toBe('id');
  });

  it('still switches language when the choice cannot be saved', () => {
    spyOn(Storage.prototype, 'setItem').and.throwError('QuotaExceededError');
    service.init();
    expect(() => service.use('en')).not.toThrow();
    expect(translate.currentLang).toBe('en');
    expect(service.current()).toBe('en');
  });
});
