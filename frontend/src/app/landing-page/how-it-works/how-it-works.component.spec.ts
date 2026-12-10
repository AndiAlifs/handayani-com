import { TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { HowItWorksComponent } from './how-it-works.component';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({ HOW: { STEP_LABEL: 'Langkah {{n}}', S3_TITLE: 'Urus SIM tanpa ujian' } }); }
}

describe('HowItWorksComponent', () => {
  it('renders the three steps with the road behind them', () => {
    TestBed.configureTestingModule({
      imports: [HowItWorksComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
    });
    TestBed.inject(TranslateService).use('id');
    const fixture = TestBed.createComponent(HowItWorksComponent);
    fixture.detectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const steps = el.querySelectorAll('.step');
    expect(steps.length).toBe(3);
    expect(steps[2].querySelector('.step-label')!.textContent).toContain('Langkah 3');
    expect(steps[2].querySelector('.step-label')!.classList).toContain('final');
    expect(el.textContent).toContain('Urus SIM tanpa ujian');
    // Decorative: hidden from screen readers.
    expect(el.querySelector('.road')!.getAttribute('aria-hidden')).toBe('true');
    expect(el.querySelector('.road-car')!.getAttribute('aria-hidden')).toBe('true');
  });

  // Emulated encapsulation renames this component's @keyframes and rewrites the
  // matching `animation` names, but on the minified production/dev CSS it misses
  // a name declared inside @media/@supports: the road then points at keyframes
  // that no longer exist and never moves. Tests don't minify, so instead of
  // replaying that, pin the rule the stylesheet relies on: names at top level.
  it('names its animations at top level, where encapsulation rewrites them', () => {
    TestBed.configureTestingModule({
      imports: [HowItWorksComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
    });
    const fixture = TestBed.createComponent(HowItWorksComponent);
    fixture.detectChanges();
    const el: HTMLElement = fixture.nativeElement;

    const nestedNames: string[] = [];
    const walk = (rules: CSSRuleList, nested: boolean) => {
      for (const rule of Array.from(rules)) {
        if (rule instanceof CSSStyleRule && nested && /\.road/.test(rule.selectorText) && rule.style.animationName) {
          nestedNames.push(`${rule.selectorText} { animation-name: ${rule.style.animationName} }`);
        }
        if (rule instanceof CSSGroupingRule) walk(rule.cssRules, true);
      }
    };
    for (const sheet of Array.from(document.styleSheets)) walk(sheet.cssRules, false);
    expect(nestedNames).toEqual([]);

    // And the names resolve: a missing @keyframes yields no CSSAnimation.
    for (const sel of ['.road-fill', '.road-car']) {
      expect(el.querySelector(sel)!.getAnimations().length).withContext(sel).toBe(1);
    }
  });
});
