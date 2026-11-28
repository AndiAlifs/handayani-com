import { TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { VideoTestimonialComponent } from './video-testimonial.component';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

describe('VideoTestimonialComponent', () => {
  let appended: HTMLScriptElement[];

  beforeEach(() => {
    appended = [];
    // Capture the embed script instead of letting the browser fetch it.
    const realAppend = document.body.appendChild.bind(document.body);
    spyOn(document.body, 'appendChild').and.callFake(<T extends Node>(node: T): T => {
      if (node instanceof HTMLScriptElement) {
        appended.push(node);
        return node;
      }
      return realAppend(node);
    });
    TestBed.configureTestingModule({
      imports: [VideoTestimonialComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
    });
  });

  afterEach(() => delete (window as any).instgrm);

  function render() {
    const fixture = TestBed.createComponent(VideoTestimonialComponent);
    fixture.detectChanges();
    return fixture;
  }

  it('injects the Instagram embed script asynchronously after render', () => {
    render();
    expect(appended.length).toBe(1);
    expect(appended[0].src).toBe('https://www.instagram.com/embed.js');
    expect(appended[0].async).toBeTrue();
  });

  it('processes the embeds once the script has loaded', () => {
    const process = jasmine.createSpy('process');
    render();
    (window as any).instgrm = { Embeds: { process } };
    appended[0].onload!(new Event('load'));
    expect(process).toHaveBeenCalled();
  });

  it('does nothing on load if the script did not define instgrm', () => {
    render();
    expect(() => appended[0].onload!(new Event('load'))).not.toThrow();
  });
});
