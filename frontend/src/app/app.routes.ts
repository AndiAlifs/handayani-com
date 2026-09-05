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
        path: '',
        loadComponent: () => import('./dashboard/overview/overview.component').then(m => m.OverviewComponent)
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
