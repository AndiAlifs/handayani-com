import { PLATFORM_ID } from '@angular/core';
import { TestBed, fakeAsync, tick } from '@angular/core/testing';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { InstagramFeedComponent } from './instagram-feed.component';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

describe('InstagramFeedComponent', () => {
  let appended: HTMLScriptElement[];

  function setup(platform: string) {
    appended = [];
    const realAppend = document.body.appendChild.bind(document.body);
    spyOn(document.body, 'appendChild').and.callFake(<T extends Node>(node: T): T => {
      if (node instanceof HTMLScriptElement) {
        appended.push(node);
        return node;
      }
      return realAppend(node);
    });
    TestBed.configureTestingModule({
      imports: [InstagramFeedComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [{ provide: PLATFORM_ID, useValue: platform }],
    });
    const fixture = TestBed.createComponent(InstagramFeedComponent);
    return fixture;
  }

  afterEach(() => delete (window as any).instgrm);

  it('renders one embed per post', () => {
    const fixture = setup('browser');
    fixture.detectChanges();
    expect(fixture.componentInstance.posts.length).toBe(5);
    expect(fixture.nativeElement.innerHTML).toContain(fixture.componentInstance.posts[0]);
  });

  it('loads the embed script the first time', () => {
    const fixture = setup('browser');
    fixture.detectChanges();
    expect(appended.length).toBe(1);
    expect(appended[0].src).toBe('https://www.instagram.com/embed.js');
    expect(appended[0].async).toBeTrue();
  });

  it('re-processes embeds when the script is already on the page', fakeAsync(() => {
    const process = jasmine.createSpy('process');
    (window as any).instgrm = { Embeds: { process } };
    const fixture = setup('browser');
    fixture.detectChanges();
    expect(appended.length).toBe(0);
    tick(499);
    expect(process).not.toHaveBeenCalled();
    tick(1);
    expect(process).toHaveBeenCalled();
  }));

  it('does nothing outside the browser', () => {
    const fixture = setup('server');
    fixture.detectChanges();
    expect(appended.length).toBe(0);
  });
});
