import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { LandingPageComponent } from './landing-page.component';
import { LandingCatalogService } from './landing-catalog.service';
import { MOCK_COURSES, MOCK_MECHANISMS } from '../core/services/mock-data';
import { environment } from '../../environments/environment';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

const BASE = environment.apiBaseUrl;

describe('LandingPageComponent', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    // The embed scripts would otherwise be fetched from instagram.com.
    const realAppend = document.body.appendChild.bind(document.body);
    spyOn(document.body, 'appendChild').and.callFake(<T extends Node>(n: T): T =>
      n instanceof HTMLScriptElement ? n : realAppend(n));
    TestBed.configureTestingModule({
      imports: [LandingPageComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  // The page must still render with the gateway down: every content read
  // falls back to the bundled sample.
  it('renders every section from the bundled sample when the gateway is down', () => {
    const fixture = TestBed.createComponent(LandingPageComponent);
    fixture.detectChanges();

    const down = { status: 0, statusText: 'Unknown Error' };
    http.expectOne(`${BASE}/api/course-categories`).flush(null, down);
    http.expectOne(`${BASE}/api/courses`).flush(null, down);
    http.expectOne(`${BASE}/api/mechanisms`).flush(null, down);
    http.expectOne(`${BASE}/api/instructors/schedule/public`).flush(null, down);
    fixture.detectChanges();

    const el: HTMLElement = fixture.nativeElement;
    for (const sel of ['app-hero-section', 'app-course-pricing', 'app-sim-mechanism', 'app-instructor-schedule',
      'app-video-testimonial', 'app-instagram-feed', 'app-cta-footer', 'app-chat-bot']) {
      expect(el.querySelector(sel)).withContext(sel).not.toBeNull();
    }
    expect(el.textContent).toContain(MOCK_COURSES[0].specifics);
    expect(el.textContent).toContain(MOCK_MECHANISMS[0].requirementName);

    // One catalogue instance for the page, marked as the sample.
    const catalog = fixture.debugElement.injector.get(LandingCatalogService);
    expect(catalog.coursesLive()).toBeFalse();
    expect(catalog.courses()).toEqual(MOCK_COURSES);
  });
});
