import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { RevealDirective } from './reveal.directive';

@Component({
  standalone: true,
  imports: [RevealDirective],
  template: `<div id="plain" appReveal></div><div id="late" appReveal [revealDelay]="120"></div>`,
})
class HostComponent {}

class FakeObserver {
  static all: FakeObserver[] = [];
  observed: Element[] = [];
  disconnect = jasmine.createSpy('disconnect');
  constructor(public cb: IntersectionObserverCallback, public opts?: IntersectionObserverInit) {
    FakeObserver.all.push(this);
  }
  observe(el: Element) { this.observed.push(el); }
  fire(isIntersecting: boolean) {
    this.cb([{ isIntersecting } as IntersectionObserverEntry], this as unknown as IntersectionObserver);
  }
}

describe('RevealDirective', () => {
  let realIO: typeof IntersectionObserver;

  beforeEach(() => {
    realIO = window.IntersectionObserver;
    FakeObserver.all = [];
    (window as any).IntersectionObserver = FakeObserver;
    TestBed.configureTestingModule({ imports: [HostComponent] });
  });

  afterEach(() => ((window as any).IntersectionObserver = realIO));

  function render() {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    const q = (id: string) => fixture.nativeElement.querySelector(`#${id}`) as HTMLElement;
    return { fixture, plain: q('plain'), late: q('late') };
  }

  it('adds reveal at once and in-view only when the element scrolls into view', () => {
    spyOn(window, 'matchMedia').and.returnValue({ matches: false } as MediaQueryList);
    const { plain } = render();
    expect(plain.classList).toContain('reveal');
    expect(plain.classList).not.toContain('in-view');

    const obs = FakeObserver.all[0];
    expect(obs.observed).toEqual([plain]);
    expect(obs.opts).toEqual({ threshold: 0.12, rootMargin: '0px 0px -8% 0px' });

    obs.fire(false);
    expect(plain.classList).not.toContain('in-view');
    obs.fire(true);
    expect(plain.classList).toContain('in-view');
    expect(obs.disconnect).toHaveBeenCalled();
  });

  // styles.css reads var(--reveal-delay); the custom property has to land on
  // the element's inline style for the stagger to exist at all.
  it('sets the stagger delay custom property only when one is given', () => {
    spyOn(window, 'matchMedia').and.returnValue({ matches: false } as MediaQueryList);
    const { plain, late } = render();
    expect(late.style.getPropertyValue('--reveal-delay')).toBe('120ms');
    expect(plain.style.getPropertyValue('--reveal-delay')).toBe('');
  });

  it('shows everything at once for reduced-motion visitors', () => {
    spyOn(window, 'matchMedia').and.returnValue({ matches: true } as MediaQueryList);
    const { plain, late } = render();
    expect(plain.classList).toContain('in-view');
    expect(late.classList).toContain('in-view');
    expect(FakeObserver.all.length).toBe(0);
  });

  it('shows everything at once without IntersectionObserver', () => {
    (window as any).IntersectionObserver = undefined;
    const { plain } = render();
    expect(plain.classList).toContain('in-view');
  });

  it('works without matchMedia', () => {
    const original = window.matchMedia;
    (window as any).matchMedia = undefined;
    try {
      const { plain } = render();
      expect(plain.classList).not.toContain('in-view');
      expect(FakeObserver.all.length).toBe(2);
    } finally {
      window.matchMedia = original;
    }
  });

  it('disconnects on destroy', () => {
    spyOn(window, 'matchMedia').and.returnValue({ matches: false } as MediaQueryList);
    const { fixture } = render();
    fixture.destroy();
    expect(FakeObserver.all.every(o => o.disconnect.calls.count() > 0)).toBeTrue();
  });

  it('is safe to destroy when no observer was created', () => {
    spyOn(window, 'matchMedia').and.returnValue({ matches: true } as MediaQueryList);
    const { fixture } = render();
    expect(() => fixture.destroy()).not.toThrow();
  });
});
