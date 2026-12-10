import { TranslateLoader, TranslationObject } from '@ngx-translate/core';
import { Observable, of } from 'rxjs';
import id from '../../../../public/i18n/id.json';
import en from '../../../../public/i18n/en.json';

const TRANSLATIONS: Record<string, TranslationObject> = {
  id: id as TranslationObject,
  en: en as TranslationObject,
};

/**
 * Serves translations compiled directly into Angular's content-hashed bundle.
 *
 * Loading `/i18n/*.json` over HTTP at runtime allowed browsers, proxies, and
 * rolling pods to pair a newly deployed hashed JS bundle with a stale cached
 * translation JSON — causing both unresolved raw keys and literal HTML markup
 * from older translation strings. Bundling the JSON files guarantees atomic
 * versioning with the templates that reference them and eliminates first-paint
 * key flicker.
 */
export class BundledTranslateLoader implements TranslateLoader {
  getTranslation(lang: string): Observable<TranslationObject> {
    return of(TRANSLATIONS[lang] ?? TRANSLATIONS['id']);
  }
}
