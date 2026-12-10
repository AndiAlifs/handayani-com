import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { NavbarComponent } from './navbar.component';
import { ThemeService } from '../../../core/services/theme.service';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

describe('NavbarComponent', () => {
  let fixture: ComponentFixture<NavbarComponent>;
  let cmp: NavbarComponent;

  beforeEach(() => {
    localStorage.removeItem('handayani.lang');
    localStorage.removeItem('user_theme');
    TestBed.configureTestingModule({
      imports: [NavbarComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [provideRouter([])],
    });
    fixture = TestBed.createComponent(NavbarComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => {
    localStorage.removeItem('handayani.lang');
    localStorage.removeItem('user_theme');
    document.documentElement.classList.remove('dark');
  });

  const el = (): HTMLElement => fixture.nativeElement;

  it('marks itself scrolled past the hero threshold', () => {
    const scrollY = spyOnProperty(window, 'scrollY', 'get');
    scrollY.and.returnValue(100);
    window.dispatchEvent(new Event('scroll'));
    fixture.detectChanges();
    expect(cmp.isScrolled()).toBeTrue();
    expect(el().querySelector('nav')!.classList).toContain('scrolled');

    scrollY.and.returnValue(10);
    cmp.onScroll();
    expect(cmp.isScrolled()).toBeFalse();
  });

  // Above the breakpoint the hamburger is hidden, so an open menu must go.
  it('closes the mobile menu when the window widens past the breakpoint', () => {
    const width = spyOnProperty(window, 'innerWidth', 'get');
    cmp.toggleMobileMenu();
    width.and.returnValue(1000);
    window.dispatchEvent(new Event('resize'));
    expect(cmp.isMobileMenuOpen).toBeTrue();
    width.and.returnValue(1280);
    window.dispatchEvent(new Event('resize'));
    expect(cmp.isMobileMenuOpen).toBeFalse();
  });

  it('closes the language and login popups on a click outside them', () => {
    el().querySelector<HTMLButtonElement>('.lang-btn')!.click();
    fixture.detectChanges();
    expect(cmp.isLangMenuOpen).toBeTrue();
    el().querySelector<HTMLElement>('.menu-pop')!.click();
    expect(cmp.isLangMenuOpen).toBeTrue();
    document.body.click();
    expect(cmp.isLangMenuOpen).toBeFalse();

    el().querySelector<HTMLButtonElement>('.login-btn')!.click();
    expect(cmp.isLoginMenuOpen).toBeTrue();
    el().querySelector<HTMLElement>('.nav-brand')!.addEventListener('click', e => e.preventDefault());
    el().querySelector<HTMLElement>('.nav-brand')!.click();
    expect(cmp.isLoginMenuOpen).toBeFalse();
  });

  it('opens and closes the mobile menu', () => {
    el().querySelector<HTMLButtonElement>('.nav-mobile-toggle')!.click();
    fixture.detectChanges();
    expect(cmp.isMobileMenuOpen).toBeTrue();
    const links = el().querySelectorAll<HTMLAnchorElement>('.mobile-nav-link');
    expect(links.length).toBeGreaterThan(0);
    expect(links[0].getAttribute('href')).toBe('/#courses');
    // The href would navigate the Karma page itself; cancel it after the
    // component's own click handler has run.
    el().addEventListener('click', e => e.preventDefault());
    links[0].click();
    expect(cmp.isMobileMenuOpen).toBeFalse();
  });

  // Goes through LanguageService, so the choice survives a reload.
  it('switches and persists the language from the dropdown', () => {
    el().querySelector<HTMLButtonElement>('.lang-btn')!.click();
    fixture.detectChanges();
    expect(cmp.isLangMenuOpen).toBeTrue();
    const items = el().querySelectorAll<HTMLButtonElement>('.lang-dropdown-item');
    items[1].click(); // English
    expect(TestBed.inject(TranslateService).currentLang).toBe('en');
    expect(localStorage.getItem('handayani.lang')).toBe('en');
    expect(cmp.isLangMenuOpen).toBeFalse();
  });

  it('toggles the theme', () => {
    const theme = TestBed.inject(ThemeService);
    expect(theme.isDarkMode()).toBeFalse();
    el().querySelector<HTMLButtonElement>('.theme-toggle-btn')!.click();
    expect(theme.isDarkMode()).toBeTrue();
  });

  it('opens the login menu with both sign-in targets and closes the language menu', () => {
    cmp.toggleLangMenu();
    el().querySelector<HTMLButtonElement>('.login-btn')!.click();
    fixture.detectChanges();
    expect(cmp.isLoginMenuOpen).toBeTrue();
    expect(cmp.isLangMenuOpen).toBeFalse();
    const hrefs = Array.from(el().querySelectorAll<HTMLAnchorElement>('.menu-pop a')).map(a => a.getAttribute('href'));
    expect(hrefs).toEqual(['/murid', '/login']);
    cmp.toggleLangMenu();
    expect(cmp.isLoginMenuOpen).toBeFalse();
  });

  it('closes every menu on Escape', () => {
    cmp.isMobileMenuOpen = true;
    cmp.isLangMenuOpen = true;
    cmp.isLoginMenuOpen = true;
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(cmp.isMobileMenuOpen || cmp.isLangMenuOpen || cmp.isLoginMenuOpen).toBeFalse();
  });

  it('links the sign-up button to the form', () => {
    expect(el().querySelector('.nav-cta')!.getAttribute('href')).toBe('/#daftar');
  });

  it('toggleLangMenu flips the dropdown', () => {
    cmp.toggleLangMenu();
    expect(cmp.isLangMenuOpen).toBeTrue();
    cmp.toggleLangMenu();
    expect(cmp.isLangMenuOpen).toBeFalse();
  });
});
