import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { DomSanitizer, SafeResourceUrl } from '@angular/platform-browser';
import { AttendanceService } from '../../core/services/attendance.service';
import { AuthService, UserRole } from '../../core/services/auth.service';

/** One row of GET /api/admin/offices — models.OfficeLocation, snake_case. */
interface Office {
  id: number;
  name: string;
  address: string;
  latitude: number;
  longitude: number;
  allowed_radius_meters: number;
  /** "HH:MM", local (WITA) wall-clock time. Clocking in after it is late. */
  clock_in_time: string;
  is_active: boolean;
}

interface OfficeForm {
  name: string;
  address: string;
  latitude: number | null;
  longitude: number | null;
  allowed_radius_meters: number | null;
  clock_in_time: string;
}

/** The slice of GET /api/admin/employees this screen needs. */
interface StaffRow {
  id: number;
  username: string;
  full_name: string;
  role: UserRole;
  office_id?: number | null;
}

/** CreateOffice and AssignOfficeToManager both refuse a fifth office. */
const MAX_OFFICES_PER_MANAGER = 4;
const DEFAULT_RADIUS_METERS = 100;
const DEFAULT_CLOCK_IN = '08:00';

/**
 * Manager screen for office locations: where clock-in counts as "at the
 * office", how far from it, and from what time it counts as late. A clock-in
 * outside every radius is still recorded, just with no office and no
 * lateness check.
 *
 * Ported from absence_alip's office management. NYAMPE brought the gateway
 * endpoints and the AttendanceService methods across, but no screen called
 * them, so the radius every clock-in is judged against could only be changed
 * in the database.
 *
 * Every rule here is the gateway's: four offices per manager, the creator
 * assigned automatically, offices with attendance history undeletable, and
 * assigning offices to other managers reserved for super admins. The screen
 * only says so before the manager runs into it.
 */
@Component({
  selector: 'app-kantor',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './kantor.component.html',
  styleUrl: './kantor.component.css',
})
export class KantorComponent implements OnInit {
  private api = inject(AttendanceService);
  private auth = inject(AuthService);
  private sanitizer = inject(DomSanitizer);

  readonly maxOffices = MAX_OFFICES_PER_MANAGER;

  offices = signal<Office[]>([]);
  loading = signal(true);
  error = signal('');

  /** The caller's own assignments. For a regular manager this is the same
   *  set as `offices`; for a super admin `offices` is every office. */
  myOffices = signal<Office[]>([]);
  loadingMine = signal(true);

  /** Used for the per-office headcount and, for super admins, the manager
   *  picker. A failure here costs only those, so it does not block the page. */
  staff = signal<StaffRow[]>([]);

  modalOpen = signal(false);
  editing = signal<Office | null>(null);
  form: OfficeForm = this.blankForm();
  saving = signal(false);
  formError = signal('');

  locating = signal(false);
  locationNote = signal('');
  locationError = signal('');

  /** The row whose delete is in flight, so a double click cannot send two. */
  busyId = signal<number | null>(null);

  assign: { managerId: number | null; officeId: number | null } = { managerId: null, officeId: null };
  assignBusy = signal(false);
  assignError = signal('');
  assignNotice = signal('');

  myOfficeIds = computed(() => new Set(this.myOffices().map(o => o.id)));

  /** CreateOffice counts the creator's own assignments — a super admin's
   *  included — and refuses at four. */
  atLimit = computed(() => this.myOffices().length >= MAX_OFFICES_PER_MANAGER);

  managers = computed(() =>
    this.staff()
      .filter(s => s.role === 'manager')
      .sort((a, b) => this.personName(a).localeCompare(this.personName(b), 'id')));

  headcount = computed(() => {
    const counts = new Map<number, number>();
    for (const s of this.staff()) {
      if (s.office_id != null) counts.set(s.office_id, (counts.get(s.office_id) ?? 0) + 1);
    }
    return counts;
  });

  private mapCache: { key: string; url: SafeResourceUrl } | null = null;

  ngOnInit(): void {
    this.loadOffices();
    this.loadMyOffices();
    this.loadStaff();
  }

  loadOffices(): void {
    this.loading.set(true);
    this.api.getAllOffices().subscribe({
      next: r => {
        this.offices.set(r?.data ?? []);
        this.loading.set(false);
      },
      error: e => {
        this.loading.set(false);
        this.error.set(e?.error?.error || 'Daftar kantor tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
      },
    });
  }

  loadMyOffices(): void {
    this.loadingMine.set(true);
    this.api.getManagerOffices().subscribe({
      next: r => {
        this.myOffices.set(r?.data ?? []);
        this.loadingMine.set(false);
      },
      error: e => {
        this.loadingMine.set(false);
        this.error.set(e?.error?.error || 'Daftar kantor yang Anda kelola tidak bisa dimuat. Pilih Muat ulang untuk mencoba lagi.');
      },
    });
  }

  loadStaff(): void {
    this.api.getAllEmployees().subscribe({
      next: r => this.staff.set(r?.data ?? []),
      error: () => this.staff.set([]),
    });
  }

  reload(): void {
    this.error.set('');
    this.loadOffices();
    this.loadMyOffices();
    this.loadStaff();
  }

  isSuperAdmin(): boolean {
    return this.auth.isSuperAdmin();
  }

  // ── Create / edit ────────────────────────────

  openAdd(): void {
    this.editing.set(null);
    this.form = this.blankForm();
    this.resetModalMessages();
    this.modalOpen.set(true);
  }

  openEdit(o: Office): void {
    this.editing.set(o);
    this.form = {
      name: o.name,
      address: o.address ?? '',
      latitude: o.latitude,
      longitude: o.longitude,
      allowed_radius_meters: o.allowed_radius_meters,
      clock_in_time: (o.clock_in_time ?? '').slice(0, 5),
    };
    this.resetModalMessages();
    this.modalOpen.set(true);
  }

  closeModal(): void {
    if (this.saving()) return;
    this.modalOpen.set(false);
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

    const f = this.form;
    const payload = {
      name: f.name.trim(),
      address: f.address.trim(),
      latitude: f.latitude,
      longitude: f.longitude,
      allowed_radius_meters: f.allowed_radius_meters,
      // A time input can carry seconds; the column is varchar(5).
      clock_in_time: f.clock_in_time.slice(0, 5),
    };
    const editing = this.editing();
    const request$ = editing ? this.api.updateOffice(editing.id, payload) : this.api.createOffice(payload);

    request$.subscribe({
      next: () => {
        this.saving.set(false);
        this.modalOpen.set(false);
        this.loadOffices();
        // A new office is assigned to its creator, and an edit can rename or
        // re-time one already in "Kantor yang saya kelola" — either way that
        // list is stale.
        this.loadMyOffices();
      },
      error: e => {
        this.saving.set(false);
        this.formError.set(e?.error?.error || 'Data kantor belum tersimpan. Periksa isiannya, lalu coba lagi.');
      },
    });
  }

  // ── Location ─────────────────────────────────

  /**
   * Fills the coordinates from this device. Only as good as the device: a
   * laptop without GPS locates by network and can be kilometres out, so the
   * reported accuracy is shown next to the radius it has to fit inside.
   */
  useMyLocation(): void {
    this.locationNote.set('');
    this.locationError.set('');
    if (!('geolocation' in navigator)) {
      this.locationError.set('Browser ini tidak mendukung lokasi. Isi koordinat secara manual.');
      return;
    }
    this.locating.set(true);
    // The fix can take ten seconds. By then the modal may be closed, or open
    // on another office: its coordinates must not land in that form, where a
    // save would move the wrong office.
    const target = this.form;
    const stale = () => this.form !== target || !this.modalOpen();
    navigator.geolocation.getCurrentPosition(
      pos => {
        if (stale()) {
          this.locating.set(false);
          return;
        }
        this.form.latitude = Number(pos.coords.latitude.toFixed(7));
        this.form.longitude = Number(pos.coords.longitude.toFixed(7));
        const accuracy = Math.round(pos.coords.accuracy);
        const radius = this.form.allowed_radius_meters ?? 0;
        this.locationNote.set(
          accuracy > radius && radius > 0
            ? `Akurasi ±${accuracy} m — lebih besar dari radius ${radius} m. Periksa titiknya di peta dan koreksi bila perlu.`
            : `Lokasi terisi (akurasi ±${accuracy} m). Periksa titiknya di peta.`,
        );
        this.locating.set(false);
      },
      err => {
        if (stale()) {
          this.locating.set(false);
          return;
        }
        this.locationError.set(
          err.code === err.PERMISSION_DENIED
            ? 'Izin lokasi ditolak. Aktifkan izin lokasi untuk situs ini di browser, atau isi koordinat secara manual.'
            : err.code === err.TIMEOUT
              ? 'Waktu habis saat mengambil lokasi. Coba lagi.'
              : 'Lokasi tidak tersedia. Isi koordinat secara manual.',
        );
        this.locating.set(false);
      },
      { enableHighAccuracy: true, timeout: 10000, maximumAge: 0 },
    );
  }

  /**
   * The embed URL for the form's map preview, or null while the coordinates
   * are not a real point.
   *
   * Cached by coordinate: [src] compares by identity, and a fresh
   * SafeResourceUrl on every change detection would reload the iframe on
   * every keystroke anywhere in the form. Bypassing the sanitizer is safe
   * because only two validated numbers reach the URL.
   */
  previewUrl(): SafeResourceUrl | null {
    const { latitude, longitude } = this.form;
    if (!this.validCoords(latitude, longitude)) return null;
    const key = `${latitude},${longitude}`;
    if (this.mapCache?.key !== key) {
      this.mapCache = {
        key,
        url: this.sanitizer.bypassSecurityTrustResourceUrl(
          `https://maps.google.com/maps?q=${key}&z=17&output=embed`,
        ),
      };
    }
    return this.mapCache.url;
  }

  mapsUrl(o: Office): string {
    return `https://www.google.com/maps?q=${o.latitude},${o.longitude}`;
  }

  // ── Delete ───────────────────────────────────

  /**
   * DeleteOffice is a soft delete with no undo endpoint: the office leaves
   * every list and every manager loses it. Its employees keep pointing at it,
   * which takes them out of their manager's lists — hence the headcount in
   * the warning.
   */
  remove(o: Office): void {
    if (this.busyId()) return;
    const people = this.headcount().get(o.id) ?? 0;
    const peopleNote = people
      ? `\n\n${people} akun masih terdaftar di kantor ini. Kantor yang masih punya karyawan tidak bisa ` +
        `dihapus, jadi pindahkan dulu akun-akun itu ke kantor lain di Manajemen karyawan.`
      : '';
    if (!confirm(`Hapus kantor "${o.name}"?\n\nKantor yang sudah punya riwayat absensi tidak bisa dihapus.${peopleNote}`)) {
      return;
    }

    this.busyId.set(o.id);
    this.error.set('');
    this.api.deleteOffice(o.id).subscribe({
      next: () => {
        this.busyId.set(null);
        this.offices.update(list => list.filter(x => x.id !== o.id));
        this.loadMyOffices();
      },
      error: e => {
        this.busyId.set(null);
        this.error.set(e?.error?.error || 'Kantor belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  // ── Assignment (super admin) ─────────────────

  /**
   * The gateway has no endpoint listing another manager's offices, so this
   * panel cannot show who manages what. It acts, and reports what the gateway
   * answered: already assigned, at four, or down to their last office.
   */
  changeAssignment(action: 'assign' | 'unassign'): void {
    const { managerId, officeId } = this.assign;
    if (this.assignBusy() || managerId == null || officeId == null) return;
    this.assignBusy.set(true);
    this.assignError.set('');
    this.assignNotice.set('');

    const body = { manager_id: managerId, office_id: officeId };
    const request$ = action === 'assign' ? this.api.assignOffice(body) : this.api.unassignOffice(body);
    const manager = this.managers().find(m => m.id === managerId);
    const office = this.offices().find(o => o.id === officeId);

    request$.subscribe({
      next: () => {
        this.assignBusy.set(false);
        const who = manager ? this.personName(manager) : 'manajer';
        const what = office?.name ?? 'kantor';
        this.assignNotice.set(action === 'assign'
          ? `${what} sekarang dikelola ${who}.`
          : `${what} tidak lagi dikelola ${who}.`);
        if (managerId === this.auth.currentUser()?.id) this.loadMyOffices();
      },
      error: e => {
        this.assignBusy.set(false);
        this.assignError.set(e?.error?.error || 'Penugasan kantor belum berubah. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  // ── Display helpers ──────────────────────────

  personName(p: StaffRow): string {
    return p.full_name?.trim() || p.username;
  }

  coordText(o: Office): string {
    return `${Number(o.latitude).toFixed(6)}, ${Number(o.longitude).toFixed(6)}`;
  }

  radiusText(meters: number): string {
    return `${Number(meters).toLocaleString('id-ID', { maximumFractionDigits: 0 })} m`;
  }

  // ── Internals ────────────────────────────────

  private blankForm(): OfficeForm {
    return {
      name: '',
      address: '',
      latitude: null,
      longitude: null,
      allowed_radius_meters: DEFAULT_RADIUS_METERS,
      clock_in_time: DEFAULT_CLOCK_IN,
    };
  }

  private resetModalMessages(): void {
    this.formError.set('');
    this.locationNote.set('');
    this.locationError.set('');
  }

  /**
   * Zero is refused for either coordinate: CreateOffice binds both as
   * `required`, which rejects 0 with an English validator dump. A real office
   * sits exactly on 0 practically never; an untouched field always does.
   */
  private validCoords(lat: number | null, lng: number | null): boolean {
    return typeof lat === 'number' && typeof lng === 'number'
      && Number.isFinite(lat) && Number.isFinite(lng)
      && lat !== 0 && lng !== 0
      && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180;
  }

  /** The same rules the gateway's validateOffice applies to a create and an
   *  edit, checked here first so the manager sees them before the round trip. */
  private validate(): string {
    const f = this.form;
    if (!f.name.trim()) return 'Nama kantor wajib diisi.';
    if (f.name.trim().length > 100) return 'Nama kantor maksimal 100 karakter.';
    if (f.address.trim().length > 255) return 'Alamat maksimal 255 karakter.';
    if (!this.validCoords(f.latitude, f.longitude)) {
      return 'Isi latitude (-90 sampai 90) dan longitude (-180 sampai 180) kantor, atau pilih "Gunakan lokasi saya".';
    }
    if (f.allowed_radius_meters == null || !(f.allowed_radius_meters > 0)) {
      return 'Radius harus lebih dari 0 meter.';
    }
    if (!/^([01]\d|2[0-3]):[0-5]\d/.test(f.clock_in_time ?? '')) {
      return 'Isi jam masuk dengan format JJ:MM.';
    }
    return '';
  }
}
