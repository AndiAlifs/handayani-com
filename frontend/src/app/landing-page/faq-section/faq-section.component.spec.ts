import { TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { FaqSectionComponent } from './faq-section.component';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({ FAQ: { Q1: 'Benarkah tanpa ujian?', A1: 'Benar.' } }); }
}

describe('FaqSectionComponent', () => {
  it('lists every question as a native disclosure with the first one open', () => {
    TestBed.configureTestingModule({
      imports: [FaqSectionComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
    });
    TestBed.inject(TranslateService).use('id');
    const fixture = TestBed.createComponent(FaqSectionComponent);
    fixture.detectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const items = el.querySelectorAll<HTMLDetailsElement>('#faq details.faq-item');
    expect(items.length).toBe(5);
    expect(items[0].open).toBeTrue();
    expect(items[1].open).toBeFalse();
    expect(items[0].querySelector('summary')!.textContent).toContain('Benarkah tanpa ujian?');
    expect(items[0].textContent).toContain('Benar.');
  });
});
