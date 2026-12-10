import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { HeroSectionComponent } from './hero-section.component';
import { LandingCatalogService } from '../landing-catalog.service';
import { signal } from '@angular/core';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

/** Captures IntersectionObserver instances so a test can fire entries. */
class FakeObserver {
  static last: FakeObserver;
  observed: Element[] = [];
  disconnect = jasmine.createSpy('disconnect');
  constructor(public cb: IntersectionObserverCallback, public opts?: IntersectionObserverInit) {
    FakeObserver.last = this;
  }
  observe(el: Element) { this.observed.push(el); }
  fire(isIntersecting: boolean) {
    this.cb([{ isIntersecting } as IntersectionObserverEntry], this as unknown as IntersectionObserver);
  }
}

describe('HeroSectionComponent', () => {
  let fixture: ComponentFixture<HeroSectionComponent>;
  let cmp: HeroSectionComponent;
  let realIO: typeof IntersectionObserver;
  let rafQueue: FrameRequestCallback[];

  beforeEach(() => {
    realIO = window.IntersectionObserver;
    (window as any).IntersectionObserver = FakeObserver;
    rafQueue = [];
    spyOn(window, 'requestAnimationFrame').and.callFake((cb: FrameRequestCallback) => {
      rafQueue.push(cb);
      return rafQueue.length;
    });
    TestBed.configureTestingModule({
      imports: [HeroSectionComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [provideRouter([])],
    });
  });

  afterEach(() => {
    (window as any).IntersectionObserver = realIO;
  });

  function render(reducedMotion: boolean) {
    spyOn(window, 'matchMedia').and.returnValue({ matches: reducedMotion } as MediaQueryList);
    fixture = TestBed.createComponent(HeroSectionComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  }

  const statsObserver = () => {
    const node = fixture.nativeElement.querySelector('.hero-stats');
    return { node, obs: FakeObserver.last };
  };

  it('shows the final numbers straight away for reduced-motion visitors', () => {
    render(true);
    expect(cmp.counts()).toEqual([500, 10]);
  });

  it('counts up once the stats scroll into view, then stops observing', () => {
    render(false);
    const { node, obs } = statsObserver();
    expect(obs.observed).toContain(node);
    expect(obs.opts).toEqual({ threshold: 0.4 });
    expect(cmp.counts()).toEqual([0, 0]);

    const animate = spyOn(cmp as any, 'animateCounts').and.callThrough();
    obs.fire(false); // not yet visible
    expect(animate).not.toHaveBeenCalled();

    const now = spyOn(performance, 'now').and.returnValue(1000);
    obs.fire(true);
    expect(obs.disconnect).toHaveBeenCalled();
    obs.fire(true); // a second hit does not restart the animation
    expect(animate).toHaveBeenCalledTimes(1);

    // Angular's own scheduler also uses rAF, so run whole frames rather than
    // counting queued callbacks.
    const frame = (ts: number) => rafQueue.splice(0).forEach(cb => cb(ts));
    frame(1700); // halfway
    const mid = cmp.counts();
    expect(mid[0]).toBeGreaterThan(0);
    expect(mid[0]).toBeLessThan(500);

    frame(2400); // done
    expect(cmp.counts()).toEqual([500, 10]);
    frame(5000); // no further ticks change anything
    expect(cmp.counts()).toEqual([500, 10]);
    expect(now).toHaveBeenCalled();
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.stat-number').textContent).toContain('500+');
  });

  it('disconnects on destroy if the stats never came into view', () => {
    render(false);
    const { obs } = statsObserver();
    fixture.destroy();
    expect(obs.disconnect).toHaveBeenCalled();
  });

  it('falls back to final numbers where IntersectionObserver is missing', () => {
    (window as any).IntersectionObserver = undefined;
    render(false);
    expect(cmp.counts()).toEqual([500, 10]);
  });

  it('copes with a browser without matchMedia', () => {
    const original = window.matchMedia;
    (window as any).matchMedia = undefined;
    try {
      fixture = TestBed.createComponent(HeroSectionComponent);
      cmp = fixture.componentInstance;
      fixture.detectChanges();
      expect(FakeObserver.last).toBeDefined();
    } finally {
      window.matchMedia = original;
    }
  });

  it('hides the "from" price without a catalogue and shows the cheapest driving course with one', () => {
    render(true);
    expect(cmp.fromPrice()).toBe(0);
    expect(fixture.nativeElement.querySelector('.hero-from')).toBeNull();

    TestBed.resetTestingModule();
    const drivingFromPrice = signal(1200000);
    TestBed.configureTestingModule({
      imports: [HeroSectionComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [provideRouter([]), { provide: LandingCatalogService, useValue: { drivingFromPrice } }],
    });
    fixture = TestBed.createComponent(HeroSectionComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
    expect(cmp.fromPrice()).toBe(1200000);
    expect(fixture.nativeElement.querySelector('.hero-from')).not.toBeNull();
    expect(cmp.formatPrice(1200000)).toContain('1.200.000');
  });

  it('does nothing when the stats element is absent', () => {
    fixture = TestBed.createComponent(HeroSectionComponent);
    cmp = fixture.componentInstance;
    cmp.statsRef = undefined;
    cmp.ngAfterViewInit();
    expect(cmp.counts()).toEqual([0, 0]);
    cmp.ngOnDestroy(); // no observer: still safe
  });
});
