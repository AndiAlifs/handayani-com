import { Routes } from '@angular/router';
import { LandingPageComponent } from './landing-page/landing-page.component';
import { authGuard } from './core/guards/auth.guard';
import { roleGuard } from './core/guards/role.guard';

export const routes: Routes = [
  { path: '', component: LandingPageComponent },
  { 
    path: 'login', 
    loadComponent: () => import('./auth/login/login.component').then(m => m.LoginComponent)
  },
  {
    path: 'dashboard',
    canActivate: [authGuard],
    loadComponent: () => import('./dashboard/dashboard-layout/dashboard-layout.component').then(m => m.DashboardLayoutComponent),
    children: [
      {
        // Not in an employee's sidebar: roleGuard sends them to
        // AuthService.homeRoute() (their own attendance) instead.
        path: '',
        canActivate: [roleGuard],
        data: { roles: ['manager', 'instructor'] },
        loadComponent: () => import('./dashboard/overview/overview.component').then(m => m.OverviewComponent)
      },
      {
        // The master behind courses.category: icons, taglines, tab order and
        // the quota unit the landing page and the quota rules both read.
        path: 'kategori',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/kategori/kategori.component').then(m => m.KategoriComponent)
      },
      {
        path: 'kursus',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/kursus/kursus.component').then(m => m.KursusComponent)
      },
      {
        path: 'instruktur',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/instruktur/instruktur.component').then(m => m.InstrukturComponent)
      },
      {
        path: 'mekanisme',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/mekanisme/mekanisme.component').then(m => m.MekanismeComponent)
      },
      {
        path: 'crm',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/crm/crm.component').then(m => m.CrmComponent)
      },
      {
        path: 'sesi',
        canActivate: [roleGuard],
        data: { roles: ['manager', 'instructor'] },
        loadComponent: () => import('./dashboard/sesi/sesi.component').then(m => m.SesiComponent)
      },
      {
        // NOT 'sesi' — that is the unrelated CRM/AI sessions screen.
        path: 'sesi-murid',
        canActivate: [roleGuard],
        data: { roles: ['instructor', 'manager'] },
        loadComponent: () => import('./dashboard/sesi-murid/sesi-murid.component').then(m => m.SesiMuridComponent)
      },
      {
        path: 'whatsapp',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/whatsapp/whatsapp.component').then(m => m.WhatsappComponent)
      },
      {
        // Add & manage the learners that get a QR + WhatsApp login.
        path: 'murid',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/murid/murid.component').then(m => m.MuridComponent)
      },
      {
        // Curriculum + pre-read files per course. sort_order is the meeting
        // number, so this screen is what makes "Pertemuan ke-N" meaningful.
        path: 'materi',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/materi/materi.component').then(m => m.MateriComponent)
      },

      {
        // Every WhatsApp message the system can send: wording, on/off, timing.
        path: 'notifikasi',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/notifikasi/notifikasi.component').then(m => m.NotifikasiComponent)
      },

      // ── Self-service: every signed-in role, no roleGuard ─────────────────
      // These four call the my-* endpoints on the plain authenticated /api
      // group, so they belong to the person looking at them whatever their
      // role. Employees previously had NO reachable screen at all — every
      // other nav item is gated to manager or instructor.
      {
        path: 'absensi',
        loadComponent: () => import('./dashboard/absensi/absensi.component').then(m => m.AbsensiComponent)
      },
      {
        path: 'riwayat-absensi',
        loadComponent: () => import('./dashboard/riwayat-absensi/riwayat-absensi.component').then(m => m.RiwayatAbsensiComponent)
      },
      {
        path: 'cuti',
        loadComponent: () => import('./dashboard/cuti/cuti.component').then(m => m.CutiComponent)
      },
      {
        path: 'riwayat-cuti',
        loadComponent: () => import('./dashboard/riwayat-cuti/riwayat-cuti.component').then(m => m.RiwayatCutiComponent)
      },
      {
        // Manager-only: reads /api/admin/daily-attendance, which is behind
        // ManagerMiddleware.
        path: 'kehadiran-tim',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/kehadiran-tim/kehadiran-tim.component').then(m => m.KehadiranTimComponent)
      },
      {
        // Out-of-radius clock-ins and leave requests waiting on a manager.
        // /api/admin/pending-clockins, /leaves and both decision PATCHes are
        // behind ManagerMiddleware.
        path: 'persetujuan',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/persetujuan/persetujuan.component').then(m => m.PersetujuanComponent)
      },
      {
        // Attendance history over a date range, CSV export, and the minimum
        // work hours setting. /api/admin/records and /settings/* are
        // manager-only.
        path: 'laporan-absensi',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/laporan-absensi/laporan-absensi.component').then(m => m.LaporanAbsensiComponent)
      },
      {
        // Per-student lesson calendar: single and recurring bookings, held
        // to the student's quota in their own unit (hours or meetings).
        path: 'jadwal-belajar',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/jadwal-belajar/jadwal-belajar.component').then(m => m.JadwalBelajarComponent)
      },
      {
        // Staff accounts. Role changes are super-admin only; the screen hides
        // what the gateway would refuse.
        path: 'karyawan',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/karyawan/karyawan.component').then(m => m.KaryawanComponent)
      },
      {
        // Office locations, radius and clock-in time — what clock-in is
        // checked against — and which manager runs which office.
        path: 'kantor',
        canActivate: [roleGuard],
        data: { roles: ['manager'] },
        loadComponent: () => import('./dashboard/kantor/kantor.component').then(m => m.KantorComponent)
      }
    ]
  },
  {
    // Public student login: enter WhatsApp number → routed to /s/<token>.
    // Outside authGuard and the DashboardLayout — this is for students.
    path: 'murid',
    loadComponent: () => import('./public/student-login/student-login.component').then(m => m.StudentLoginComponent)
  },
  {
    // Public student page. Outside authGuard and outside DashboardLayout —
    // this is for students, not staff.
    path: 's/:token',
    loadComponent: () => import('./public/student-page/student-page.component').then(m => m.StudentPageComponent)
  },
  { path: '**', redirectTo: '' }
];
