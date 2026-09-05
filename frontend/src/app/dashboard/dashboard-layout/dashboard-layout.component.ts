import { Component, signal, inject, HostListener } from '@angular/core';
import { CommonModule } from '@angular/common';
import { RouterModule, RouterLink, RouterLinkActive } from '@angular/router';
import { AuthService } from '../../core/services/auth.service';

type Role = 'manager' | 'instructor' | 'employee';

interface NavItem {
  label: string;
  icon: string;
  route: string;
  /** Omitted means every signed-in role. 'employee' is a real role and was
   *  missing from this union — every item being gated to manager/instructor
   *  is why an employee used to see an empty sidebar. */
  roles?: Role[];
  /** Heading this item sits under. Items with no section come first. */
  section?: string;
}

interface NavGroup {
  section: string | null;
  items: NavItem[];
}

@Component({
  selector: 'app-dashboard-layout',
  standalone: true,
  imports: [CommonModule, RouterModule, RouterLink, RouterLinkActive],
  templateUrl: './dashboard-layout.component.html',
  styleUrl: './dashboard-layout.component.css'
})
export class DashboardLayoutComponent {
  public authService = inject(AuthService);
  isSidebarOpen = signal(true);
  isMobile = signal(false);

  readonly navItems: NavItem[] = [
    { label: 'Overview', icon: 'overview', route: '/dashboard', roles: ['manager', 'instructor'] },

    { label: 'Kursus & Harga', icon: 'courses', route: '/dashboard/kursus', roles: ['manager'], section: 'Manajemen' },
    { label: 'Instruktur', icon: 'instructors', route: '/dashboard/instruktur', roles: ['manager'], section: 'Manajemen' },
    { label: 'Mekanisme SIM', icon: 'sim', route: '/dashboard/mekanisme', roles: ['manager'], section: 'Manajemen' },
    { label: 'CRM Siswa', icon: 'crm', route: '/dashboard/crm', roles: ['manager'], section: 'Manajemen' },
    { label: 'Murid', icon: 'students', route: '/dashboard/murid', roles: ['manager'], section: 'Manajemen' },
    { label: 'Materi Kursus', icon: 'materials', route: '/dashboard/materi', roles: ['manager'], section: 'Manajemen' },

    { label: 'Sesi Pelatihan', icon: 'sessions', route: '/dashboard/sesi', roles: ['manager', 'instructor'], section: 'Operasional' },
    { label: 'Sesi Murid (Scan QR)', icon: 'scan', route: '/dashboard/sesi-murid', roles: ['manager', 'instructor'], section: 'Operasional' },
    { label: 'Kehadiran Tim', icon: 'team', route: '/dashboard/kehadiran-tim', roles: ['manager'], section: 'Operasional' },
    { label: 'WhatsApp', icon: 'whatsapp', route: '/dashboard/whatsapp', roles: ['manager'], section: 'Operasional' },
    { label: 'Notifikasi', icon: 'bell', route: '/dashboard/notifikasi', roles: ['manager'], section: 'Operasional' },

    // No roles: self-service, so every signed-in person gets these.
    { label: 'Absensi', icon: 'clock', route: '/dashboard/absensi', section: 'Kehadiran Saya' },
    { label: 'Riwayat Absensi', icon: 'history', route: '/dashboard/riwayat-absensi', section: 'Kehadiran Saya' },
    { label: 'Permohonan Cuti', icon: 'leave', route: '/dashboard/cuti', section: 'Kehadiran Saya' },
    { label: 'Riwayat Cuti', icon: 'history', route: '/dashboard/riwayat-cuti', section: 'Kehadiran Saya' },
  ];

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

  @HostListener('window:resize', ['$event'])
  onResize() {
    this.isMobile.set(window.innerWidth < 1024);
    if (this.isMobile()) {
      this.isSidebarOpen.set(false);
    }
  }

  ngOnInit() {
    this.isMobile.set(window.innerWidth < 1024);
    this.isSidebarOpen.set(window.innerWidth >= 1024);
  }

  toggleSidebar() {
    this.isSidebarOpen.update(v => !v);
  }

  logout() {
    this.authService.logout();
  }
}
