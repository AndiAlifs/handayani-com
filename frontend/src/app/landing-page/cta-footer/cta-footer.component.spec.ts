import { TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { CtaFooterComponent } from './cta-footer.component';
import { LandingCatalogService } from '../landing-catalog.service';
import { ApiService } from '../../core/services/api.service';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

describe('CtaFooterComponent', () => {
  beforeEach(() => {
    jasmine.clock().install();
    jasmine.clock().mockDate(new Date(2031, 4, 1));
    const api = jasmine.createSpyObj<ApiService>('ApiService', ['getCourseCategories', 'getCoursesForLanding', 'getMechanisms']);
    api.getCourseCategories.and.returnValue(of([]));
    api.getCoursesForLanding.and.returnValue(of({ courses: [], live: true }));
    api.getMechanisms.and.returnValue(of([]));
    TestBed.configureTestingModule({
      imports: [CtaFooterComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [LandingCatalogService, { provide: ApiService, useValue: api }],
    });
  });

  afterEach(() => jasmine.clock().uninstall());

  it('stamps the current year and hosts the sign-up form', () => {
    const fixture = TestBed.createComponent(CtaFooterComponent);
    fixture.detectChanges();
    expect(fixture.componentInstance.currentYear).toBe(2031);
    expect(fixture.nativeElement.textContent).toContain('2031');
    expect(fixture.nativeElement.querySelector('app-signup-form form')).not.toBeNull();
  });
});
