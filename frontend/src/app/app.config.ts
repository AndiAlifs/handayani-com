import { ApplicationConfig, provideZoneChangeDetection } from '@angular/core';
import { provideRouter } from '@angular/router';
import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { DATE_PIPE_DEFAULT_OPTIONS } from '@angular/common';
import { BUSINESS_UTC_OFFSET } from './core/utils/business-time';
import { provideTranslateLoader, provideTranslateService } from '@ngx-translate/core';
import { BundledTranslateLoader } from './core/i18n/bundled-translate.loader';
import { authInterceptor } from './core/interceptors/auth.interceptor';

import { routes } from './app.routes';

export const appConfig: ApplicationConfig = {
  providers: [
    provideZoneChangeDetection({ eventCoalescing: true }),
    provideRouter(routes),
    provideHttpClient(withInterceptors([authInterceptor])),
    // Every `| date` in WITA, the school's zone, not the viewer's browser's.
    { provide: DATE_PIPE_DEFAULT_OPTIONS, useValue: { timezone: BUSINESS_UTC_OFFSET } },
    provideTranslateService({
      fallbackLang: 'id',
      loader: provideTranslateLoader(BundledTranslateLoader)
    })
  ]
};
