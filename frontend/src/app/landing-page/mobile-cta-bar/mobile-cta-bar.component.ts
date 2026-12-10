import { Component, HostListener, signal } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { IconComponent } from '../../shared/components/icon/icon.component';

/** How far down the page (px) the bar appears: about the hero's height. */
const SHOW_AFTER = 560;

/**
 * Phones only (CSS hides it from 761px): a frosted bar pinned to the bottom
 * with the two things a visitor can do next. It slides in once the hero has
 * scrolled away, and steps aside while the sign-up form is on screen, where
 * it would only cover the form's own button.
 */
@Component({
  selector: 'app-mobile-cta-bar',
  standalone: true,
  imports: [TranslateModule, IconComponent],
  templateUrl: './mobile-cta-bar.component.html',
  styleUrl: './mobile-cta-bar.component.css',
})
export class MobileCtaBarComponent {
  readonly visible = signal(false);

  @HostListener('window:scroll')
  @HostListener('window:resize')
  update(): void {
    this.visible.set(shouldShowBar(window.scrollY, window.innerHeight, document.getElementById('daftar')?.getBoundingClientRect() ?? null));
  }
}

/**
 * Pure so it can be tested without scrolling a page: past the hero, and the
 * sign-up section is not on screen.
 */
export function shouldShowBar(scrollY: number, viewportHeight: number, signup: { top: number; bottom: number } | null): boolean {
  if (scrollY < SHOW_AFTER) return false;
  const signupOnScreen = !!signup && signup.top < viewportHeight && signup.bottom > 0;
  return !signupOnScreen;
}
