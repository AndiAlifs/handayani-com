import { ComponentFixture, TestBed } from '@angular/core/testing';
import { WritableSignal, signal } from '@angular/core';
import { Router, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { DashboardLayoutComponent, activeNav } from './dashboard-layout.component';
import { ThemeService } from '../../core/services/theme.service';
import { AuthService, AuthUser, UserRole } from '../../core/services/auth.service';
import { LanguageService } from '../../core/services/language.service';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

const SELF_SERVICE = [
  '/dashboard/absensi', '/dashboard/riwayat-absensi', '/dashboard/cuti', '/dashboard/riwayat-cuti',
];

describe('DashboardLayoutComponent', () => {
  let fixture: ComponentFixture<DashboardLayoutComponent>;
  let component: DashboardLayoutComponent;
  let user: WritableSignal<AuthUser | null>;
  let auth: { currentUser: WritableSignal<AuthUser | null>; isAdmin: () => boolean; logout: jasmine.Spy };
  let language: jasmine.SpyObj<LanguageService>;
  let theme: { isDarkMode: WritableSignal<boolean>; toggleTheme: jasmine.Spy };
  let width: number;

  const el = () => fixture.nativeElement as HTMLElement;
  const qa = (sel: string) => Array.from(el().querySelectorAll(sel)) as HTMLElement[];

  const makeUser = (role: UserRole, name = 'Budi'): AuthUser =>
    ({ id: 1, username: 'budi', name, role, isSuperAdmin: false });

  function setup(role: UserRole | null, innerWidth = 1280) {
    width = innerWidth;
    spyOnProperty(window, 'innerWidth', 'get').and.callFake(() => width);
    user = signal<AuthUser | null>(role ? makeUser(role) : null);
    auth = {
      currentUser: user,
      isAdmin: () => user()?.role === 'manager',
      logout: jasmine.createSpy('logout'),
    };
    language = jasmine.createSpyObj<LanguageService>('LanguageService', ['use']);
    theme = { isDarkMode: signal(false), toggleTheme: jasmine.createSpy('toggleTheme') };
    TestBed.configureTestingModule({
      imports: [
        DashboardLayoutComponent,
        TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } }),
      ],
      providers: [
        // A catch-all so clicking a nav link navigates cleanly instead of
        // rejecting with "cannot match any routes".
        provideRouter([{ path: '**', children: [] }]),
        { provide: AuthService, useValue: auth },
        { provide: LanguageService, useValue: language },
        { provide: ThemeService, useValue: theme },
      ],
    });
    fixture = TestBed.createComponent(DashboardLayoutComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  }

  afterEach(() => fixture?.destroy());

  describe('menu by role', () => {
    it('a manager sees every item, grouped under its section', () => {
      setup('manager');
      expect(component.visibleNavItems.length).toBe(component.navItems.length);
      const groups = component.navGroups;
      expect(groups.map(g => [g.section, g.items.length])).toEqual([
        [null, 1],
        ['DASHBOARD.SECTION_MANAGEMENT', 10],
        ['DASHBOARD.SECTION_OPERATIONS', 7],
        ['DASHBOARD.SECTION_MY_ATTENDANCE', 4],
      ]);
      expect(qa('a.nav-item').length).toBe(22);
      // The first group has no heading; the three sectioned groups do.
      expect(qa('.nav-section').map(s => s.textContent!.trim())).toEqual([
        'DASHBOARD.SECTION_MANAGEMENT', 'DASHBOARD.SECTION_OPERATIONS', 'DASHBOARD.SECTION_MY_ATTENDANCE',
      ]);
      expect(el().querySelector('.user-role')!.textContent).toContain('DASHBOARD.ROLE_MANAGER');
      expect(el().querySelector('.user-name')!.textContent).toContain('Budi');
      expect(el().querySelector('.user-avatar')!.textContent!.trim()).toBe('B');
    });

    it('an instructor sees overview, the two session screens and self-service only', () => {
      setup('instructor');
      expect(component.visibleNavItems.map(i => i.route)).toEqual([
        '/dashboard', '/dashboard/sesi', '/dashboard/sesi-murid', ...SELF_SERVICE,
      ]);
      expect(component.navGroups.map(g => g.section)).toEqual([
        null, 'DASHBOARD.SECTION_OPERATIONS', 'DASHBOARD.SECTION_MY_ATTENDANCE',
      ]);
      // A group whose items are all hidden never renders its heading.
      expect(qa('.nav-section').map(s => s.textContent!.trim())).not.toContain('DASHBOARD.SECTION_MANAGEMENT');
      expect(el().querySelector('.user-role')!.textContent).toContain('DASHBOARD.ROLE_INSTRUCTOR');
    });

    // Every item used to be gated to manager/instructor, leaving an employee
    // with an empty sidebar.
    it('an employee sees the self-service items under one heading', () => {
      setup('employee');
      expect(component.visibleNavItems.map(i => i.route)).toEqual(SELF_SERVICE);
      expect(component.navGroups.length).toBe(1);
      expect(component.navGroups[0].section).toBe('DASHBOARD.SECTION_MY_ATTENDANCE');
      expect(qa('a.nav-item').map(a => a.getAttribute('href'))).toEqual(SELF_SERVICE);
      expect(el().querySelector('.user-role')!.textContent).toContain('DASHBOARD.ROLE_EMPLOYEE');
    });

    it('with nobody signed in only the role-free items remain', () => {
      setup(null);
      expect(component.visibleNavItems.map(i => i.route)).toEqual(SELF_SERVICE);
      expect(el().querySelector('.user-name')!.textContent!.trim()).toBe('');
    });

    it('follows a role change without a reload', () => {
      setup('employee');
      user.set(makeUser('manager'));
      fixture.detectChanges();
      expect(qa('a.nav-item').length).toBe(22);
    });
  });

  describe('sidebar', () => {
    it('starts open on a wide screen', () => {
      setup('manager', 1280);
      expect(component.isMobile()).toBeFalse();
      expect(component.isSidebarOpen()).toBeTrue();
      expect(el().querySelector('.sidebar-overlay')).toBeNull();
      expect(el().querySelector('.dashboard-shell')!.classList).not.toContain('sidebar-collapsed');
    });

    it('starts closed on a narrow screen', () => {
      setup('manager', 800);
      expect(component.isMobile()).toBeTrue();
      expect(component.isSidebarOpen()).toBeFalse();
      expect(el().querySelector('.dashboard-shell')!.classList).toContain('sidebar-collapsed');
    });

    it('the top-bar toggle opens and closes it', () => {
      setup('manager');
      (el().querySelector('#sidebar-toggle') as HTMLButtonElement).click();
      expect(component.isSidebarOpen()).toBeFalse();
      component.toggleSidebar();
      expect(component.isSidebarOpen()).toBeTrue();
    });

    it('shrinking the window below 1024px switches to mobile and closes it', () => {
      setup('manager', 1280);
      width = 800;
      window.dispatchEvent(new Event('resize'));
      expect(component.isMobile()).toBeTrue();
      expect(component.isSidebarOpen()).toBeFalse();
    });

    // The top-bar toggle is hidden at desktop width, so a sidebar left closed
    // there could only come back with a reload.
    it('widening the window back to desktop reopens it', () => {
      setup('manager', 1280);
      width = 800;
      component.onResize();
      expect(component.isSidebarOpen()).toBeFalse();
      width = 1440;
      component.onResize();
      expect(component.isMobile()).toBeFalse();
      expect(component.isSidebarOpen()).toBeTrue();
      fixture.detectChanges();
      expect(el().querySelector('.dashboard-shell')!.classList).not.toContain('sidebar-collapsed');
    });

    it('a mobile resize that stays under the breakpoint leaves it open', () => {
      setup('manager', 800);
      component.toggleSidebar();
      width = 700; // rotation, keyboard, toolbar: still mobile
      window.dispatchEvent(new Event('resize'));
      expect(component.isSidebarOpen()).toBeTrue();
    });

    it('a desktop resize keeps a sidebar the user closed closed', () => {
      setup('manager', 1280);
      component.toggleSidebar();
      width = 1300;
      component.onResize();
      expect(component.isSidebarOpen()).toBeFalse();
    });

    it('is inert while closed, so its links are out of the tab order', () => {
      setup('manager', 800);
      const aside = () => el().querySelector('aside.sidebar')!;
      expect(aside().hasAttribute('inert')).toBeTrue();
      component.toggleSidebar();
      fixture.detectChanges();
      expect(aside().hasAttribute('inert')).toBeFalse();
    });

    it('Escape closes it on mobile', () => {
      setup('manager', 800);
      component.toggleSidebar();
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
      expect(component.isSidebarOpen()).toBeFalse();
    });

    it('on mobile the overlay closes it, and so does following a link', () => {
      setup('manager', 800);
      component.toggleSidebar();
      fixture.detectChanges();
      const overlay = el().querySelector('.sidebar-overlay') as HTMLElement;
      expect(overlay).not.toBeNull();
      overlay.click();
      expect(component.isSidebarOpen()).toBeFalse();

      component.toggleSidebar();
      fixture.detectChanges();
      qa('a.nav-item')[0].click();
      expect(component.isSidebarOpen()).toBeFalse();
    });

    it('on desktop following a link keeps it open', () => {
      setup('manager', 1280);
      qa('a.nav-item')[0].click();
      expect(component.isSidebarOpen()).toBeTrue();
    });
  });

  describe('language switch', () => {
    it('opens the menu, lists every language and applies the choice through LanguageService', () => {
      setup('manager');
      expect(el().querySelector('.lang-btn span')!.textContent!.trim()).toBe('ID');
      (el().querySelector('.lang-btn') as HTMLButtonElement).click();
      fixture.detectChanges();
      expect(component.isLangMenuOpen).toBeTrue();
      const items = qa('.lang-dropdown-item');
      expect(items.map(i => i.textContent!.trim())).toEqual(['LANGUAGE.ID', 'LANGUAGE.EN']);

      items[1].click();
      expect(language.use).toHaveBeenCalledWith('en');
      expect(component.isLangMenuOpen).toBeFalse();
    });

    it('a click outside the switcher closes the menu, one inside does not', () => {
      setup('manager');
      (el().querySelector('.lang-btn') as HTMLButtonElement).click();
      fixture.detectChanges();
      expect(component.isLangMenuOpen).toBeTrue();
      (el().querySelector('.lang-dropdown-menu') as HTMLElement).click();
      expect(component.isLangMenuOpen).toBeTrue();
      (el().querySelector('.main-content') as HTMLElement).click();
      expect(component.isLangMenuOpen).toBeFalse();
    });

    it('toggling twice closes the menu again', () => {
      setup('manager');
      component.toggleLangMenu();
      component.toggleLangMenu();
      expect(component.isLangMenuOpen).toBeFalse();
    });

    it('shows the active language on the button and marks it in the menu', () => {
      setup('manager');
      TestBed.inject(TranslateService).use('en');
      component.toggleLangMenu();
      fixture.detectChanges();
      expect(el().querySelector('.lang-btn span')!.textContent!.trim()).toBe('EN');
      const active = qa('.lang-dropdown-item.active');
      expect(active.length).toBe(1);
      expect(active[0].textContent!.trim()).toBe('LANGUAGE.EN');
    });
  });

  it('logout signs out through AuthService', () => {
    setup('manager');
    (el().querySelector('#dashboard-logout') as HTMLButtonElement).click();
    expect(auth.logout).toHaveBeenCalledTimes(1);
  });
  describe('breadcrumb', () => {
    it('activeNav matches a screen by route, ignoring query and fragment', () => {
      setup('manager');
      const list = component.navItems;
      expect(activeNav('/dashboard/kursus?x=1#top', list)?.labelKey).toBe('DASHBOARD.NAV_COURSES');
      expect(activeNav('/dashboard/sesi-murid', list)?.labelKey).toBe('DASHBOARD.NAV_SCAN');
    });

    it('activeNav gives overview only for /dashboard itself', () => {
      setup('manager');
      const list = component.navItems;
      expect(activeNav('/dashboard', list)?.labelKey).toBe('DASHBOARD.NAV_OVERVIEW');
      expect(activeNav('/dashboard/', list)?.labelKey).toBe('DASHBOARD.NAV_OVERVIEW');
      expect(activeNav('/dashboard/unknown', list)).toBeUndefined();
      expect(activeNav('/dashboard/sesix', list)).toBeUndefined();
    });

    it('shows the section and screen of the current route in the top bar', async () => {
      setup('manager');
      await TestBed.inject(Router).navigateByUrl('/dashboard/kursus');
      fixture.detectChanges();
      const crumb = el().querySelector('.topbar-crumb')!.textContent!.replace(/\s+/g, ' ').trim();
      expect(crumb).toContain('DASHBOARD.SECTION_MANAGEMENT');
      expect(crumb).toContain('DASHBOARD.NAV_COURSES');
    });

    it('a screen with no section shows only its own name', async () => {
      setup('manager');
      await TestBed.inject(Router).navigateByUrl('/dashboard');
      fixture.detectChanges();
      const crumb = el().querySelector('.topbar-crumb')!.textContent!.trim();
      expect(crumb).toBe('DASHBOARD.NAV_OVERVIEW');
    });
  });

  describe('theme switch', () => {
    it('the top-bar button toggles the theme through ThemeService', () => {
      setup('manager');
      (el().querySelector('#theme-toggle') as HTMLButtonElement).click();
      expect(theme.toggleTheme).toHaveBeenCalledTimes(1);
    });

    it('labels the button with the theme it switches to', () => {
      setup('manager');
      const btn = () => el().querySelector('#theme-toggle')!.getAttribute('aria-label');
      expect(btn()).toBe('DASHBOARD.THEME_DARK');
      theme.isDarkMode.set(true);
      fixture.detectChanges();
      expect(btn()).toBe('DASHBOARD.THEME_LIGHT');
    });
  });
  describe('top bar while scrolling', () => {
    it('stays in the shell and turns solid once the page scrolls', () => {
      setup('manager');
      const wrapper = fixture.nativeElement.querySelector('.main-wrapper') as HTMLElement;
      const bar = fixture.nativeElement.querySelector('.topbar') as HTMLElement;
      expect(getComputedStyle(bar).position).toBe('sticky');
      expect(bar.classList).not.toContain('is-stuck');
      Object.defineProperty(wrapper, 'scrollTop', { value: 120, configurable: true });
      wrapper.dispatchEvent(new Event('scroll'));
      fixture.detectChanges();
      expect(bar.classList).toContain('is-stuck');
      Object.defineProperty(wrapper, 'scrollTop', { value: 0, configurable: true });
      wrapper.dispatchEvent(new Event('scroll'));
      fixture.detectChanges();
      expect(bar.classList).not.toContain('is-stuck');
    });

    it('has a fallback for browsers without :has() (older phones scanning QR)', () => {
      setup('manager');
      const supports: CSSSupportsRule[] = [];
      for (const sheet of Array.from(document.styleSheets)) {
        for (const r of Array.from(sheet.cssRules)) {
          if (r instanceof CSSSupportsRule && r.conditionText.includes(':has')) supports.push(r);
        }
      }
      expect(supports.some(r => r.cssText.includes('topbar') && r.cssText.includes('main-content'))).toBeTrue();
    });
  });
});
