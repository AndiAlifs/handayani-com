import { Component, ElementRef, signal, computed, inject, HostListener, DestroyRef } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { CommonModule } from '@angular/common';
import { NavigationEnd, Router, RouterModule, RouterLink, RouterLinkActive } from '@angular/router';
import { filter } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { AuthService } from '../../core/services/auth.service';
import { LanguageService, SUPPORTED_LANGS } from '../../core/services/language.service';
import { ThemeService } from '../../core/services/theme.service';

type Role = 'manager' | 'instructor' | 'employee';

export interface NavItem {
  /** Translation key. The dashboard defaults to Indonesian but carries the
   *  switcher, so its chrome is translated even though per-screen copy is
   *  not — see the design spec section 5.1. */
  labelKey: string;
  icon: string;
  route: string;
  /** Omitted means every signed-in role. 'employee' is a real role and was
   *  missing from this union — every item being gated to manager/instructor
   *  is why an employee used to see an empty sidebar. */
  roles?: Role[];
  /** Heading this item sits under, as a translation key. Items with no
   *  section come first. */
  section?: string;
}

/**
 * The menu item a URL belongs to, for the top-bar breadcrumb: the longest
 * route that is the URL itself or a parent of it. '/dashboard' matches only
 * itself, or every screen would fall back to Overview. Query and fragment
 * are ignored; an unknown screen gives undefined.
 */
export function activeNav(url: string, items: NavItem[]): NavItem | undefined {
  let path = url.split(/[?#]/)[0];
  if (path.length > 1 && path.endsWith('/')) path = path.slice(0, -1);
  let best: NavItem | undefined;
  for (const item of items) {
    const hit = path === item.route
      || (item.route !== '/dashboard' && path.startsWith(item.route + '/'));
    if (hit && (!best || item.route.length > best.route.length)) best = item;
  }
  return best;
}

interface NavGroup {
  section: string | null;
  items: NavItem[];
}

@Component({
  selector: 'app-dashboard-layout',
  standalone: true,
  imports: [CommonModule, RouterModule, RouterLink, RouterLinkActive, TranslateModule],
  templateUrl: './dashboard-layout.component.html',
  styleUrl: './dashboard-layout.component.css'
})
export class DashboardLayoutComponent {
  public authService = inject(AuthService);
  public translateService = inject(TranslateService);
  private language = inject(LanguageService);
  private host = inject(ElementRef<HTMLElement>);
  private router = inject(Router);
  public theme = inject(ThemeService);
  readonly langs = SUPPORTED_LANGS;
  isLangMenuOpen = false;
  isSidebarOpen = signal(true);
  isMobile = signal(false);

  readonly navItems: NavItem[] = [
    { labelKey: 'DASHBOARD.NAV_OVERVIEW', icon: 'overview', route: '/dashboard', roles: ['manager', 'instructor'] },

    { labelKey: 'DASHBOARD.NAV_CATEGORIES', icon: 'categories', route: '/dashboard/kategori', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_COURSES', icon: 'courses', route: '/dashboard/kursus', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_INSTRUCTORS', icon: 'instructors', route: '/dashboard/instruktur', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_SIM', icon: 'sim', route: '/dashboard/mekanisme', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_CRM', icon: 'crm', route: '/dashboard/crm', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_STUDENTS', icon: 'students', route: '/dashboard/murid', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_MATERIALS', icon: 'materials', route: '/dashboard/materi', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_SCHEDULE', icon: 'schedule', route: '/dashboard/jadwal-belajar', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_EMPLOYEES', icon: 'employees', route: '/dashboard/karyawan', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },
    { labelKey: 'DASHBOARD.NAV_OFFICES', icon: 'offices', route: '/dashboard/kantor', roles: ['manager'], section: 'DASHBOARD.SECTION_MANAGEMENT' },

    { labelKey: 'DASHBOARD.NAV_SESSIONS', icon: 'sessions', route: '/dashboard/sesi', roles: ['manager', 'instructor'], section: 'DASHBOARD.SECTION_OPERATIONS' },
    { labelKey: 'DASHBOARD.NAV_SCAN', icon: 'scan', route: '/dashboard/sesi-murid', roles: ['manager', 'instructor'], section: 'DASHBOARD.SECTION_OPERATIONS' },
    { labelKey: 'DASHBOARD.NAV_TEAM', icon: 'team', route: '/dashboard/kehadiran-tim', roles: ['manager'], section: 'DASHBOARD.SECTION_OPERATIONS' },
    { labelKey: 'DASHBOARD.NAV_APPROVALS', icon: 'approvals', route: '/dashboard/persetujuan', roles: ['manager'], section: 'DASHBOARD.SECTION_OPERATIONS' },
    { labelKey: 'DASHBOARD.NAV_REPORTS', icon: 'reports', route: '/dashboard/laporan-absensi', roles: ['manager'], section: 'DASHBOARD.SECTION_OPERATIONS' },
    { labelKey: 'DASHBOARD.NAV_WHATSAPP', icon: 'whatsapp', route: '/dashboard/whatsapp', roles: ['manager'], section: 'DASHBOARD.SECTION_OPERATIONS' },
    { labelKey: 'DASHBOARD.NAV_NOTIFICATIONS', icon: 'bell', route: '/dashboard/notifikasi', roles: ['manager'], section: 'DASHBOARD.SECTION_OPERATIONS' },

    // No roles: self-service, so every signed-in person gets these.
    { labelKey: 'DASHBOARD.NAV_ATTENDANCE', icon: 'clock', route: '/dashboard/absensi', section: 'DASHBOARD.SECTION_MY_ATTENDANCE' },
    { labelKey: 'DASHBOARD.NAV_ATTENDANCE_HISTORY', icon: 'history', route: '/dashboard/riwayat-absensi', section: 'DASHBOARD.SECTION_MY_ATTENDANCE' },
    { labelKey: 'DASHBOARD.NAV_LEAVE', icon: 'leave', route: '/dashboard/cuti', section: 'DASHBOARD.SECTION_MY_ATTENDANCE' },
    { labelKey: 'DASHBOARD.NAV_LEAVE_HISTORY', icon: 'history', route: '/dashboard/riwayat-cuti', section: 'DASHBOARD.SECTION_MY_ATTENDANCE' },
  ];

  /** The URL as of the last finished navigation, for the breadcrumb. */
  private readonly url = signal(this.router.url);
  readonly current = computed(() => activeNav(this.url(), this.navItems));

  constructor() {
    this.router.events
      .pipe(filter((e): e is NavigationEnd => e instanceof NavigationEnd), takeUntilDestroyed(inject(DestroyRef)))
      .subscribe(e => this.url.set(e.urlAfterRedirects));
  }

  get visibleNavItems(): NavItem[] {
    const role = this.authService.currentUser()?.role;
    return this.navItems.filter(item => !item.roles || item.roles.includes(role as Role));
  }

  /**
   * Visible items grouped under their section heading, in declaration order.
   * Fifteen flat links is not navigable; a group whose items are all hidden by
   * role never renders its heading.
   */
  get navGroups(): NavGroup[] {
    const groups: NavGroup[] = [];
    for (const item of this.visibleNavItems) {
      const section = item.section ?? null;
      const last = groups[groups.length - 1];
      if (last && last.section === section) {
        last.items.push(item);
      } else {
        groups.push({ section, items: [item] });
      }
    }
    return groups;
  }

  /**
   * Only crossing the 1024px breakpoint changes the sidebar. Phones and
   * tablets fire resize for rotation, split-screen and toolbar changes, which
   * used to slam an open drawer shut. Going back to desktop reopens it: the
   * top-bar toggle is hidden at that width, so a sidebar left closed there
   * could not be brought back without a reload.
   */
  @HostListener('window:resize')
  onResize() {
    const mobile = window.innerWidth < 1024;
    if (mobile === this.isMobile()) return;
    this.isMobile.set(mobile);
    this.isSidebarOpen.set(!mobile);
  }

  ngOnInit() {
    this.isMobile.set(window.innerWidth < 1024);
    this.isSidebarOpen.set(window.innerWidth >= 1024);
  }

  /** A click anywhere outside the language switcher closes its menu. */
  @HostListener('document:click', ['$event'])
  onDocumentClick(event: Event) {
    if (!this.isLangMenuOpen) return;
    const container = (this.host.nativeElement as HTMLElement).querySelector('.lang-dropdown-container');
    if (!container?.contains(event.target as Node)) this.isLangMenuOpen = false;
  }

  @HostListener('document:keydown.escape')
  onEscape() {
    this.isLangMenuOpen = false;
    if (this.isMobile()) this.isSidebarOpen.set(false);
  }

  /** Translation key for the role badge in the sidebar footer. */
  roleLabelKey(): string {
    switch (this.authService.currentUser()?.role) {
      case 'manager': return 'DASHBOARD.ROLE_MANAGER';
      case 'instructor': return 'DASHBOARD.ROLE_INSTRUCTOR';
      default: return 'DASHBOARD.ROLE_EMPLOYEE';
    }
  }

  toggleSidebar() {
    this.isSidebarOpen.update(v => !v);
  }

  /** The top bar turns solid once the page has scrolled off the band. */
  readonly scrolled = signal(false);

  onMainScroll(event: Event) {
    this.scrolled.set((event.target as HTMLElement).scrollTop > 24);
  }

  toggleTheme() {
    this.theme.toggleTheme();
  }

  toggleLangMenu() {
    this.isLangMenuOpen = !this.isLangMenuOpen;
  }

  /** Goes through LanguageService so the choice survives a reload, exactly
   *  as on the public navbar. */
  changeLanguage(lang: string) {
    this.language.use(lang);
    this.isLangMenuOpen = false;
  }

  logout() {
    this.authService.logout();
  }
}
