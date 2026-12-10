import { Component, HostListener, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { RouterModule } from '@angular/router';
import { ThemeService } from '../../../core/services/theme.service';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { LanguageService } from '../../../core/services/language.service';

@Component({
  selector: 'app-navbar',
  standalone: true,
  imports: [CommonModule, RouterModule, TranslateModule],
  templateUrl: './navbar.component.html',
  styleUrl: './navbar.component.css'
})
export class NavbarComponent {
  public themeService = inject(ThemeService);
  public translateService = inject(TranslateService);
  private language = inject(LanguageService);
  public isMobileMenuOpen = false;
  public isLangMenuOpen = false;
  public isLoginMenuOpen = false;

  /** true once the page has scrolled past the hero threshold. */
  public isScrolled = signal<boolean>(false);

  @HostListener('window:scroll')
  onScroll(): void {
    this.isScrolled.set(window.scrollY > 24);
  }

  /** Escape closes whichever menu is open. */
  @HostListener('document:keydown.escape')
  closeMenus(): void {
    this.isLangMenuOpen = false;
    this.isLoginMenuOpen = false;
    this.isMobileMenuOpen = false;
  }

  toggleMobileMenu(): void {
    this.isMobileMenuOpen = !this.isMobileMenuOpen;
  }

  toggleLangMenu(): void {
    this.isLangMenuOpen = !this.isLangMenuOpen;
    this.isLoginMenuOpen = false;
  }

  toggleLoginMenu(): void {
    this.isLoginMenuOpen = !this.isLoginMenuOpen;
    this.isLangMenuOpen = false;
  }

  /** Goes through LanguageService so the choice is persisted, not just applied
   *  until the next reload. */
  changeLanguage(lang: string): void {
    this.language.use(lang);
    this.isLangMenuOpen = false;
  }
}
