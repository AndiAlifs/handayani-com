import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { NotifikasiComponent, NotificationSetting } from './notifikasi.component';
import { AttendanceService } from '../../core/services/attendance.service';

const setting = (type: string, extra: Partial<NotificationSetting> = {}): NotificationSetting => ({
  type,
  label: `Label ${type}`,
  description: `Desc ${type}`,
  audience: 'student',
  trigger: 'event',
  placeholders: ['{murid}', '{jam}'],
  usesLeadTime: false,
  defaultLeadMinutes: 0,
  sendsQr: false,
  defaultTemplate: `Default ${type}`,
  enabled: false,
  templateText: `Template ${type}`,
  leadTimeMinutes: 0,
  ...extra,
});

const ITEMS: NotificationSetting[] = [
  setting('welcome', { sendsQr: true, enabled: true }),
  setting('lesson_reminder', { audience: 'instructor', trigger: 'schedule', usesLeadTime: true, leadTimeMinutes: 60 }),
  setting('daily_schedule', { audience: 'instructor', trigger: 'schedule', usesLeadTime: true, leadTimeMinutes: 450 }),
  setting('quota_low', { usesLeadTime: true, leadTimeMinutes: 2 }),
  setting('lead_welcome', { audience: 'lead' }),
];

describe('NotifikasiComponent', () => {
  let api: jasmine.SpyObj<AttendanceService>;
  let fixture: ComponentFixture<NotifikasiComponent>;
  let c: NotifikasiComponent;

  const el = () => fixture.nativeElement as HTMLElement;
  const text = () => el().textContent ?? '';
  const card = (type: string) =>
    Array.from(el().querySelectorAll<HTMLElement>('.notif-card'))
      .find(s => s.querySelector('h2')?.textContent?.trim() === `Label ${type}`)!;
  const buttonIn = (root: HTMLElement, label: string) =>
    Array.from(root.querySelectorAll('button')).find(b => b.textContent?.trim() === label) as HTMLButtonElement;

  function create(init = true) {
    fixture = TestBed.createComponent(NotifikasiComponent);
    c = fixture.componentInstance;
    if (init) fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'listNotifications', 'updateNotification',
      // The two embedded panels share the service.
      'getSendPolicy', 'updateSendPolicy', 'listOptOuts', 'createOptOut', 'deleteOptOut',
      'getAIConfig', 'updateAIConfig', 'resetAIConfig', 'testAIConfig',
    ]);
    api.listNotifications.and.returnValue(of({ data: ITEMS.map(i => ({ ...i })) }));
    api.getSendPolicy.and.returnValue(of({ data: null }));
    api.listOptOuts.and.returnValue(of({ data: [] }));
    api.getAIConfig.and.returnValue(of({ data: null }));

    TestBed.configureTestingModule({
      imports: [NotifikasiComponent],
      providers: [{ provide: AttendanceService, useValue: api }],
    });
  });

  describe('loading', () => {
    it('renders a card per server-side type, with audience, trigger and QR badges, plus both panels', () => {
      create();

      expect(api.listNotifications).toHaveBeenCalledTimes(1);
      expect(c.loading()).toBeFalse();
      expect(c.items().map(i => i.type)).toEqual(ITEMS.map(i => i.type));
      expect(el().querySelectorAll('.notif-card').length).toBe(5);

      const welcome = card('welcome');
      expect(welcome.classList).toContain('is-on');
      expect(welcome.textContent).toContain('Murid');
      expect(welcome.textContent).toContain('Otomatis saat kejadian');
      expect(welcome.textContent).toContain('+ QR');
      expect(welcome.textContent).toContain('Template welcome');

      const reminder = card('lesson_reminder');
      expect(reminder.textContent).toContain('Instruktur');
      expect(reminder.textContent).toContain('Terjadwal');
      expect(reminder.textContent).toContain('Kirim berapa menit sebelumnya: 60 menit');
      expect(reminder.textContent).not.toContain('+ QR');

      expect(card('daily_schedule').textContent).toContain('Jam kirim: 07:30');
      expect(card('quota_low').textContent).toContain('Ambang sisa kuota (jam): 2 jam');
      expect(card('lead_welcome').textContent).toContain('Calon murid');

      // The throttle and AI panels are part of the page.
      expect(el().querySelector('app-batas-kirim')).not.toBeNull();
      expect(el().querySelector('app-asisten-ai')).not.toBeNull();
      expect(text()).toContain('Batas pengiriman WhatsApp');
      expect(text()).toContain('Asisten AI');
    });

    it('shows "Memuat…" until the list arrives', () => {
      const pending = new Subject<any>();
      api.listNotifications.and.returnValue(pending.asObservable());
      create();
      expect(c.loading()).toBeTrue();
      expect(text()).toContain('Memuat…');
      expect(text()).not.toContain('Belum ada jenis notifikasi');

      pending.next({ data: [] });
      fixture.detectChanges();
      expect(c.loading()).toBeFalse();
      expect(text()).not.toContain('Memuat…');
      expect(text()).toContain('Belum ada jenis notifikasi yang tersedia.');
    });

    it('treats a missing data field or a null body as an empty list', () => {
      api.listNotifications.and.returnValue(of({}));
      create();
      expect(c.items()).toEqual([]);

      api.listNotifications.and.returnValue(of(null));
      c.load();
      expect(c.items()).toEqual([]);
      expect(c.loading()).toBeFalse();
    });

    it('shows an error when the list cannot be loaded', () => {
      api.listNotifications.and.returnValue(throwError(() => ({ status: 500 })));
      create();
      expect(c.loading()).toBeFalse();
      expect(c.error()).toBe('Daftar notifikasi tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
      expect(el().querySelector('.form-error')?.textContent).toContain('Daftar notifikasi tidak bisa dimuat');
    });
  });

  describe('labels', () => {
    beforeEach(() => create(false));

    it('audienceLabel', () => {
      expect(c.audienceLabel('instructor')).toBe('Instruktur');
      expect(c.audienceLabel('lead')).toBe('Calon murid');
      expect(c.audienceLabel('student')).toBe('Murid');
      expect(c.audienceLabel('anything')).toBe('Murid');
    });

    it('triggerLabel', () => {
      expect(c.triggerLabel('schedule')).toBe('Terjadwal');
      expect(c.triggerLabel('event')).toBe('Otomatis saat kejadian');
    });

    it('leadLabel, leadSuffix and isTimeField depend on the type', () => {
      const q = setting('quota_low');
      const d = setting('daily_schedule');
      const r = setting('lesson_reminder');
      expect([c.leadLabel(q), c.leadLabel(d), c.leadLabel(r)])
        .toEqual(['Ambang sisa kuota (jam)', 'Jam kirim', 'Kirim berapa menit sebelumnya']);
      expect([c.leadSuffix(q), c.leadSuffix(d), c.leadSuffix(r)]).toEqual(['jam', '', 'menit']);
      expect([c.isTimeField(q), c.isTimeField(d), c.isTimeField(r)]).toEqual([false, true, false]);
    });

    it('leadDisplay shows minutes as-is, but daily_schedule as HH:MM', () => {
      expect(c.leadDisplay(setting('lesson_reminder', { leadTimeMinutes: 90 }))).toBe('90');
      expect(c.leadDisplay(setting('daily_schedule', { leadTimeMinutes: 0 }))).toBe('00:00');
      expect(c.leadDisplay(setting('daily_schedule', { leadTimeMinutes: 1185 }))).toBe('19:45');
    });
  });

  describe('editor', () => {
    beforeEach(() => create());

    it('"Ubah Pesan" opens one editor at a time, seeded with the stored values', () => {
      c.error.set('old');
      buttonIn(card('lesson_reminder'), 'Ubah pesan').click();
      fixture.detectChanges();

      expect(c.editing()).toBe('lesson_reminder');
      expect(c.draftTemplate).toBe('Template lesson_reminder');
      expect(c.draftLead).toBe(60);
      expect(c.error()).toBe('');
      const editor = card('lesson_reminder').querySelector('.notif-editor') as HTMLElement;
      expect(editor).not.toBeNull();
      expect(editor.querySelector('input[type=number]')).not.toBeNull();
      expect(card('lesson_reminder').querySelector('.notif-preview')).toBeNull();

      buttonIn(card('welcome'), 'Ubah pesan').click();
      fixture.detectChanges();
      expect(c.editing()).toBe('welcome');
      expect(el().querySelectorAll('.notif-editor').length).toBe(1);
      // No lead-time field for a type that does not use one.
      expect(card('welcome').querySelector('.lead-input')).toBeNull();
    });

    it('daily_schedule edits a time of day, round-tripped through minutes past midnight', () => {
      c.openEditor(c.items()[2]);
      fixture.detectChanges();
      const input = card('daily_schedule').querySelector('input[type=time]') as HTMLInputElement;
      expect(input.value).toBe('07:30');

      input.value = '18:05';
      input.dispatchEvent(new Event('change'));
      expect(c.draftLead).toBe(18 * 60 + 5);
      expect(c.timeValue()).toBe('18:05');
    });

    it('onTimeChange treats a cleared or partial value as zero', () => {
      c.onTimeChange('');
      expect(c.draftLead).toBe(0);
      c.onTimeChange('07');
      expect(c.draftLead).toBe(420);
      c.onTimeChange('xx:yy');
      expect(c.draftLead).toBe(0);
    });

    it('placeholder chips append to the draft, even from an empty one', () => {
      c.openEditor(c.items()[0]);
      fixture.detectChanges();
      buttonIn(card('welcome'), '{murid}').click();
      expect(c.draftTemplate).toBe('Template welcome{murid}');

      c.draftTemplate = null as unknown as string;
      c.insertPlaceholder('{jam}');
      expect(c.draftTemplate).toBe('{jam}');
    });

    it('"Pakai teks bawaan" restores the shipped wording into the draft only', () => {
      c.openEditor(c.items()[0]);
      fixture.detectChanges();
      buttonIn(card('welcome'), 'Pakai teks bawaan').click();
      expect(c.draftTemplate).toBe('Default welcome');
      expect(c.items()[0].templateText).toBe('Template welcome');
    });

    it('"Batal" closes the editor without saving', () => {
      c.openEditor(c.items()[0]);
      fixture.detectChanges();
      buttonIn(card('welcome'), 'Batal').click();
      fixture.detectChanges();
      expect(c.editing()).toBeNull();
      expect(api.updateNotification).not.toHaveBeenCalled();
      expect(card('welcome').querySelector('.notif-preview')).not.toBeNull();
    });
  });

  describe('saving', () => {
    it('the switch saves immediately, and the row shows what the server stored', fakeAsync(() => {
      create();
      const stored = { ...ITEMS[3], enabled: true, templateText: 'server text' };
      api.updateNotification.and.returnValue(of({ data: stored }));

      const box = card('quota_low').querySelector('input[type=checkbox]') as HTMLInputElement;
      box.dispatchEvent(new Event('change'));
      fixture.detectChanges();

      expect(api.updateNotification).toHaveBeenCalledOnceWith('quota_low', { enabled: true });
      expect(c.saving()).toBeNull();
      expect(c.items()[3]).toEqual(stored);
      expect(c.items()[0].type).toBe('welcome');
      expect(c.savedType()).toBe('quota_low');
      expect(card('quota_low').textContent).toContain('✓ Tersimpan');
      expect(card('quota_low').classList).toContain('is-on');

      tick(2500);
      expect(c.savedType()).toBeNull();
      fixture.destroy();
    }));

    it('toggling an enabled type sends enabled:false', () => {
      create();
      api.updateNotification.and.returnValue(of({ data: { ...ITEMS[0], enabled: false } }));
      c.toggle(c.items()[0]);
      expect(api.updateNotification).toHaveBeenCalledOnceWith('welcome', { enabled: false });
      expect(c.items()[0].enabled).toBeFalse();
    });

    it('saveDraft sends the template and lead time, then closes the editor', fakeAsync(() => {
      create();
      api.updateNotification.and.returnValue(of({ data: { ...ITEMS[1], templateText: 'baru', leadTimeMinutes: 30 } }));
      c.openEditor(c.items()[1]);
      c.draftTemplate = 'baru';
      c.draftLead = 30;
      fixture.detectChanges();

      buttonIn(card('lesson_reminder'), 'Simpan').click();
      fixture.detectChanges();

      expect(api.updateNotification).toHaveBeenCalledOnceWith(
        'lesson_reminder', { templateText: 'baru', leadTimeMinutes: 30 });
      expect(c.editing()).toBeNull();
      expect(card('lesson_reminder').querySelector('.notif-preview')?.textContent).toBe('baru');
      tick(2500);
      fixture.destroy();
    }));

    it('saveDraft omits the lead time for a type that does not use one', fakeAsync(() => {
      create();
      api.updateNotification.and.returnValue(of({ data: ITEMS[0] }));
      c.openEditor(c.items()[0]);
      c.draftLead = 99;
      c.saveDraft(c.items()[0]);
      expect(api.updateNotification).toHaveBeenCalledOnceWith(
        'welcome', { templateText: 'Template welcome', leadTimeMinutes: undefined });
      tick(2500);
      fixture.destroy();
    }));

    it('a response without data keeps the rows as they were but still confirms the save', fakeAsync(() => {
      create();
      const before = c.items();
      api.updateNotification.and.returnValue(of({}));
      c.toggle(before[0]);
      expect(c.items()).toBe(before);
      expect(c.savedType()).toBe('welcome');

      api.updateNotification.and.returnValue(of(null));
      c.toggle(before[1]);
      expect(c.items()).toBe(before);
      tick(2500);
      fixture.destroy();
    }));

    it('only one save at a time: a second toggle while one is in flight is ignored', () => {
      create();
      const pending = new Subject<any>();
      api.updateNotification.and.returnValue(pending.asObservable());
      c.toggle(c.items()[0]);
      fixture.detectChanges();
      expect(c.saving()).toBe('welcome');
      expect((card('welcome').querySelector('input[type=checkbox]') as HTMLInputElement).disabled).toBeTrue();
      // Every switch waits: a refused click used to leave its switch flipped.
      expect((card('quota_low').querySelector('input[type=checkbox]') as HTMLInputElement).disabled).toBeTrue();

      const box = { checked: !c.items()[1].enabled } as HTMLInputElement;
      c.toggle(c.items()[1], box);
      expect(api.updateNotification).toHaveBeenCalledTimes(1);
      expect(box.checked).toBe(c.items()[1].enabled);
    });

    it('puts the switch back when the save fails', () => {
      create();
      api.updateNotification.and.returnValue(throwError(() => ({ status: 500 })));
      const item = c.items()[0];
      const box = { checked: !item.enabled } as HTMLInputElement;
      c.toggle(item, box);
      expect(box.checked).toBe(item.enabled);
      expect(c.error()).toBe('Perubahan notifikasi belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    });

    it('a failed save shows the server message, or a generic one, and keeps the editor open', () => {
      create();
      c.openEditor(c.items()[0]);
      api.updateNotification.and.returnValue(throwError(() => ({ status: 400, error: { error: 'placeholder {x} tidak dikenal' } })));
      c.saveDraft(c.items()[0]);
      fixture.detectChanges();
      expect(c.saving()).toBeNull();
      expect(c.error()).toBe('placeholder {x} tidak dikenal');
      expect(c.editing()).toBe('welcome');
      expect(el().querySelector('.form-error')?.textContent).toContain('placeholder {x} tidak dikenal');

      api.updateNotification.and.returnValue(throwError(() => ({ status: 500 })));
      c.toggle(c.items()[0]);
      expect(c.error()).toBe('Perubahan notifikasi belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');

      api.updateNotification.and.returnValue(throwError(() => undefined));
      c.toggle(c.items()[0]);
      expect(c.error()).toBe('Perubahan notifikasi belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    });
  });
});
