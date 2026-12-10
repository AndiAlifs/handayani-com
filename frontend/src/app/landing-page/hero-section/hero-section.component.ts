import {
  AfterViewInit,
  Component,
  ElementRef,
  OnDestroy,
  ViewChild,
  computed,
  inject,
  signal,
} from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { ThemeService } from '../../core/services/theme.service';
import { LandingCatalogService } from '../landing-catalog.service';
import { formatRupiah } from '../../shared/directives/count-up.directive';
import { NavbarComponent } from '../../shared/components/navbar/navbar.component';
import { IconComponent } from '../../shared/components/icon/icon.component';
import { RevealDirective } from '../../shared/directives/reveal.directive';

interface HeroStat {
  target: number;
  suffix: string;
  /** Translation key, resolved in the template — the counter animates the
   *  number, so only the caption is translated. */
  labelKey: string;
}

@Component({
  selector: 'app-hero-section',
  standalone: true,
  imports: [TranslateModule, NavbarComponent, IconComponent, RevealDirective],
  templateUrl: './hero-section.component.html',
  styleUrl: './hero-section.component.css',
})
export class HeroSectionComponent implements AfterViewInit, OnDestroy {
  public themeService = inject(ThemeService);
  private translate = inject(TranslateService);
  /** Optional so the hero still renders on its own (its spec, a future page
   *  without the catalogue); the "from" price then simply stays hidden. */
  private catalog = inject(LandingCatalogService, { optional: true });

  /** The cheapest driving course, from the live catalogue. 0 hides the line. */
  readonly fromPrice = computed(() => this.catalog?.drivingFromPrice() ?? 0);

  @ViewChild('statsRef') statsRef?: ElementRef<HTMLElement>;
  private observer?: IntersectionObserver;

  readonly stats: HeroStat[] = [
    { target: 500, suffix: '+', labelKey: 'HERO.STAT_ALUMNI' },
    { target: 10, suffix: '+', labelKey: 'HERO.STAT_INSTRUCTORS' },
  ];
  readonly counts = signal<number[]>(this.stats.map(() => 0));

  private counted = false;

  ngAfterViewInit(): void {
    const node = this.statsRef?.nativeElement;
    if (!node) return;

    const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    if (reduced || typeof IntersectionObserver === 'undefined') {
      this.counts.set(this.stats.map((s) => s.target));
      return;
    }

    this.observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting && !this.counted) {
            this.counted = true;
            this.animateCounts();
            this.observer?.disconnect();
          }
        }
      },
      { threshold: 0.4 },
    );
    this.observer.observe(node);
  }

  formatPrice(price: number): string {
    return formatRupiah(price, this.translate.currentLang === 'en');
  }

  ngOnDestroy(): void {
    // Disconnect if the viewer navigated away before the stats scrolled into
    // view; otherwise the observer and its component closure leak.
    this.observer?.disconnect();
  }

  private animateCounts(): void {
    const duration = 1400;
    const start = performance.now();
    const tick = (now: number) => {
      const t = Math.min(1, (now - start) / duration);
      const eased = 1 - Math.pow(1 - t, 3);
      this.counts.set(this.stats.map((s) => Math.round(s.target * eased)));
      if (t < 1) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  }
}
