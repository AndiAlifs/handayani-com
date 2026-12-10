import { Route } from '@angular/router';
import { routes } from './app.routes';
import { authGuard } from './core/guards/auth.guard';
import { roleGuard } from './core/guards/role.guard';
import { LandingPageComponent } from './landing-page/landing-page.component';

function find(path: string, list: Route[] = routes): Route {
  const r = list.find(x => x.path === path);
  if (!r) throw new Error(`no route ${path}`);
  return r;
}

const dashboard = () => find('dashboard').children ?? [];

describe('app routes', () => {
  it('serves the landing page eagerly at the root', () => {
    expect(find('').component).toBe(LandingPageComponent);
  });

  it('redirects unknown paths home', () => {
    expect(find('**').redirectTo).toBe('');
  });

  it('guards the dashboard shell with authGuard', () => {
    expect(find('dashboard').canActivate).toEqual([authGuard]);
  });

  // Student-facing routes must stay outside authGuard and the staff shell.
  it('keeps the public student routes outside authGuard', () => {
    for (const path of ['murid', 's/:token', 'login']) {
      expect(find(path).canActivate).toBeUndefined();
    }
  });

  it('gates manager screens to managers only', () => {
    const managerOnly = ['kategori', 'kursus', 'instruktur', 'mekanisme', 'crm', 'whatsapp', 'murid',
      'materi', 'notifikasi', 'kehadiran-tim', 'persetujuan', 'laporan-absensi', 'jadwal-belajar',
      'karyawan', 'kantor'];
    for (const path of managerOnly) {
      const r = find(path, dashboard());
      expect(r.canActivate).withContext(path).toEqual([roleGuard]);
      expect(r.data?.['roles']).withContext(path).toEqual(['manager']);
    }
  });

  // Overview is not in an employee's sidebar; roleGuard sends them to their
  // own attendance (AuthService.homeRoute) instead.
  it('gates the overview to managers and instructors', () => {
    const r = find('', dashboard());
    expect(r.canActivate).toEqual([roleGuard]);
    expect(r.data?.['roles']).toEqual(['manager', 'instructor']);
  });

  it('lets instructors reach both session screens', () => {
    expect(find('sesi', dashboard()).data?.['roles']).toEqual(['manager', 'instructor']);
    expect(find('sesi-murid', dashboard()).data?.['roles']).toEqual(['instructor', 'manager']);
  });

  // Every signed-in role, employees included, needs these four.
  it('leaves the self-service screens open to every signed-in role', () => {
    for (const path of ['absensi', 'riwayat-absensi', 'cuti', 'riwayat-cuti']) {
      expect(find(path, dashboard()).canActivate).withContext(path).toBeUndefined();
    }
  });

  it('lazy-loads the right component for every route', async () => {
    const expected: Record<string, string> = {
      login: 'LoginComponent',
      dashboard: 'DashboardLayoutComponent',
      murid: 'StudentLoginComponent',
      's/:token': 'StudentPageComponent',
    };
    const child: Record<string, string> = {
      '': 'OverviewComponent',
      kategori: 'KategoriComponent',
      kursus: 'KursusComponent',
      instruktur: 'InstrukturComponent',
      mekanisme: 'MekanismeComponent',
      crm: 'CrmComponent',
      sesi: 'SesiComponent',
      'sesi-murid': 'SesiMuridComponent',
      whatsapp: 'WhatsappComponent',
      murid: 'MuridComponent',
      materi: 'MateriComponent',
      notifikasi: 'NotifikasiComponent',
      absensi: 'AbsensiComponent',
      'riwayat-absensi': 'RiwayatAbsensiComponent',
      cuti: 'CutiComponent',
      'riwayat-cuti': 'RiwayatCutiComponent',
      'kehadiran-tim': 'KehadiranTimComponent',
      persetujuan: 'PersetujuanComponent',
      'laporan-absensi': 'LaporanAbsensiComponent',
      'jadwal-belajar': 'JadwalBelajarComponent',
      karyawan: 'KaryawanComponent',
      kantor: 'KantorComponent',
    };

    for (const [path, name] of Object.entries(expected)) {
      const cmp: any = await find(path).loadComponent!();
      expect(cmp.name).withContext(path).toBe(name);
    }
    expect(dashboard().length).toBe(Object.keys(child).length);
    for (const [path, name] of Object.entries(child)) {
      const cmp: any = await find(path, dashboard()).loadComponent!();
      expect(cmp.name).withContext(`dashboard/${path}`).toBe(name);
    }
  });
});
