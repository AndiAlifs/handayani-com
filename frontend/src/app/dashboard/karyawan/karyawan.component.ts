import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { BUSINESS_TIME_ZONE } from '../../core/utils/business-time';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Observable } from 'rxjs';
import { AttendanceService } from '../../core/services/attendance.service';
import { ApiService } from '../../core/services/api.service';
import { AuthService, UserRole } from '../../core/services/auth.service';

type RoleFilter = UserRole | 'all';

interface OfficeRef {
  id: number;
  name: string;
  is_active?: boolean;
}

/** One row of GET /api/admin/employees — models.User, snake_case. */
interface Employee {
  id: number;
  username: string;
  full_name: string;
  role: UserRole;
  is_super_admin: boolean;
  office_id?: number | null;
  /** Preloaded by the gateway; absent when the user has no office. */
  office?: OfficeRef | null;
  created_at: string;
}

interface EmployeeForm {
  username: string;
  full_name: string;
  password: string;
  role: UserRole;
  office_id: number | null;
}

const ROLE_LABELS: Record<UserRole, string> = {
  employee: 'Pegawai',
  instructor: 'Instruktur',
  manager: 'Manajer',
};

/** CreateEmployeeInput binds min=6. The update binds no minimum at all, so
 *  this screen holds a changed password to the same rule itself. */
const MIN_PASSWORD = 6;

/**
 * Manager screen for staff accounts: employees, instructors and managers.
 *
 * Ported from absence_alip's manager dashboard. The gateway endpoints and the
 * AttendanceService methods came across with NYAMPE, but no screen called
 * them, so a new employee could only be created from the database.
 *
 * The list is office-scoped by the gateway: a super admin sees everyone, a
 * regular manager only users whose office is one they manage. Every
 * permission rule lives there too — this screen only mirrors the ones a
 * manager would otherwise discover by being refused.
 */
@Component({
  selector: 'app-karyawan',
  standalone: true,
  imports: [CommonModule, FormsModule, RouterLink],
  templateUrl: './karyawan.component.html',
  styleUrl: './karyawan.component.css',
})
export class KaryawanComponent implements OnInit {
  private api = inject(AttendanceService);
  private content = inject(ApiService);
  private auth = inject(AuthService);

  readonly roles: UserRole[] = ['employee', 'instructor', 'manager'];
  readonly minPassword = MIN_PASSWORD;

  employees = signal<Employee[]>([]);
  offices = signal<OfficeRef[]>([]);
  loading = signal(true);
  error = signal('');

  search = signal('');
  roleFilter = signal<RoleFilter>('all');

  modalOpen = signal(false);
  editing = signal<Employee | null>(null);
  form: EmployeeForm = this.blankForm();
  saving = signal(false);
  formError = signal('');

  /** The row whose delete is in flight, so a double click cannot send two. */
  busyId = signal<number | null>(null);

  currentUserId = computed(() => this.auth.currentUser()?.id ?? null);

  roleCount = computed(() => {
    const counts: Record<UserRole, number> = { employee: 0, instructor: 0, manager: 0 };
    for (const u of this.employees()) {
      if (u.role in counts) counts[u.role]++;
    }
    return counts;
  });

  filtered = computed(() => {
    const q = this.search().trim().toLowerCase();
    const role = this.roleFilter();
    return this.employees()
      .filter(u => role === 'all' || u.role === role)
      .filter(u => !q
        || u.username.toLowerCase().includes(q)
        || (u.full_name ?? '').toLowerCase().includes(q))
      .sort((a, b) => this.displayName(a).localeCompare(this.displayName(b), 'id'));
  });

  /**
   * How long a staff login lasts before it must sign in again. Lives here
   * because it is an account setting: Login reads it for every role. Only a
   * super admin may change it; everyone else sees the current value.
   */
  loginHours: number | null = null;
  loginHoursError = signal('');
  loginHoursNotice = signal('');
  savingLoginHours = signal(false);

  ngOnInit(): void {
    this.loadEmployees();
    this.loadOffices();
    this.loadLoginHours();
  }

  private loadLoginHours(): void {
    this.api.getSessionDuration().subscribe({
      next: r => {
        const hours = Number(r?.setting_value);
        this.loginHours = Number.isFinite(hours) && hours > 0 ? hours : null;
      },
      error: e => this.loginHoursError.set(e?.error?.error || 'Durasi login tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.'),
    });
  }

  saveLoginHours(): void {
    if (this.savingLoginHours() || !this.isSuperAdmin()) return;
    const hours = Number(this.loginHours);
    // The gateway's own bounds (UpdateSessionDuration).
    if (!Number.isInteger(hours) || hours < 1 || hours > 168) {
      this.loginHoursError.set('Isi durasi login dengan angka bulat dari 1 sampai 168 jam.');
      return;
    }
    this.savingLoginHours.set(true);
    this.loginHoursError.set('');
    this.loginHoursNotice.set('');
    this.api.updateSessionDuration({ duration_hours: hours }).subscribe({
      next: () => {
        this.savingLoginHours.set(false);
        this.loginHoursNotice.set('Tersimpan. Berlaku untuk login berikutnya.');
      },
      error: e => {
        this.savingLoginHours.set(false);
        this.loginHoursError.set(e?.error?.error || 'Durasi login belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  loadEmployees(): void {
    this.loading.set(true);
    this.api.getAllEmployees().subscribe({
      next: r => {
        this.employees.set(r?.data ?? []);
        this.loading.set(false);
      },
      error: e => {
        this.loading.set(false);
        this.error.set(e?.error?.error || 'Daftar karyawan tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
      },
    });
  }

  /** Super admin: every active office. Regular manager: only the ones they
   *  manage — the same set the gateway lets them assign an employee to. */
  loadOffices(): void {
    this.api.getAllOffices().subscribe({
      next: r => this.offices.set(r?.data ?? []),
      error: e => this.error.set(e?.error?.error || 'Daftar kantor tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.'),
    });
  }

  reload(): void {
    this.error.set('');
    this.loadEmployees();
    this.loadOffices();
  }

  isSuperAdmin(): boolean {
    return this.auth.isSuperAdmin();
  }

  // ── Create / edit ────────────────────────────

  openAdd(): void {
    this.editing.set(null);
    this.formError.set('');
    this.form = this.blankForm();
    this.modalOpen.set(true);
  }

  openEdit(u: Employee): void {
    this.editing.set(u);
    this.formError.set('');
    this.form = {
      username: u.username,
      full_name: u.full_name ?? '',
      password: '',
      role: u.role,
      office_id: u.office_id ?? null,
    };
    this.modalOpen.set(true);
  }

  closeModal(): void {
    if (this.saving()) return;
    this.modalOpen.set(false);
  }

  /**
   * Only a super admin may change a role — UpdateEmployee answers 403
   * otherwise. Your own role is locked even for a super admin: demoting
   * yourself out of manager locks you out of this screen with no way back.
   */
  roleLocked(): boolean {
    const u = this.editing();
    if (!u) return false;
    return !this.isSuperAdmin() || u.id === this.currentUserId();
  }

  roleLockReason(): string {
    const u = this.editing();
    if (!u) return '';
    if (!this.isSuperAdmin()) return 'Hanya super admin yang dapat mengubah peran.';
    if (u.id === this.currentUserId()) return 'Peran akun Anda sendiri tidak dapat diubah di sini.';
    return '';
  }

  /**
   * The empty office choice. The gateway has no way to clear an office (a
   * missing office_id means "unchanged"), so it is offered only where empty
   * is the truth: an account that has none yet, or a manager with no office
   * to give.
   */
  showNoOfficeOption(): boolean {
    const u = this.editing();
    return u ? u.office_id == null : !this.offices().length;
  }

  /** An account can sit in an office this list no longer carries — one that
   *  was deleted (offices are soft-deleted). Kept as a disabled option so the
   *  select shows the truth instead of going blank. */
  missingCurrentOffice(): OfficeRef | null {
    const u = this.editing();
    if (!u || u.office_id == null) return null;
    if (this.offices().some(o => o.id === u.office_id)) return null;
    return u.office ?? { id: u.office_id, name: `Kantor #${u.office_id}` };
  }

  save(): void {
    if (this.saving()) return;
    const problem = this.validate();
    if (problem) {
      this.formError.set(problem);
      return;
    }
    this.saving.set(true);
    this.formError.set('');

    const editing = this.editing();
    const request$ = editing
      ? this.api.updateEmployee(editing.id, this.updatePayload(editing))
      : this.api.createEmployee(this.createPayload());

    request$.subscribe({
      next: () => {
        this.saving.set(false);
        this.modalOpen.set(false);
        this.loadEmployees();
      },
      error: e => {
        this.saving.set(false);
        this.formError.set(e?.error?.error || 'Data karyawan belum tersimpan. Periksa isiannya, lalu coba lagi.');
      },
    });
  }

  // ── Delete ───────────────────────────────────

  /**
   * Managers are never deletable here (DeleteEmployee refuses), so the button
   * is not rendered for them.
   *
   * An instructor goes through DELETE /api/instructors/:id instead of the
   * employee endpoint. DeleteEmployee knows nothing about instructors: it
   * leaves the profile, schedule and course mapping behind, and an instructor
   * who ever held a student fails on the students foreign key with a bare
   * "Failed to delete employee". DeleteInstructor checks for students first
   * and says why it refuses.
   */
  remove(u: Employee): void {
    if (u.role === 'manager' || this.busyId()) return;
    const name = this.displayName(u);
    const message = u.role === 'instructor'
      ? `Hapus instruktur ${name}?\n\nProfil, jadwal, serta riwayat absensi dan cutinya ikut terhapus. ` +
        `Instruktur yang masih atau pernah memegang murid tidak bisa dihapus. Tindakan ini tidak bisa dibatalkan.`
      : `Hapus ${name}?\n\nRiwayat absensi dan cutinya ikut terhapus. Tindakan ini tidak bisa dibatalkan.`;
    if (!confirm(message)) return;

    this.busyId.set(u.id);
    this.error.set('');
    const request$: Observable<unknown> = u.role === 'instructor'
      ? this.content.deleteInstructor(u.id)
      : this.api.deleteEmployee(u.id);

    request$.subscribe({
      next: () => {
        this.busyId.set(null);
        this.employees.update(list => list.filter(x => x.id !== u.id));
      },
      error: e => {
        this.busyId.set(null);
        this.error.set(e?.error?.error || 'Akun karyawan belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  // ── Display helpers ──────────────────────────

  displayName(u: Employee): string {
    return u.full_name?.trim() || u.username;
  }

  roleLabel(role: UserRole): string {
    return ROLE_LABELS[role] ?? role;
  }

  officeName(u: Employee): string {
    const office = u.office ?? this.offices().find(o => o.id === u.office_id);
    if (!office) return u.office_id != null ? `Kantor #${u.office_id}` : '—';
    return office.is_active === false ? `${office.name} (dihapus)` : office.name;
  }

  dateText(value: string | undefined): string {
    if (!value) return '—';
    const d = new Date(value);
    if (Number.isNaN(d.getTime())) return value;
    return d.toLocaleDateString('id-ID', { day: 'numeric', month: 'short', year: 'numeric', timeZone: BUSINESS_TIME_ZONE });
  }

  // ── Internals ────────────────────────────────

  /** A new account lands in the first office on offer. Left empty, the
   *  gateway would put it in the acting manager's first office anyway — a
   *  visible default is better than a silent one. */
  private blankForm(): EmployeeForm {
    return {
      username: '',
      full_name: '',
      password: '',
      role: 'employee',
      office_id: this.offices()[0]?.id ?? null,
    };
  }

  /**
   * Roles this manager may assign in the form. A regular manager cannot mint
   * a manager — CreateEmployee answers 403 — so the option is not offered.
   * On edit, the account's current role stays listed so the select shows it.
   */
  roleOptions(): UserRole[] {
    if (this.isSuperAdmin()) return this.roles;
    const current = this.editing()?.role;
    return this.roles.filter(r => r !== 'manager' || r === current);
  }

  /**
   * Whether this manager may open another account for editing. Manager and
   * super-admin accounts are a super admin's to change (their own excepted):
   * the gateway refuses the rest, since a password reset there would let one
   * manager sign in as another.
   */
  canEdit(u: Employee): boolean {
    if (this.isSuperAdmin() || u.id === this.currentUserId()) return true;
    return u.role !== 'manager' && !u.is_super_admin;
  }

  private validate(): string {
    const f = this.form;
    if (!f.username.trim()) return 'Username wajib diisi.';
    // Required on edit too: the gateway reads an empty name as "unchanged",
    // so clearing it saved nothing and the old name came back.
    if (this.editing() && !f.full_name.trim()) return 'Nama lengkap wajib diisi.';
    if (/\s/.test(f.username.trim())) return 'Username tidak boleh mengandung spasi.';
    if (!this.editing() && !f.password) return 'Kata sandi wajib diisi untuk akun baru.';
    if (f.password && f.password.length < MIN_PASSWORD) {
      return `Kata sandi minimal ${MIN_PASSWORD} karakter.`;
    }
    if (!this.roleOptions().includes(f.role)) return 'Pilih peran.';
    return '';
  }

  private createPayload(): Record<string, unknown> {
    const f = this.form;
    const d: Record<string, unknown> = {
      username: f.username.trim(),
      full_name: f.full_name.trim(),
      password: f.password,
      role: f.role,
    };
    if (f.office_id != null) d['office_id'] = f.office_id;
    return d;
  }

  /**
   * Sends only what changed where it matters. Role: the gateway 403s any role
   * that differs, so an untouched one is left out. Office: re-sending the
   * current one would be re-validated as active, and an account still in a
   * deleted office would then fail to save at all.
   */
  private updatePayload(u: Employee): Record<string, unknown> {
    const f = this.form;
    const d: Record<string, unknown> = {
      username: f.username.trim(),
      full_name: f.full_name.trim(),
    };
    if (f.password) d['password'] = f.password;
    if (f.role !== u.role) d['role'] = f.role;
    if (f.office_id != null && f.office_id !== (u.office_id ?? null)) d['office_id'] = f.office_id;
    return d;
  }
}
