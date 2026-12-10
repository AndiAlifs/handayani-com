import { TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { MobileCtaBarComponent, shouldShowBar } from './mobile-cta-bar.component';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

describe('shouldShowBar', () => {
  it('stays hidden over the hero', () => {
    expect(shouldShowBar(0, 800, null)).toBeFalse();
    expect(shouldShowBar(559, 800, null)).toBeFalse();
  });

  it('shows once past the hero while the sign-up form is off screen', () => {
    expect(shouldShowBar(560, 800, null)).toBeTrue();
    expect(shouldShowBar(900, 800, { top: 2000, bottom: 2600 })).toBeTrue(); // below
    expect(shouldShowBar(4000, 800, { top: -900, bottom: -10 })).toBeTrue(); // scrolled past
  });

  it('steps aside while the sign-up form is on screen', () => {
    expect(shouldShowBar(3000, 800, { top: 500, bottom: 1200 })).toBeFalse();
    expect(shouldShowBar(3000, 800, { top: -300, bottom: 200 })).toBeFalse();
  });
});

describe('MobileCtaBarComponent', () => {
  it('follows the scroll position and keeps a hidden bar out of the tab order', () => {
    TestBed.configureTestingModule({
      imports: [MobileCtaBarComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
    });
    const fixture = TestBed.createComponent(MobileCtaBarComponent);
    fixture.detectChanges();
    const bar = (): HTMLElement => fixture.nativeElement.querySelector('.cta-bar');
    expect(bar().classList).not.toContain('show');
    expect(bar().hasAttribute('inert')).toBeTrue();

    const scrollY = spyOnProperty(window, 'scrollY', 'get').and.returnValue(1200);
    window.dispatchEvent(new Event('scroll'));
    fixture.detectChanges();
    expect(fixture.componentInstance.visible()).toBeTrue();
    expect(bar().classList).toContain('show');
    expect(bar().hasAttribute('inert')).toBeFalse();
    expect(bar().querySelector('.bar-cta')!.getAttribute('href')).toBe('#daftar');

    scrollY.and.returnValue(100);
    window.dispatchEvent(new Event('resize'));
    expect(fixture.componentInstance.visible()).toBeFalse();
  });
});
