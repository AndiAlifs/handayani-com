import { Directive, ElementRef, Input, OnChanges, OnDestroy, OnInit, inject } from '@angular/core';

/** Rupiah without decimals, in the visitor's language. */
export function formatRupiah(value: number, english = false): string {
  return new Intl.NumberFormat(english ? 'en-US' : 'id-ID', {
    style: 'currency',
    currency: 'IDR',
    minimumFractionDigits: 0,
    maximumFractionDigits: 0,
  }).format(value);
}

/**
 * Counts a figure up from zero the first time it scrolls into view, then
 * shows later changes straight away (a new course picked, the catalogue
 * arriving). Writes the host's text, so the host should be empty.
 *
 *   <span [appCountUp]="total" countFormat="idr"></span>
 *
 * Reduced-motion visitors, and browsers without IntersectionObserver, get the
 * final figure at once.
 */
@Directive({
  selector: '[appCountUp]',
  standalone: true,
})
export class CountUpDirective implements OnInit, OnChanges, OnDestroy {
  @Input({ required: true }) appCountUp = 0;
  @Input() countFormat: 'idr' | 'plain' = 'plain';
  @Input() countEnglish = false;
  @Input() countSuffix = '';
  @Input() countDuration = 1200;

  private readonly el = inject(ElementRef<HTMLElement>);
  private observer?: IntersectionObserver;
  private frame = 0;
  /** True once the figure has been revealed; later changes skip the count. */
  private shown = false;

  ngOnInit(): void {
    const reduced = typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    if (reduced || typeof IntersectionObserver === 'undefined') {
      this.shown = true;
      this.write(this.appCountUp);
      return;
    }
    this.write(0);
    this.observer = new IntersectionObserver(
      entries => {
        if (entries.some(e => e.isIntersecting)) {
          this.observer?.disconnect();
          this.animate();
        }
      },
      { threshold: 0.5 },
    );
    this.observer.observe(this.el.nativeElement);
  }

  ngOnChanges(): void {
    if (this.shown) this.write(this.appCountUp);
  }

  ngOnDestroy(): void {
    this.observer?.disconnect();
    cancelAnimationFrame(this.frame);
  }

  private animate(): void {
    const start = performance.now();
    const tick = (now: number) => {
      const t = Math.min(1, (now - start) / this.countDuration);
      const eased = 1 - Math.pow(1 - t, 3);
      this.write(Math.round(this.appCountUp * eased));
      if (t < 1) {
        this.frame = requestAnimationFrame(tick);
      } else {
        this.shown = true;
      }
    };
    this.frame = requestAnimationFrame(tick);
  }

  private write(value: number): void {
    const text = this.countFormat === 'idr' ? formatRupiah(value, this.countEnglish) : String(value);
    this.el.nativeElement.textContent = text + this.countSuffix;
  }
}
