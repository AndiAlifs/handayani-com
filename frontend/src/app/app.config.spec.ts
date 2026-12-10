import { DATE_PIPE_DEFAULT_OPTIONS } from '@angular/common';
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

  it('loads bundled translations synchronously without an HTTP fetch', () => {
    let en: Record<string, unknown> | undefined;
    let fallback: Record<string, unknown> | undefined;
    const loader = TestBed.inject(TranslateLoader);
    loader.getTranslation('en').subscribe(t => (en = t as Record<string, unknown>));
    loader.getTranslation('fr').subscribe(t => (fallback = t as Record<string, unknown>));
    expect(en?.['NAVBAR']).toBeDefined();
    expect((en?.['NAVBAR'] as Record<string, string>)['PRICES']).toBe('Prices');
    expect((fallback?.['NAVBAR'] as Record<string, string>)['PRICES']).toBe('Harga');
  });

  it('formats every | date in WITA, not the browser zone', () => {
    expect(TestBed.inject(DATE_PIPE_DEFAULT_OPTIONS)).toEqual(jasmine.objectContaining({ timezone: '+0800' }));
  });

  it('wires authInterceptor into HttpClient', () => {
    TestBed.inject(HttpClient).get('/api/health').subscribe();
    const req = http.expectOne('/api/health');
    expect(req.request.headers.get('Authorization')).toBe('Bearer jwt-cfg');
    req.flush({ status: 'ok' });
  });
});
