import { ComponentFixture, TestBed } from '@angular/core/testing';
import { WritableSignal, signal } from '@angular/core';
import { provideRouter } from '@angular/router';
import { Subject, of, throwError } from 'rxjs';
import { KaryawanComponent } from './karyawan.component';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { AuthService } from '../../core/services/auth.service';

const ME: any = {
  id: 1, username: 'admin', full_name: 'Andi Admin', role: 'manager', is_super_admin: true,
  office_id: 1, office: { id: 1, name: 'Kantor Pusat', is_active: true }, created_at: '2026-01-15T10:00:00',
};
const MGR: any = {
  id: 2, username: 'mgr2', full_name: 'Maya Manajer', role: 'manager', is_super_admin: false,
  office_id: 2, office: null, created_at: '2026-02-01T10:00:00',
};
const BUDI: any = {
  id: 3, username: 'budi', full_name: 'Budi Santoso', role: 'employee', is_super_admin: false,
  office_id: 1, created_at: '2026-03-01T10:00:00',
};
// An instructor without a full name, still in a soft-deleted office.
const RUDI: any = {
  id: 4, username: 'rudi', full_name: null, role: 'instructor', is_super_admin: false,
  office_id: 9, office: { id: 9, name: 'Cabang Lama', is_active: false }, created_at: 'garbage',
};
// A blank full name and no office yet.
const CITRA: any = {
  id: 5, username: 'citra', full_name: '  ', role: 'employee', is_super_admin: false,
  office_id: null, created_at: '',
};
const STAFF = [ME, MGR, BUDI, RUDI, CITRA];
const OFFICES = [{ id: 1, name: 'Kantor Pusat' }, { id: 2, name: 'Cabang Gowa' }];

describe('KaryawanComponent', () => {
  let api: jasmine.SpyObj<AttendanceService>;
  let content: jasmine.SpyObj<ApiService>;
  let auth: { currentUser: WritableSignal<any>; isSuperAdmin: jasmine.Spy };
  let fixture: ComponentFixture<KaryawanComponent>;
  let c: KaryawanComponent;

  beforeEach(() => {
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'getAllEmployees', 'getAllOffices', 'getSessionDuration', 'updateSessionDuration',
      'createEmployee', 'updateEmployee', 'deleteEmployee',
    ]);
    api.getAllEmployees.and.returnValue(of({ data: STAFF }));
    api.getAllOffices.and.returnValue(of({ data: OFFICES }));
    api.getSessionDuration.and.returnValue(of({ setting_value: '12' }));
    content = jasmine.createSpyObj<ApiService>('ApiService', ['deleteInstructor']);
    auth = {
      currentUser: signal<any>({ id: 1, username: 'admin', name: 'Andi Admin', role: 'manager', isSuperAdmin: false }),
      isSuperAdmin: jasmine.createSpy('isSuperAdmin').and.returnValue(false),
    };
    TestBed.configureTestingModule({
      imports: [KaryawanComponent],
      providers: [
        provideRouter([]),
        { provide: AttendanceService, useValue: api },
        { provide: ApiService, useValue: content },
        { provide: AuthService, useValue: auth },
      ],
    });
  });

  function create(): void {
    fixture = TestBed.createComponent(KaryawanComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  function el(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function text(): string {
    return el().textContent ?? '';
  }

  function rowOf(name: string): HTMLTableRowElement {
    return Array.from(el().querySelectorAll('tbody tr')).find(r => r.textContent?.includes(name)) as HTMLTableRowElement;
  }

  describe('loading', () => {
    it('loads accounts, offices and the login duration, and renders the list by name', () => {
      create();
      expect(c.employees()).toEqual(STAFF);
      expect(c.offices()).toEqual(OFFICES);
      expect(c.loginHours).toBe(12);
      expect(c.loading()).toBeFalse();
      expect(c.currentUserId()).toBe(1);

      const rows = el().querySelectorAll('tbody tr');
      expect(rows.length).toBe(5);
      expect(Array.from(rows).map(r => r.querySelector('.font-medium')?.textContent?.trim()))
        .toEqual(['Andi Admin', 'Budi Santoso', 'citra', 'Maya Manajer', 'rudi']);
      expect(text()).toContain('di kantor yang Anda kelola');
      expect(rowOf('Andi Admin').textContent).toContain('Anda');
      expect(rowOf('Andi Admin').textContent).toContain('Super admin');
      expect(rowOf('rudi').textContent).toContain('Cabang Lama (dihapus)');
      expect(text()).toContain('Hanya super admin yang dapat mengubahnya.');
    });

    it('offers edit and delete only where the gateway would allow them', () => {
      create();
      const buttons = (name: string) => Array.from(rowOf(name).querySelectorAll('button')).map(b => b.textContent?.trim());
      expect(buttons('Andi Admin')).toEqual(['Ubah']); // own account, manager: no delete
      expect(buttons('Maya Manajer')).toEqual([]); // another manager
      expect(buttons('Budi Santoso')).toEqual(['Ubah', 'Hapus']);
    });

    it('counts accounts per role, ignoring unknown roles', () => {
      api.getAllEmployees.and.returnValue(of({ data: [...STAFF, { ...BUDI, id: 6, role: 'admin' }] }));
      create();
      expect(c.roleCount()).toEqual({ employee: 2, instructor: 1, manager: 2 });
    });

    it('shows "Memuat…" while accounts are on their way', () => {
      api.getAllEmployees.and.returnValue(new Subject<any>());
      create();
      expect(c.loading()).toBeTrue();
      expect(text()).toContain('Memuat…');
    });

    it('treats null responses as empty and explains the scoped list to a manager', () => {
      api.getAllEmployees.and.returnValue(of(null));
      api.getAllOffices.and.returnValue(of(null));
      create();
      expect(c.employees()).toEqual([]);
      expect(c.offices()).toEqual([]);
      expect(text()).toContain('Anda hanya melihat karyawan yang terdaftar di kantor yang Anda kelola.');
    });

    it('shows a plain empty state to a super admin', () => {
      auth.isSuperAdmin.and.returnValue(true);
      api.getAllEmployees.and.returnValue(of({ data: [] }));
      create();
      expect(text()).toContain('di semua kantor');
      expect(text()).toContain('Belum ada karyawan.');
      expect(text()).not.toContain('Anda hanya melihat');
    });

    it('shows the gateway message when accounts fail to load', () => {
      api.getAllEmployees.and.returnValue(throwError(() => ({ error: { error: 'employees down' } })));
      create();
      expect(c.loading()).toBeFalse();
      expect(c.error()).toBe('employees down');
      expect(text()).toContain('employees down');
    });

    it('falls back to a generic message when an account failure carries none', () => {
      api.getAllEmployees.and.returnValue(throwError(() => ({})));
      create();
      expect(c.error()).toBe('Daftar karyawan tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('reports an office failure', () => {
      api.getAllOffices.and.returnValue(throwError(() => ({ error: { error: 'offices down' } })));
      create();
      expect(c.error()).toBe('offices down');
    });

    it('falls back to a generic message when an office failure carries none', () => {
      api.getAllOffices.and.returnValue(throwError(() => null));
      create();
      expect(c.error()).toBe('Daftar kantor tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
    });

    it('reload clears the error and requests both lists again', () => {
      api.getAllEmployees.and.returnValue(throwError(() => ({ error: { error: 'x' } })));
      create();
      api.getAllEmployees.and.returnValue(of({ data: [BUDI] }));
      c.reload();
      expect(c.error()).toBe('');
      expect(c.employees()).toEqual([BUDI]);
      expect(api.getAllEmployees).toHaveBeenCalledTimes(2);
      expect(api.getAllOffices).toHaveBeenCalledTimes(2);
    });

    it('has no current user id when signed out', () => {
      auth.currentUser.set(null);
      create();
      expect(c.currentUserId()).toBeNull();
    });
  });

  describe('search and filter', () => {
    beforeEach(() => create());

    it('filters by role', () => {
      c.roleFilter.set('employee');
      expect(c.filtered().map(u => u.id)).toEqual([3, 5]);
      c.roleFilter.set('instructor');
      expect(c.filtered().map(u => u.id)).toEqual([4]);
    });

    it('searches usernames and full names, case-insensitively', () => {
      c.search.set('  BUD ');
      expect(c.filtered().map(u => u.id)).toEqual([3]);
      c.search.set('rud'); // username only: the full name is null
      expect(c.filtered().map(u => u.id)).toEqual([4]);
      c.search.set('manajer');
      expect(c.filtered().map(u => u.id)).toEqual([2]);
    });

    it('says when nothing matches', () => {
      c.search.set('zzz');
      fixture.detectChanges();
      expect(c.filtered()).toEqual([]);
      expect(text()).toContain('Tidak ada karyawan yang cocok dengan pencarian atau filter.');
    });
  });

  describe('login duration', () => {
    it('shows nothing for a missing or non-positive stored value', () => {
      api.getSessionDuration.and.returnValue(of({ setting_value: '0' }));
      create();
      expect(c.loginHours).toBeNull();
    });

    it('shows nothing for a null response', () => {
      api.getSessionDuration.and.returnValue(of(null));
      create();
      expect(c.loginHours).toBeNull();
    });

    it('reports a load failure', () => {
      api.getSessionDuration.and.returnValue(throwError(() => ({ error: { error: 'nope' } })));
      create();
      expect(c.loginHoursError()).toBe('nope');
    });

    it('falls back to a generic load error', () => {
      api.getSessionDuration.and.returnValue(throwError(() => undefined));
      create();
      expect(c.loginHoursError()).toBe('Durasi login tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
    });

    it('only lets a super admin save', () => {
      create();
      c.loginHours = 24;
      c.saveLoginHours();
      expect(api.updateSessionDuration).not.toHaveBeenCalled();
    });

    describe('as super admin', () => {
      beforeEach(() => {
        auth.isSuperAdmin.and.returnValue(true);
        create();
      });

      it('refuses values outside whole 1–168 hours', () => {
        for (const bad of [1.5, 0, 169, null]) {
          c.loginHoursError.set('');
          c.loginHours = bad;
          c.saveLoginHours();
          expect(c.loginHoursError()).withContext(String(bad)).toBe('Isi durasi login dengan angka bulat dari 1 sampai 168 jam.');
        }
        expect(api.updateSessionDuration).not.toHaveBeenCalled();
      });

      it('saves and confirms', () => {
        api.updateSessionDuration.and.returnValue(of({}));
        c.loginHoursError.set('old');
        c.loginHours = 24;
        c.saveLoginHours();
        fixture.detectChanges();
        expect(api.updateSessionDuration).toHaveBeenCalledOnceWith({ duration_hours: 24 });
        expect(c.savingLoginHours()).toBeFalse();
        expect(c.loginHoursError()).toBe('');
        expect(c.loginHoursNotice()).toBe('Tersimpan. Berlaku untuk login berikutnya.');
        expect(text()).toContain('Tersimpan. Berlaku untuk login berikutnya.');
      });

      it('shows the gateway refusal', () => {
        api.updateSessionDuration.and.returnValue(throwError(() => ({ error: { error: 'max 168' } })));
        c.loginHours = 24;
        c.saveLoginHours();
        expect(c.savingLoginHours()).toBeFalse();
        expect(c.loginHoursError()).toBe('max 168');
      });

      it('falls back to a generic save error', () => {
        api.updateSessionDuration.and.returnValue(throwError(() => ({})));
        c.loginHours = 24;
        c.saveLoginHours();
        expect(c.loginHoursError()).toBe('Durasi login belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      });

      it('ignores a second save while one is in flight', () => {
        api.updateSessionDuration.and.returnValue(new Subject<any>());
        c.loginHours = 24;
        c.saveLoginHours();
        c.saveLoginHours();
        expect(api.updateSessionDuration).toHaveBeenCalledTimes(1);
      });
    });
  });

  describe('form state', () => {
    it('openAdd starts a new account in the first office on offer', () => {
      create();
      c.formError.set('old');
      c.openAdd();
      fixture.detectChanges();
      expect(c.modalOpen()).toBeTrue();
      expect(c.editing()).toBeNull();
      expect(c.formError()).toBe('');
      expect(c.form).toEqual({ username: '', full_name: '', password: '', role: 'employee', office_id: 1 });
      expect(text()).toContain('Tambah karyawan');
      expect(c.roleLocked()).toBeFalse();
      expect(c.roleLockReason()).toBe('');
      expect(c.showNoOfficeOption()).toBeFalse();
      expect(c.missingCurrentOffice()).toBeNull();
    });

    it('openAdd leaves the office empty, and offers "no office", when there is none to give', () => {
      api.getAllOffices.and.returnValue(of({ data: [] }));
      create();
      c.openAdd();
      fixture.detectChanges();
      expect(c.form.office_id).toBeNull();
      expect(c.showNoOfficeOption()).toBeTrue();
      expect(text()).toContain('Anda belum mengelola kantor mana pun');
    });

    it('openEdit copies the account, with an empty password', () => {
      create();
      c.openEdit(BUDI);
      fixture.detectChanges();
      expect(c.editing()).toBe(BUDI);
      expect(c.form).toEqual({ username: 'budi', full_name: 'Budi Santoso', password: '', role: 'employee', office_id: 1 });
      expect(text()).toContain('Ubah karyawan');
      expect(text()).toContain('Kosongkan agar kata sandi tidak berubah.');
    });

    it('openEdit tolerates a missing full name and office', () => {
      create();
      c.openEdit({ ...RUDI, office_id: undefined });
      expect(c.form.full_name).toBe('');
      expect(c.form.office_id).toBeNull();
    });

    it('closeModal closes, except while saving', () => {
      create();
      c.openAdd();
      c.saving.set(true);
      c.closeModal();
      expect(c.modalOpen()).toBeTrue();
      c.saving.set(false);
      c.closeModal();
      expect(c.modalOpen()).toBeFalse();
    });

    it('locks the role for a regular manager', () => {
      create();
      c.openEdit(BUDI);
      fixture.detectChanges();
      expect(c.roleLocked()).toBeTrue();
      expect(c.roleLockReason()).toBe('Hanya super admin yang dapat mengubah peran.');
      expect(text()).toContain('Hanya super admin yang dapat mengubah peran.');
    });

    it('locks a super admin\'s own role but not anyone else\'s', () => {
      auth.isSuperAdmin.and.returnValue(true);
      create();
      c.openEdit(ME);
      expect(c.roleLocked()).toBeTrue();
      expect(c.roleLockReason()).toBe('Peran akun Anda sendiri tidak dapat diubah di sini.');
      c.openEdit(BUDI);
      expect(c.roleLocked()).toBeFalse();
      expect(c.roleLockReason()).toBe('');
    });

    it('offers "no office" on edit only for an account without one', () => {
      create();
      c.openEdit(CITRA);
      expect(c.showNoOfficeOption()).toBeTrue();
      c.openEdit(BUDI);
      expect(c.showNoOfficeOption()).toBeFalse();
    });

    it('keeps a deleted current office visible as its own option', () => {
      create();
      c.openEdit(CITRA);
      expect(c.missingCurrentOffice()).toBeNull();
      c.openEdit(BUDI);
      expect(c.missingCurrentOffice()).toBeNull();
      c.openEdit(RUDI);
      fixture.detectChanges();
      expect(c.missingCurrentOffice()).toEqual({ id: 9, name: 'Cabang Lama', is_active: false });
      const options = Array.from(el().querySelectorAll('#emp-office option')).map(o => o.textContent?.trim());
      expect(options).toContain('Cabang Lama (dihapus)');
      c.openEdit({ ...BUDI, office_id: 7, office: undefined });
      expect(c.missingCurrentOffice()).toEqual({ id: 7, name: 'Kantor #7' });
    });

    it('offers a regular manager every role but manager, unless the account already is one', () => {
      create();
      c.openAdd();
      expect(c.roleOptions()).toEqual(['employee', 'instructor']);
      c.openEdit(ME);
      expect(c.roleOptions()).toEqual(['employee', 'instructor', 'manager']);
      c.openEdit(BUDI);
      expect(c.roleOptions()).toEqual(['employee', 'instructor']);
    });

    it('offers a super admin every role', () => {
      auth.isSuperAdmin.and.returnValue(true);
      create();
      c.openAdd();
      expect(c.roleOptions()).toEqual(['employee', 'instructor', 'manager']);
    });

    it('points instructor creation at the Instruktur screen and warns about new managers', () => {
      auth.isSuperAdmin.and.returnValue(true);
      create();
      c.openAdd();
      c.form.role = 'instructor';
      fixture.detectChanges();
      const link = el().querySelector('a.inline-link') as HTMLAnchorElement;
      expect(link.getAttribute('href')).toBe('/dashboard/instruktur');
      c.form.role = 'manager';
      fixture.detectChanges();
      expect(text()).toContain('Manajer baru belum mengelola kantor apa pun');
    });
  });

  describe('canEdit', () => {
    it('lets a regular manager edit staff and themselves, but not other managers or super admins', () => {
      create();
      expect(c.canEdit(BUDI)).toBeTrue();
      expect(c.canEdit(RUDI)).toBeTrue();
      expect(c.canEdit(ME)).toBeTrue();
      expect(c.canEdit(MGR)).toBeFalse();
      expect(c.canEdit({ ...BUDI, id: 8, is_super_admin: true })).toBeFalse();
    });

    it('lets a super admin edit anyone', () => {
      auth.isSuperAdmin.and.returnValue(true);
      create();
      expect(c.canEdit(MGR)).toBeTrue();
    });
  });

  describe('save', () => {
    beforeEach(() => create());

    function fillNew(): void {
      c.openAdd();
      c.form = { username: '  dewi  ', full_name: '  Dewi Lestari ', password: 'rahasia', role: 'employee', office_id: 2 };
    }

    it('refuses a blank username', () => {
      fillNew();
      c.form.username = '  ';
      c.save();
      expect(c.formError()).toBe('Username wajib diisi.');
      expect(api.createEmployee).not.toHaveBeenCalled();
    });

    it('refuses a username with spaces', () => {
      fillNew();
      c.form.username = 'dewi lestari';
      c.save();
      expect(c.formError()).toBe('Username tidak boleh mengandung spasi.');
    });

    it('requires a password for a new account', () => {
      fillNew();
      c.form.password = '';
      c.save();
      expect(c.formError()).toBe('Kata sandi wajib diisi untuk akun baru.');
    });

    it('refuses a password shorter than six characters', () => {
      fillNew();
      c.form.password = '12345';
      c.save();
      expect(c.formError()).toBe('Kata sandi minimal 6 karakter.');
    });

    it('refuses a role this manager may not assign', () => {
      fillNew();
      c.form.role = 'manager';
      c.save();
      expect(c.formError()).toBe('Pilih peran.');
      expect(api.createEmployee).not.toHaveBeenCalled();
    });

    it('requires a full name on edit', () => {
      c.openEdit(BUDI);
      c.form.full_name = '  ';
      c.save();
      expect(c.formError()).toBe('Nama lengkap wajib diisi.');
      expect(api.updateEmployee).not.toHaveBeenCalled();
    });

    it('creates a trimmed account in the chosen office, then reloads the list', () => {
      api.createEmployee.and.returnValue(of({}));
      fillNew();
      c.formError.set('old');
      c.save();
      expect(api.createEmployee).toHaveBeenCalledOnceWith({
        username: 'dewi', full_name: 'Dewi Lestari', password: 'rahasia', role: 'employee', office_id: 2,
      });
      expect(c.saving()).toBeFalse();
      expect(c.modalOpen()).toBeFalse();
      expect(c.formError()).toBe('');
      expect(api.getAllEmployees).toHaveBeenCalledTimes(2);
    });

    it('leaves the office out of a create when none is chosen', () => {
      api.createEmployee.and.returnValue(of({}));
      fillNew();
      c.form.office_id = null;
      c.save();
      expect(api.createEmployee.calls.mostRecent().args[0]).toEqual({
        username: 'dewi', full_name: 'Dewi Lestari', password: 'rahasia', role: 'employee',
      });
    });

    it('sends only the name on an untouched edit', () => {
      api.updateEmployee.and.returnValue(of({}));
      c.openEdit(BUDI);
      c.save();
      expect(api.updateEmployee).toHaveBeenCalledOnceWith(3, { username: 'budi', full_name: 'Budi Santoso' });
      expect(api.createEmployee).not.toHaveBeenCalled();
    });

    it('sends a new password, a changed role and a changed office', () => {
      auth.isSuperAdmin.and.returnValue(true);
      api.updateEmployee.and.returnValue(of({}));
      c.openEdit(BUDI);
      c.form.password = 'barubaru';
      c.form.role = 'instructor';
      c.form.office_id = 2;
      c.save();
      expect(api.updateEmployee).toHaveBeenCalledOnceWith(3, {
        username: 'budi', full_name: 'Budi Santoso', password: 'barubaru', role: 'instructor', office_id: 2,
      });
    });

    it('gives an account without an office its first one', () => {
      api.updateEmployee.and.returnValue(of({}));
      c.openEdit({ ...CITRA, full_name: 'Citra', office_id: undefined });
      c.form.office_id = 1;
      c.save();
      expect(api.updateEmployee).toHaveBeenCalledOnceWith(5, { username: 'citra', full_name: 'Citra', office_id: 1 });
    });

    it('keeps the modal open with the gateway error on failure', () => {
      api.createEmployee.and.returnValue(throwError(() => ({ error: { error: 'username sudah dipakai' } })));
      fillNew();
      c.save();
      fixture.detectChanges();
      expect(c.saving()).toBeFalse();
      expect(c.modalOpen()).toBeTrue();
      expect(c.formError()).toBe('username sudah dipakai');
      expect(text()).toContain('username sudah dipakai');
    });

    it('falls back to a generic save error', () => {
      api.createEmployee.and.returnValue(throwError(() => undefined));
      fillNew();
      c.save();
      expect(c.formError()).toBe('Data karyawan belum tersimpan. Periksa isiannya, lalu coba lagi.');
    });

    it('ignores a second save while one is in flight', () => {
      api.createEmployee.and.returnValue(new Subject<any>());
      fillNew();
      c.save();
      c.save();
      expect(api.createEmployee).toHaveBeenCalledTimes(1);
      expect(c.saving()).toBeTrue();
    });
  });

  describe('delete', () => {
    let confirmSpy: jasmine.Spy;

    beforeEach(() => {
      create();
      confirmSpy = spyOn(window, 'confirm').and.returnValue(true);
    });

    it('never deletes a manager', () => {
      c.remove(MGR);
      expect(confirmSpy).not.toHaveBeenCalled();
      expect(api.deleteEmployee).not.toHaveBeenCalled();
    });

    it('deletes an employee through the employee endpoint', () => {
      api.deleteEmployee.and.returnValue(of({}));
      c.error.set('old');
      c.remove(BUDI);
      fixture.detectChanges();
      expect(confirmSpy).toHaveBeenCalledOnceWith(
        'Hapus Budi Santoso?\n\nRiwayat absensi dan cutinya ikut terhapus. Tindakan ini tidak bisa dibatalkan.');
      expect(api.deleteEmployee).toHaveBeenCalledOnceWith(3);
      expect(content.deleteInstructor).not.toHaveBeenCalled();
      expect(c.busyId()).toBeNull();
      expect(c.error()).toBe('');
      expect(c.employees().map(u => u.id)).toEqual([1, 2, 4, 5]);
      expect(rowOf('Budi Santoso')).toBeUndefined();
    });

    it('deletes an instructor through the instructor endpoint', () => {
      content.deleteInstructor.and.returnValue(of(undefined));
      c.remove(RUDI);
      const message = confirmSpy.calls.mostRecent().args[0] as string;
      expect(message).toContain('Hapus instruktur rudi?');
      expect(message).toContain('Instruktur yang masih atau pernah memegang murid tidak bisa dihapus.');
      expect(content.deleteInstructor).toHaveBeenCalledOnceWith(4);
      expect(api.deleteEmployee).not.toHaveBeenCalled();
      expect(c.employees().some(u => u.id === 4)).toBeFalse();
    });

    it('does nothing when the manager cancels', () => {
      confirmSpy.and.returnValue(false);
      c.remove(BUDI);
      expect(api.deleteEmployee).not.toHaveBeenCalled();
      expect(c.busyId()).toBeNull();
    });

    it('shows the gateway refusal and keeps the row', () => {
      content.deleteInstructor.and.returnValue(throwError(() => ({ error: { error: 'masih memegang murid' } })));
      c.remove(RUDI);
      expect(c.busyId()).toBeNull();
      expect(c.error()).toBe('masih memegang murid');
      expect(c.employees().length).toBe(5);
    });

    it('falls back to a generic delete error', () => {
      api.deleteEmployee.and.returnValue(throwError(() => ({})));
      c.remove(BUDI);
      expect(c.error()).toBe('Akun karyawan belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
    });

    it('ignores another delete while one is in flight', () => {
      api.deleteEmployee.and.returnValue(new Subject<any>());
      c.remove(BUDI);
      fixture.detectChanges();
      expect(c.busyId()).toBe(3);
      expect(rowOf('Budi Santoso').textContent).toContain('Menghapus…');
      c.remove(CITRA);
      expect(api.deleteEmployee).toHaveBeenCalledTimes(1);
      expect(confirmSpy).toHaveBeenCalledTimes(1);
    });
  });

  describe('display helpers', () => {
    beforeEach(() => create());

    it('displayName falls back to the username for a missing or blank full name', () => {
      expect(c.displayName(BUDI)).toBe('Budi Santoso');
      expect(c.displayName(RUDI)).toBe('rudi');
      expect(c.displayName(CITRA)).toBe('citra');
    });

    it('roleLabel translates known roles and passes unknown ones through', () => {
      expect(c.roleLabel('employee')).toBe('Pegawai');
      expect(c.roleLabel('instructor')).toBe('Instruktur');
      expect(c.roleLabel('manager')).toBe('Manajer');
      expect(c.roleLabel('admin' as any)).toBe('admin');
    });

    it('officeName prefers the preloaded office, then the list, then the id', () => {
      expect(c.officeName(ME)).toBe('Kantor Pusat');
      expect(c.officeName(MGR)).toBe('Cabang Gowa');
      expect(c.officeName(RUDI)).toBe('Cabang Lama (dihapus)');
      expect(c.officeName({ ...BUDI, office_id: 7 })).toBe('Kantor #7');
      expect(c.officeName(CITRA)).toBe('—');
    });

    it('dateText formats a date, dashes a missing one and passes garbage through', () => {
      const expected = new Date(BUDI.created_at).toLocaleDateString('id-ID', { day: 'numeric', month: 'short', year: 'numeric' });
      expect(c.dateText(BUDI.created_at)).toBe(expected);
      expect(c.dateText(undefined)).toBe('—');
      expect(c.dateText('')).toBe('—');
      expect(c.dateText('garbage')).toBe('garbage');
    });
  });
});
