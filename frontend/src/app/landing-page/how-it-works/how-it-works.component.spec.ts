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
});
