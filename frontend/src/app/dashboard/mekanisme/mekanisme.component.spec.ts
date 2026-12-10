import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { MekanismeComponent } from './mekanisme.component';
import { ApiService } from '../../core/services/api.service';
import { Mechanism } from '../../core/models/mechanism.model';

const MECHS: Mechanism[] = [
  { id: 1, requirementName: 'Surat Keterangan Sehat', issuingBody: 'Puskesmas', cost: 50000, notes: 'Berlaku 1 bulan' },
  { id: 2, requirementName: 'Tes Psikologi', issuingBody: 'Satpas', cost: 0, notes: '' },
];

const httpErr = (msg?: string) =>
  throwError(() => (msg ? { status: 500, error: { error: msg } } : { status: 500, error: null }));

describe('MekanismeComponent', () => {
  let api: jasmine.SpyObj<ApiService>;
  let fixture: ComponentFixture<MekanismeComponent>;
  let c: MekanismeComponent;
  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';

  function create(read: any = of(MECHS.map(m => ({ ...m })))) {
    api.getMechanismsForAdmin.and.returnValue(read);
    fixture = TestBed.createComponent(MekanismeComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', [
      'getMechanismsForAdmin', 'createMechanism', 'updateMechanism', 'deleteMechanism',
    ]);
    TestBed.configureTestingModule({
      imports: [MekanismeComponent],
      providers: [{ provide: ApiService, useValue: api }],
    });
  });

  it('reads the steps without a fallback and renders them in order', () => {
    create();
    expect(api.getMechanismsForAdmin).toHaveBeenCalledTimes(1);
    expect(c.mechanisms.length).toBe(2);
    const rows = fixture.nativeElement.querySelectorAll('tbody tr');
    expect(rows.length).toBe(2);
    expect(rows[0].textContent).toContain('Surat Keterangan Sehat');
    expect(rows[1].textContent).toContain('Gratis');
    expect(rows[1].textContent).toContain('—');
  });

  it('treats a null read as no steps', () => {
    create(of(null));
    expect(c.mechanisms).toEqual([]);
  });

  it('a failed read shows the server error, not sample rows', () => {
    create(httpErr('DB mati'));
    expect(c.mechanisms).toEqual([]);
    expect(c.loadError).toBe('DB mati');
    expect(text()).toContain('DB mati');
  });

  it('a failed read without a message shows the generic load error', () => {
    create(httpErr());
    expect(c.loadError).toBe('Gagal memuat langkah SIM. Muat ulang halaman untuk mencoba lagi.');
  });

  it('formatPrice says Gratis for zero and formats rupiah otherwise', () => {
    create();
    expect(c.formatPrice(0)).toBe('Gratis');
    expect(c.formatPrice(50000)).toMatch(/^Rp\s?50\.000$/);
  });

  it('openAddModal starts a blank step with zero cost', () => {
    create();
    c.error = 'old';
    c.openAddModal();
    expect(c.editingMechanism).toBeNull();
    expect(c.error).toBe('');
    expect(c.formData).toEqual({ cost: 0 });
    expect(c.isModalOpen).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Tambah langkah');
  });

  it('openEditModal copies the row, and closeModal closes it', () => {
    create();
    (fixture.nativeElement.querySelector('.btn-icon.edit') as HTMLElement).click();
    expect(c.editingMechanism).toEqual(MECHS[0]);
    expect(c.formData).toEqual(MECHS[0]);
    expect(c.formData).not.toBe(c.editingMechanism as any);
    fixture.detectChanges();
    expect(text()).toContain('Ubah langkah');
    (fixture.nativeElement.querySelector('.close-btn') as HTMLElement).click();
    expect(c.isModalOpen).toBeFalse();
  });

  it('creates with id 0, then closes and re-reads the table', () => {
    create();
    api.createMechanism.and.returnValue(of({ ...MECHS[0], id: 3 }));
    c.openAddModal();
    c.formData = { requirementName: 'Ujian Teori', issuingBody: 'Satpas', cost: 100000, notes: '' };
    c.saveMechanism();
    expect(api.createMechanism).toHaveBeenCalledOnceWith({
      requirementName: 'Ujian Teori', issuingBody: 'Satpas', cost: 100000, notes: '', id: 0,
    });
    expect(c.saving).toBeFalse();
    expect(c.isModalOpen).toBeFalse();
    expect(api.getMechanismsForAdmin).toHaveBeenCalledTimes(2);
  });

  it('updates the edited row merged with the form', () => {
    create();
    api.updateMechanism.and.returnValue(of(MECHS[0]));
    c.openEditModal(MECHS[0]);
    c.formData.cost = 75000;
    c.saveMechanism();
    expect(api.updateMechanism).toHaveBeenCalledOnceWith({ ...MECHS[0], cost: 75000 });
    expect(api.createMechanism).not.toHaveBeenCalled();
    expect(c.isModalOpen).toBeFalse();
  });

  it('ignores a second save while one is in flight', () => {
    create();
    const pending = new Subject<Mechanism>();
    api.createMechanism.and.returnValue(pending);
    c.openAddModal();
    c.saveMechanism();
    c.saveMechanism();
    expect(api.createMechanism).toHaveBeenCalledTimes(1);
    expect(c.saving).toBeTrue();
    fixture.detectChanges();
    expect(text()).toContain('Menyimpan…');
  });

  it('a failed save keeps the modal open with the server error and does not touch the table', () => {
    create();
    api.updateMechanism.and.returnValue(httpErr('Biaya tidak valid'));
    c.openEditModal(MECHS[0]);
    c.formData.cost = -1;
    c.saveMechanism();
    expect(c.saving).toBeFalse();
    expect(c.isModalOpen).toBeTrue();
    expect(c.error).toBe('Biaya tidak valid');
    expect(c.mechanisms[0].cost).toBe(50000);
    expect(api.getMechanismsForAdmin).toHaveBeenCalledTimes(1);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.modal-body .form-error').textContent).toContain('Biaya tidak valid');
  });

  it('a failed save without a message shows the generic error', () => {
    create();
    api.createMechanism.and.returnValue(httpErr());
    c.openAddModal();
    c.saveMechanism();
    expect(c.error).toBe('Langkah belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
  });

  it('a delete that is not confirmed does nothing', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(false);
    c.deleteMechanism(1);
    expect(api.deleteMechanism).not.toHaveBeenCalled();
  });

  it('a confirmed delete removes the row once the gateway accepts it', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteMechanism.and.returnValue(of(undefined));
    c.loadError = 'old';
    (fixture.nativeElement.querySelector('.btn-icon.delete') as HTMLElement).click();
    expect(api.deleteMechanism).toHaveBeenCalledOnceWith(1);
    expect(c.loadError).toBe('');
    expect(c.mechanisms.map(m => m.id)).toEqual([2]);
  });

  it('a failed delete keeps the row and shows the error', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteMechanism.and.returnValue(httpErr('Dipakai'));
    c.deleteMechanism(1);
    expect(c.mechanisms.length).toBe(2);
    expect(c.loadError).toBe('Dipakai');
    api.deleteMechanism.and.returnValue(httpErr());
    c.deleteMechanism(1);
    expect(c.loadError).toBe('Langkah belum terhapus. Periksa koneksi Anda, lalu coba lagi.');
  });

  it('a successful reload clears an earlier failure', () => {
    create();
    spyOn(window, 'confirm').and.returnValue(true);
    api.deleteMechanism.and.returnValue(httpErr('Dipakai'));
    c.deleteMechanism(1);
    expect(c.loadError).toBe('Dipakai');
    api.createMechanism.and.returnValue(of({ ...MECHS[0], id: 3 }));
    c.openAddModal();
    c.formData = { requirementName: 'Ujian Teori', issuingBody: 'Satpas', cost: 0, notes: '' };
    c.saveMechanism();
    expect(c.loadError).toBe('');
  });
});
