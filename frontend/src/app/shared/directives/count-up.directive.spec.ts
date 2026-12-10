import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { CountUpDirective, formatRupiah } from './count-up.directive';

@Component({
  standalone: true,
  imports: [CountUpDirective],
  template: `<p [appCountUp]="value()" [countFormat]="format" [countEnglish]="english()" countSuffix="+"></p>`,
})
class HostComponent {
  value = signal(2120000);
  english = signal(false);
  format: 'idr' | 'plain' = 'idr';
}

/** Captures the observer so a test can fire it. */
class FakeObserver {
  static last: FakeObserver;
  disconnect = jasmine.createSpy('disconnect');
  constructor(public cb: IntersectionObserverCallback) { FakeObserver.last = this; }
  observe() {}
  fire(isIntersecting: boolean) { this.cb([{ isIntersecting } as IntersectionObserverEntry], this as unknown as IntersectionObserver); }
}

describe('CountUpDirective', () => {
  let realIO: typeof IntersectionObserver;
  let frames: FrameRequestCallback[];

  beforeEach(() => {
    realIO = window.IntersectionObserver;
    (window as any).IntersectionObserver = FakeObserver;
    frames = [];
    spyOn(window, 'requestAnimationFrame').and.callFake((cb: FrameRequestCallback) => frames.push(cb));
    TestBed.configureTestingModule({ imports: [HostComponent] });
  });

  afterEach(() => { (window as any).IntersectionObserver = realIO; });

  function render(reduced: boolean) {
    spyOn(window, 'matchMedia').and.returnValue({ matches: reduced } as MediaQueryList);
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    // Intl puts a no-break space after "Rp"; compare on plain spaces.
    const text = () => (fixture.nativeElement.querySelector('p') as HTMLElement).textContent!.replace(/\s/g, ' ');
    return { fixture, text };
  }

  it('writes the final figure at once for reduced-motion visitors and tracks later changes', () => {
    const { fixture, text } = render(true);
    expect(text()).toContain('2.120.000');
    expect(text()).toMatch(/\+$/);
    fixture.componentInstance.value.set(1600000);
    fixture.detectChanges();
    expect(text()).toContain('1.600.000');
  });

  it('starts at zero and counts up once in view', () => {
    const { fixture, text } = render(false);
    expect(text()).toMatch(/Rp\s?0\+$/);

    // Changes before the reveal do not jump ahead of the animation.
    fixture.componentInstance.value.set(2020000);
    fixture.detectChanges();
    expect(text()).toMatch(/Rp\s?0\+$/);

    FakeObserver.last.fire(false);
    const run = (ts: number) => frames.splice(0).forEach(cb => cb(ts));
    run(0); // Angular's own frames, if any, change nothing
    expect(text()).toMatch(/Rp\s?0\+$/);

    spyOn(performance, 'now').and.returnValue(0);
    FakeObserver.last.fire(true);
    expect(FakeObserver.last.disconnect).toHaveBeenCalled();
    run(600);
    expect(text()).not.toContain('2.020.000');
    expect(text()).not.toMatch(/Rp\s?0\+$/);
    run(1300);
    expect(text()).toContain('2.020.000');

    // After the reveal, new figures show straight away and in the chosen language.
    fixture.componentInstance.english.set(true);
    fixture.detectChanges();
    expect(text()).toContain('2,020,000');
  });

  it('writes plain numbers when asked', () => {
    spyOn(window, 'matchMedia').and.returnValue({ matches: true } as MediaQueryList);
    const fixture = TestBed.createComponent(HostComponent);
    fixture.componentInstance.format = 'plain';
    fixture.componentInstance.value.set(500);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('p').textContent).toBe('500+');
  });

  it('cleans up on destroy', () => {
    const { fixture } = render(false);
    const cancel = spyOn(window, 'cancelAnimationFrame');
    fixture.destroy();
    expect(FakeObserver.last.disconnect).toHaveBeenCalled();
    expect(cancel).toHaveBeenCalled();
  });

  it('formats rupiah in either language', () => {
    expect(formatRupiah(1500000)).toContain('1.500.000');
    expect(formatRupiah(1500000, true)).toContain('1,500,000');
  });
});
