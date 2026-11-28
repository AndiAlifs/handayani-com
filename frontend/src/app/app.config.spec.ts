import { TestBed } from '@angular/core/testing';
import { HttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Router } from '@angular/router';
import { TranslateLoader } from '@ngx-translate/core';
import { appConfig } from './app.config';
import { routes } from './app.routes';

describe('appConfig', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    localStorage.setItem('token', 'jwt-cfg');
    TestBed.configureTestingModule({
      // provideHttpClientTesting replaces only the backend, so the real
      // interceptor chain and translate loader run, but nothing is sent.
      providers: [...appConfig.providers, provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    http.verify();
    localStorage.removeItem('token');
  });

  it('registers the application routes', () => {
    expect(TestBed.inject(Router).config).toEqual(routes);
  });

  it('loads translations from /i18n/<lang>.json', () => {
    let got: unknown;
    TestBed.inject(TranslateLoader).getTranslation('en').subscribe(t => (got = t));
    http.expectOne('/i18n/en.json').flush({ HELLO: 'Hello' });
    expect(got).toEqual({ HELLO: 'Hello' });
  });

  it('wires authInterceptor into HttpClient', () => {
    TestBed.inject(HttpClient).get('/api/health').subscribe();
    const req = http.expectOne('/api/health');
    expect(req.request.headers.get('Authorization')).toBe('Bearer jwt-cfg');
    req.flush({ status: 'ok' });
  });
});
