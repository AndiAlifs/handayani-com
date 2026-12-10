import { TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { VideoTestimonialComponent } from './video-testimonial.component';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({ TESTIMONIAL: { Q1: 'Sabar sekali', N3: 'Budi Santoso' } }); }
}

describe('VideoTestimonialComponent', () => {
  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [VideoTestimonialComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
    });
  });

  it('renders three alumni quotes and links out to Instagram', () => {
    TestBed.inject(TranslateService).use('id');
    const fixture = TestBed.createComponent(VideoTestimonialComponent);
    fixture.detectChanges();
    const el: HTMLElement = fixture.nativeElement;
    expect(el.querySelector('#testimonials')).not.toBeNull();
    expect(el.querySelectorAll('.quote-card').length).toBe(3);
    expect(el.textContent).toContain('Sabar sekali');
    expect(el.textContent).toContain('Budi Santoso');
    const link = el.querySelector<HTMLAnchorElement>('.ig-link')!;
    expect(link.href).toBe('https://www.instagram.com/ypahandayanikendari/');
    expect(link.rel).toBe('noopener');
  });

  // The embeds were dropped for speed; nothing should load Instagram's script.
  it('does not inject any third-party script', () => {
    const append = spyOn(document.body, 'appendChild').and.callThrough();
    TestBed.createComponent(VideoTestimonialComponent).detectChanges();
    expect(append.calls.allArgs().some(([n]) => n instanceof HTMLScriptElement)).toBeFalse();
  });
});
