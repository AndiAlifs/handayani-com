import {
  Directive,
  ElementRef,
  Input,
  OnDestroy,
  OnInit,
  Renderer2,
  RendererStyleFlags2,
  inject,
} from '@angular/core';

/**
 * Scroll-reveal: adds the `reveal` class immediately and `in-view` once the
 * element scrolls into the viewport (one-shot). Honors reduced-motion and
 * degrades gracefully when IntersectionObserver is unavailable.
 *
 * Usage:
 *   <div appReveal></div>
 *   <div appReveal [revealDelay]="120"></div>   // stagger in ms
 */
@Directive({
  selector: '[appReveal]',
  standalone: true,
})
export class RevealDirective implements OnInit, OnDestroy {
  /** Stagger delay in milliseconds. */
  @Input() revealDelay = 0;

  private readonly el = inject(ElementRef<HTMLElement>);
  private readonly renderer = inject(Renderer2);
  private observer?: IntersectionObserver;

  ngOnInit(): void {
    const node: HTMLElement = this.el.nativeElement;
    this.renderer.addClass(node, 'reveal');

    if (this.revealDelay) {
      // DashCase: without it Renderer2 assigns style['--reveal-delay'], which
      // browsers ignore for custom properties, so the stagger never applied.
      this.renderer.setStyle(node, '--reveal-delay', `${this.revealDelay}ms`, RendererStyleFlags2.DashCase);
    }

    const prefersReduced =
      typeof window !== 'undefined' &&
      window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;

    if (prefersReduced || typeof IntersectionObserver === 'undefined') {
      this.renderer.addClass(node, 'in-view');
      return;
    }

    this.observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            this.renderer.addClass(node, 'in-view');
            this.observer?.disconnect();
          }
        }
      },
      { threshold: 0.12, rootMargin: '0px 0px -8% 0px' },
    );
    this.observer.observe(node);
  }

  ngOnDestroy(): void {
    this.observer?.disconnect();
  }
}
