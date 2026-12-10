import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { BatasKirimComponent, OptOut, SendPolicy, SendPolicyStatus } from './batas-kirim.component';
import { AttendanceService } from '../../../core/services/attendance.service';

const DEFAULTS: SendPolicy = {
  paused: false,
  maxPerMinute: 5,
  maxPerHour: 100,
  maxPerDay: 40,
  minGapSeconds: 8,
  jitterSeconds: 12,
  maxPerContactPerDay: 3,
  quietHoursEnabled: true,
  quietStartMinutes: 21 * 60,
  quietEndMinutes: 7 * 60,
};

const policy = (extra: Partial<SendPolicyStatus> = {}): SendPolicyStatus => ({
  ...DEFAULTS,
  maxPerMinute: 6,
  maxPerDay: 50,
  defaults: { ...DEFAULTS },
  queued: 0,
  oldestQueuedAt: null,
  sentLastMinute: 0,
  sentLastHour: 7,
  sentToday: 12,
  failedToday: 0,
  blockedToday: 0,
  optOutCount: 2,
  hold: '',
  holdUntil: null,
  lastSentAt: null,
  quietHoursActive: false,
  ...extra,
});

const optOut = (id: number, extra: Partial<OptOut> = {}): OptOut => ({
  id,
  phoneNumber: `62811000${id}`,
  contactType: 'student',
  contactName: `Murid ${id}`,
  source: 'keyword',
  note: '',
  createdAt: '2026-11-20T09:15:00+08:00',
  ...extra,
});

describe('BatasKirimComponent', () => {
  let api: jasmine.SpyObj<AttendanceService>;
  let fixture: ComponentFixture<BatasKirimComponent>;
  let c: BatasKirimComponent;

  const el = () => fixture.nativeElement as HTMLElement;
  const text = () => el().textContent ?? '';
  const button = (label: string) =>
    Array.from(el().querySelectorAll('button')).find(b => b.textContent?.trim() === label) as HTMLButtonElement;

  function create(init = true) {
    fixture = TestBed.createComponent(BatasKirimComponent);
    c = fixture.componentInstance;
    if (init) fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'getSendPolicy', 'updateSendPolicy', 'listOptOuts', 'createOptOut', 'deleteOptOut',
    ]);
    api.getSendPolicy.and.returnValue(of({ data: policy() }));
    spyOn(window, 'confirm').and.returnValue(true);
    api.listOptOuts.and.returnValue(of({ data: [optOut(1), optOut(2, { contactName: '', contactType: 'unknown', source: 'admin' })] }));

    TestBed.configureTestingModule({
      imports: [BatasKirimComponent],
      providers: [{ provide: AttendanceService, useValue: api }],
    });
  });

  afterEach(() => {
    try { jasmine.clock().uninstall(); } catch { /* not installed */ }
  });

  describe('loading', () => {
    it('loads the policy and the opt-out list, and renders the live counters', () => {
      create();

      expect(api.getSendPolicy).toHaveBeenCalledTimes(1);
      expect(api.listOptOuts).toHaveBeenCalledTimes(1);
      expect(c.loading()).toBeFalse();
      expect(c.status()?.sentToday).toBe(12);
      expect(c.draft).toEqual({ ...DEFAULTS, maxPerMinute: 6, maxPerDay: 50 });

      const t = text();
      expect(t).toContain('Aktif');
      expect(t).toContain('12 / 50');
      expect(t).toContain('7 / 100');
      expect(t).toContain('Mengirim normal');
      expect(t).toContain('sekitar 4.3 pesan per menit');
      expect(t).not.toContain('Ditahan (berhenti berlangganan)');
      expect(t).not.toContain('Gagal hari ini');
      expect(t).toContain('Berhenti berlangganan (2)');
      expect((el().querySelector('.switch input') as HTMLInputElement).checked).toBeTrue();
    });

    it('renders the opt-out table with name, source and the fallback contact label', () => {
      create();
      const rows = Array.from(el().querySelectorAll('tbody tr'))
        .map(r => Array.from(r.querySelectorAll('td')).slice(0, 4).map(td => td.textContent?.trim()));
      expect(rows[0]).toEqual(['Murid 1', '628110001', 'Balas STOP', jasmine.any(String) as any]);
      expect(rows[1].slice(0, 3)).toEqual(['Tidak dikenal', '628110002', 'Ditambah admin']);
    });

    it('a held queue shows the reason, when it lifts, and that nothing is lost', () => {
      jasmine.clock().install();
      jasmine.clock().mockDate(new Date('2026-11-27T02:00:00Z')); // 10:00 WITA
      api.getSendPolicy.and.returnValue(of({ data: policy({
        paused: true, hold: 'paused', queued: 4, blockedToday: 1, failedToday: 2,
        holdUntil: '2026-11-27T21:00:00+08:00',
      }) }));
      create();

      const t = text();
      expect(t).toContain('Dijeda');
      expect(t).toContain('Dijeda manual sampai 21:00');
      expect(t).toContain('4 pesan menunggu, tidak ada yang hilang.');
      expect(t).toContain('Ditahan (berhenti berlangganan)');
      expect(t).toContain('Gagal hari ini');
      expect(el().querySelector('.policy-card')?.classList).toContain('is-paused');
      expect(el().querySelector('.status-pill.is-danger')).not.toBeNull();
      expect((el().querySelector('.switch input') as HTMLInputElement).checked).toBeFalse();
    });

    it('a hold with an empty queue does not mention waiting messages', () => {
      api.getSendPolicy.and.returnValue(of({ data: policy({ hold: 'rate_day', queued: 0 }) }));
      create();
      expect(text()).toContain('Batas harian tercapai');
      expect(text()).not.toContain('pesan menunggu');
      expect(el().querySelector('.status-pill.is-warn')).not.toBeNull();
    });

    it('a missing body leaves the panel empty', () => {
      api.getSendPolicy.and.returnValue(of(null));
      create();
      expect(c.status()).toBeNull();
      expect(c.draft).toBeNull();
      expect(c.loading()).toBeFalse();
      expect(text()).not.toContain('Menunggu di antrean');
    });

    it('shows "Memuat…" while loading and an error when the policy cannot be read', () => {
      const pending = new Subject<any>();
      api.getSendPolicy.and.returnValue(pending.asObservable());
      create();
      expect(text()).toContain('Memuat…');

      pending.error({ status: 500 });
      fixture.detectChanges();
      expect(c.loading()).toBeFalse();
      expect(c.error()).toBe('Batas pengiriman tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
      expect(text()).toContain('Batas pengiriman tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
    });

    it('opt-out list: a null body becomes empty, and a failure keeps the rows and says so', () => {
      api.listOptOuts.and.returnValue(of({}));
      create();
      expect(c.optOuts()).toEqual([]);
      expect(text()).toContain('Belum ada nomor yang berhenti berlangganan.');

      c.optOuts.set([optOut(1)]);
      api.listOptOuts.and.returnValue(throwError(() => ({ status: 500 })));
      c.loadOptOuts();
      expect(c.optOuts().length).toBe(1);
      expect(c.error()).toBe('');
      expect(c.optOutsError()).toBe('Daftar berhenti berlangganan tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
    });

    it('a failed first load does not claim that nobody has unsubscribed', () => {
      api.listOptOuts.and.returnValue(throwError(() => ({ status: 500 })));
      create();
      expect(text()).toContain('Daftar berhenti berlangganan tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
      expect(text()).not.toContain('Belum ada nomor yang berhenti berlangganan.');

      api.listOptOuts.and.returnValue(of({ data: [optOut(1)] }));
      c.loadOptOuts();
      expect(c.optOutsError()).toBe('');
    });
  });

  describe('polling', () => {
    it('refreshes only the status every 20s, leaving the numbers being edited alone', fakeAsync(() => {
      create();
      c.draft!.maxPerDay = 999;
      api.getSendPolicy.and.returnValue(of({ data: policy({ queued: 9 }) }));

      tick(20000);
      expect(api.getSendPolicy).toHaveBeenCalledTimes(2);
      expect(c.status()?.queued).toBe(9);
      expect(c.draft!.maxPerDay).toBe(999);

      // An empty answer and an error both leave the last status in place.
      api.getSendPolicy.and.returnValue(of({}));
      tick(20000);
      expect(c.status()?.queued).toBe(9);
      api.getSendPolicy.and.returnValue(throwError(() => ({ status: 502 })));
      tick(20000);
      expect(c.status()?.queued).toBe(9);
      expect(c.error()).toBe('');

      fixture.destroy();
      tick(60000);
      expect(api.getSendPolicy).toHaveBeenCalledTimes(4);
    }));

    it('skips a refresh while a save is in flight', fakeAsync(() => {
      create();
      c.saving.set(true);
      tick(20000);
      expect(api.getSendPolicy).toHaveBeenCalledTimes(1);
      fixture.destroy();
    }));

    it('destroy before init has no timer to clear', () => {
      create(false);
      const clear = spyOn(window, 'clearInterval').and.callThrough();
      c.ngOnDestroy();
      expect(clear).not.toHaveBeenCalled();
    });
  });

  describe('editing and saving', () => {
    it('the editor opens from its button and saves the whole draft, then re-reads the server answer', fakeAsync(() => {
      create();
      button('Ubah batas dan jam senyap').click();
      fixture.detectChanges();
      expect(c.expanded()).toBeTrue();
      expect(el().querySelector('.policy-editor')).not.toBeNull();
      expect((el().querySelector('#bk-senyap-mulai') as HTMLInputElement).value).toBe('21:00');
      expect((el().querySelector('#bk-senyap-selesai') as HTMLInputElement).value).toBe('07:00');

      c.draft!.maxPerDay = 60;
      api.updateSendPolicy.and.returnValue(of({}));
      api.getSendPolicy.and.returnValue(of({ data: policy({ maxPerDay: 60 }) }));
      button('Simpan batas').click();
      fixture.detectChanges();

      expect(api.updateSendPolicy).toHaveBeenCalledOnceWith({ ...DEFAULTS, maxPerMinute: 6, maxPerDay: 60 });
      expect(api.getSendPolicy).toHaveBeenCalledTimes(2);
      expect(c.saving()).toBeFalse();
      expect(c.saved()).toBeTrue();
      expect(text()).toContain('✓ Tersimpan');
      expect(c.status()?.maxPerDay).toBe(60);
      expect(c.draft?.maxPerDay).toBe(60);

      tick(2500);
      expect(c.saved()).toBeFalse();

      button('Sembunyikan pengaturan').click();
      expect(c.expanded()).toBeFalse();
      fixture.destroy();
    }));

    it('a re-read with no data keeps the current draft', fakeAsync(() => {
      create();
      c.draft!.maxPerHour = 77;
      api.updateSendPolicy.and.returnValue(of({}));
      api.getSendPolicy.and.returnValue(of({}));
      c.save();
      expect(c.draft?.maxPerHour).toBe(77);
      tick(2500);
      fixture.destroy();
    }));

    it('save without a draft does nothing', () => {
      api.getSendPolicy.and.returnValue(of({}));
      create();
      c.save();
      expect(api.updateSendPolicy).not.toHaveBeenCalled();
    });

    it('a failed save shows the server message, or a generic one', () => {
      create();
      api.updateSendPolicy.and.returnValue(throwError(() => ({ status: 400, error: { error: 'maxPerMinute terlalu besar' } })));
      c.save();
      fixture.detectChanges();
      expect(c.saving()).toBeFalse();
      expect(c.saved()).toBeFalse();
      expect(c.error()).toBe('maxPerMinute terlalu besar');
      expect(text()).toContain('maxPerMinute terlalu besar');

      api.updateSendPolicy.and.returnValue(throwError(() => ({ status: 500 })));
      c.save();
      expect(c.error()).toBe('Batas pengiriman belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');

      api.updateSendPolicy.and.returnValue(throwError(() => undefined));
      c.save();
      expect(c.error()).toBe('Batas pengiriman belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    });

    it('the pause switch saves on the spot, in both directions', fakeAsync(() => {
      create();
      api.updateSendPolicy.and.returnValue(of({}));
      api.getSendPolicy.and.returnValue(of({ data: policy({ paused: true, hold: 'paused' }) }));

      (el().querySelector('.switch input') as HTMLInputElement).dispatchEvent(new Event('change'));
      expect(api.updateSendPolicy).toHaveBeenCalledOnceWith({ paused: true });
      expect(c.status()?.paused).toBeTrue();

      api.getSendPolicy.and.returnValue(of({ data: policy({ paused: false }) }));
      c.togglePause();
      expect(api.updateSendPolicy.calls.mostRecent().args[0]).toEqual({ paused: false });
      tick(2500);
      fixture.destroy();
    }));

    it('a failed pause puts the switch back where the policy is', () => {
      create();
      const box = el().querySelector('.switch input') as HTMLInputElement;
      expect(box.checked).toBeTrue();
      api.updateSendPolicy.and.returnValue(throwError(() => ({ error: { error: 'Gagal menyimpan' } })));

      box.click(); // the browser flips it before the save is even sent
      fixture.detectChanges();

      expect(c.error()).toBe('Gagal menyimpan');
      expect(c.status()?.paused).toBeFalse();
      expect(box.checked).withContext('the switch claims a pause that did not happen').toBeTrue();
    });

    it('pausing keeps the numbers being edited', fakeAsync(() => {
      create();
      c.draft!.maxPerDay = 25; // typed, not yet saved
      api.updateSendPolicy.and.returnValue(of({}));
      api.getSendPolicy.and.returnValue(of({ data: policy({ paused: true, hold: 'paused' }) }));

      c.togglePause();

      expect(c.status()?.paused).toBeTrue();
      expect(c.draft?.paused).toBeTrue();
      expect(c.draft?.maxPerDay).withContext('the pause re-read discarded an unsaved edit').toBe(25);
      tick(2500);
      fixture.destroy();
    }));

    it('togglePause before the status loads does nothing', () => {
      api.getSendPolicy.and.returnValue(of({}));
      create();
      c.togglePause();
      expect(api.updateSendPolicy).not.toHaveBeenCalled();
    });

    it('"Nilai Anjuran" copies the recommended limits into the draft but keeps the pause state', () => {
      api.getSendPolicy.and.returnValue(of({ data: policy({ paused: true, maxPerMinute: 30, maxPerDay: 900 }) }));
      create();
      c.expanded.set(true);
      fixture.detectChanges();

      button('Pakai nilai anjuran').click();
      expect(c.draft).toEqual({ ...DEFAULTS, paused: true });
      expect(api.updateSendPolicy).not.toHaveBeenCalled();
    });

    it('restoreDefaults needs both the defaults and a draft', () => {
      api.getSendPolicy.and.returnValue(of({}));
      create();
      c.restoreDefaults();
      expect(c.draft).toBeNull();

      c.status.set(policy());
      c.restoreDefaults();
      expect(c.draft).toBeNull();
    });
  });

  describe('quiet hours', () => {
    it('quietTime reads the draft, and falls back to 00:00 with no draft', () => {
      create();
      expect(c.quietTime('start')).toBe('21:00');
      expect(c.quietTime('end')).toBe('07:00');
      c.draft = null;
      expect(c.quietTime('start')).toBe('00:00');
      expect(c.quietTime('end')).toBe('00:00');
    });

    it('time inputs write minutes past midnight back into the draft', () => {
      create();
      c.expanded.set(true);
      fixture.detectChanges();
      const start = el().querySelector('#bk-senyap-mulai') as HTMLInputElement;
      start.value = '22:15';
      start.dispatchEvent(new Event('change'));
      const end = el().querySelector('#bk-senyap-selesai') as HTMLInputElement;
      end.value = '06:45';
      end.dispatchEvent(new Event('change'));

      expect(c.draft?.quietStartMinutes).toBe(22 * 60 + 15);
      expect(c.draft?.quietEndMinutes).toBe(6 * 60 + 45);
    });

    it('a cleared or partial time is read as zero', () => {
      create();
      c.onQuietTimeChange('start', '');
      expect(c.draft?.quietStartMinutes).toBe(0);
      c.onQuietTimeChange('end', '05');
      expect(c.draft?.quietEndMinutes).toBe(300);
      c.onQuietTimeChange('end', 'aa:bb');
      expect(c.draft?.quietEndMinutes).toBe(0);
    });

    it('a time change with no draft is ignored', () => {
      create();
      c.draft = null;
      expect(() => c.onQuietTimeChange('start', '10:00')).not.toThrow();
      expect(c.draft).toBeNull();
    });

    it('minutesToHHMM pads both parts', () => {
      create(false);
      expect(c.minutesToHHMM(0)).toBe('00:00');
      expect(c.minutesToHHMM(65)).toBe('01:05');
      expect(c.minutesToHHMM(1439)).toBe('23:59');
    });
  });

  describe('effectiveRate', () => {
    beforeEach(() => create());

    it('is limited by the average pacing gap when that is tighter', () => {
      c.draft = { ...DEFAULTS, minGapSeconds: 10, jitterSeconds: 10, maxPerMinute: 6 };
      expect(c.effectiveRate()).toBe('4.0 pesan per menit');
    });

    it('is limited by the per-minute cap when that is tighter', () => {
      c.draft = { ...DEFAULTS, minGapSeconds: 2, jitterSeconds: 0, maxPerMinute: 6 };
      expect(c.effectiveRate()).toBe('6.0 pesan per menit');
    });

    it('with no gap at all, the per-minute cap is the only limit', () => {
      c.draft = { ...DEFAULTS, minGapSeconds: 0, jitterSeconds: 0, maxPerMinute: 5 };
      expect(c.effectiveRate()).toBe('5.0 pesan per menit');
    });

    it('is blank without a draft', () => {
      c.draft = null;
      expect(c.effectiveRate()).toBe('');
    });
  });

  describe('holdLabel', () => {
    it('translates every hold reason and passes unknown ones through', () => {
      create(false);
      expect(['paused', 'quiet_hours', 'rate_minute', 'rate_hour', 'rate_day', 'min_gap', 'contact_daily_cap', 'mystery']
        .map(h => c.holdLabel(h))).toEqual([
        'Dijeda manual', 'Jam senyap', 'Batas per menit tercapai', 'Batas per jam tercapai',
        'Batas harian tercapai', 'Menunggu jeda antar pesan', 'Batas per kontak tercapai', 'mystery',
      ]);
    });
  });

  describe('holdUntilText (server wall clock, not the browser\'s)', () => {
    beforeEach(() => {
      jasmine.clock().install();
      // 10:00 in WITA (UTC+8).
      jasmine.clock().mockDate(new Date('2026-11-27T02:00:00Z'));
      create(false);
    });

    const at = (holdUntil: string | null) => {
      c.status.set(policy({ holdUntil }));
      return c.holdUntilText();
    };

    it('is blank with no status or no holdUntil', () => {
      expect(c.holdUntilText()).toBe('');
      expect(at(null)).toBe('');
    });

    it('is blank for an unparseable timestamp', () => {
      expect(at('soon')).toBe('');
    });

    it('reads the time in the offset the server sent, today', () => {
      expect(at('2026-11-27T21:00:00+08:00')).toBe('sampai 21:00');
    });

    it('a quiet window ending 07:00 WITA reads 07:00 and "besok", whatever the browser zone', () => {
      expect(at('2026-11-28T07:00:00+08:00')).toBe('sampai 07:00 besok');
    });

    it('handles a compact offset and a negative offset', () => {
      expect(at('2026-11-27T13:30:00+0800')).toBe('sampai 13:30');
      // Now is 21:00 on the 26th at -05:00, so 23:00 on the 26th there is still "today".
      expect(at('2026-11-26T23:00:00-05:00')).toBe('sampai 23:00');
    });

    it('a UTC "Z" timestamp is read at offset zero', () => {
      expect(at('2026-11-27T05:00:00Z')).toBe('sampai 05:00');
      expect(at('2026-11-28T00:30:00Z')).toBe('sampai 00:30 besok');
    });
  });

  describe('opt-outs', () => {
    it('labels', () => {
      create(false);
      expect(c.sourceLabel('keyword')).toBe('Balas STOP');
      expect(c.sourceLabel('admin')).toBe('Ditambah admin');
      expect(c.contactLabel(optOut(1, { contactName: 'Aulia' }))).toBe('Aulia');
      expect(c.contactLabel(optOut(1, { contactName: '', contactType: 'unknown' }))).toBe('Tidak dikenal');
      expect(c.contactLabel(optOut(1, { contactName: '', contactType: 'lead' }))).toBe('Calon murid');
    });

    it('adds a trimmed number, clears the box, and reloads the list and the counters', () => {
      create();
      api.createOptOut.and.returnValue(of({}));
      api.listOptOuts.and.returnValue(of({ data: [optOut(1), optOut(2), optOut(3)] }));
      expect(button('Tambah').disabled).toBeTrue();
      c.newOptOutPhone = '  0811222333 ';
      fixture.detectChanges();
      expect(button('Tambah').disabled).toBeFalse();

      button('Tambah').click();
      fixture.detectChanges();

      expect(api.createOptOut).toHaveBeenCalledOnceWith({ phone: '0811222333' });
      expect(c.saving()).toBeFalse();
      expect(c.newOptOutPhone).toBe('');
      expect(api.listOptOuts).toHaveBeenCalledTimes(2);
      expect(api.getSendPolicy).toHaveBeenCalledTimes(2);
      expect(c.optOuts().length).toBe(3);
      expect(text()).toContain('Berhenti berlangganan (3)');
    });

    it('a blank number is not sent', () => {
      create();
      c.newOptOutPhone = '   ';
      c.addOptOut();
      expect(api.createOptOut).not.toHaveBeenCalled();
      expect(c.saving()).toBeFalse();
    });

    it('a failed add shows the server message, or a generic one, and keeps the number', () => {
      create();
      c.newOptOutPhone = '0811';
      api.createOptOut.and.returnValue(throwError(() => ({ status: 400, error: { error: 'nomor tidak valid' } })));
      c.addOptOut();
      expect(c.saving()).toBeFalse();
      expect(c.error()).toBe('nomor tidak valid');
      expect(c.newOptOutPhone).toBe('0811');

      api.createOptOut.and.returnValue(throwError(() => ({ status: 500 })));
      c.addOptOut();
      expect(c.error()).toBe('Nomor belum ditambahkan. Periksa formatnya, lalu coba lagi.');

      api.createOptOut.and.returnValue(throwError(() => undefined));
      c.addOptOut();
      expect(c.error()).toBe('Nomor belum ditambahkan. Periksa formatnya, lalu coba lagi.');
    });

    it('"Aktifkan lagi" asks first: the number asked not to be messaged', () => {
      create();
      (window.confirm as jasmine.Spy).and.returnValue(false);
      c.removeOptOut(c.optOuts()[0]);
      expect(window.confirm).toHaveBeenCalledWith(jasmine.stringMatching('Murid 1'));
      expect(api.deleteOptOut).not.toHaveBeenCalled();
      expect(c.optOuts().length).toBe(2);
    });

    it('"Aktifkan lagi" removes the number and refreshes the counters', () => {
      create();
      api.deleteOptOut.and.returnValue(of({}));
      const first = el().querySelector('tbody tr button') as HTMLButtonElement;
      first.click();
      fixture.detectChanges();

      expect(api.deleteOptOut).toHaveBeenCalledOnceWith(1);
      expect(c.optOuts().map(o => o.id)).toEqual([2]);
      expect(api.getSendPolicy).toHaveBeenCalledTimes(2);
      expect(text()).toContain('Berhenti berlangganan (1)');
    });

    it('a failed removal keeps the row and shows the server message, or a generic one', () => {
      create();
      api.deleteOptOut.and.returnValue(throwError(() => ({ status: 404, error: { error: 'tidak ditemukan' } })));
      c.removeOptOut(c.optOuts()[0]);
      expect(c.optOuts().length).toBe(2);
      expect(c.error()).toBe('tidak ditemukan');

      api.deleteOptOut.and.returnValue(throwError(() => ({ status: 500 })));
      c.removeOptOut(c.optOuts()[0]);
      expect(c.error()).toBe('Nomor belum diaktifkan lagi. Periksa koneksi Anda, lalu coba lagi.');

      api.deleteOptOut.and.returnValue(throwError(() => undefined));
      c.removeOptOut(c.optOuts()[0]);
      expect(c.error()).toBe('Nomor belum diaktifkan lagi. Periksa koneksi Anda, lalu coba lagi.');
    });
  });
});
