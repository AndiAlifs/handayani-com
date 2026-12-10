import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { AIConfigView, AsistenAiComponent } from './asisten-ai.component';
import { AttendanceService } from '../../../core/services/attendance.service';

const view = (extra: Partial<AIConfigView> = {}): AIConfigView => ({
  chatEnabled: true,
  baseUrl: 'https://openrouter.ai/api/v1',
  model: 'openai/gpt-4o-mini',
  persona: 'Kamu Yani.',
  contactInfo: '0811-0000',
  apiKeySet: true,
  ready: true,
  defaultBaseUrl: 'https://openrouter.ai/api/v1',
  defaultModel: 'openai/gpt-4o-mini',
  defaultPersona: 'Persona bawaan.',
  defaultContactInfo: '0811-9999',
  source: { baseUrl: 'env', model: 'env', persona: 'db', contactInfo: 'default', apiKey: 'db' },
  ...extra,
});

describe('AsistenAiComponent', () => {
  let api: jasmine.SpyObj<AttendanceService>;
  let fixture: ComponentFixture<AsistenAiComponent>;
  let c: AsistenAiComponent;

  const el = () => fixture.nativeElement as HTMLElement;
  const text = () => el().textContent ?? '';
  const button = (label: string) =>
    Array.from(el().querySelectorAll('button')).find(b => b.textContent?.trim() === label) as HTMLButtonElement;

  function create(init = true) {
    fixture = TestBed.createComponent(AsistenAiComponent);
    c = fixture.componentInstance;
    if (init) fixture.detectChanges();
  }

  beforeEach(() => {
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'getAIConfig', 'updateAIConfig', 'resetAIConfig', 'testAIConfig',
    ]);
    api.getAIConfig.and.returnValue(of({ data: view() }));
    spyOn(window, 'confirm').and.returnValue(true);
    TestBed.configureTestingModule({
      imports: [AsistenAiComponent],
      providers: [{ provide: AttendanceService, useValue: api }],
    });
  });

  describe('loading', () => {
    it('loads the config, seeds the drafts (key always blank) and renders the state', () => {
      create();

      expect(api.getAIConfig).toHaveBeenCalledTimes(1);
      expect(c.loading()).toBeFalse();
      expect(c.cfg()?.model).toBe('openai/gpt-4o-mini');
      expect(c.draftBaseUrl).toBe('');
      expect(c.draftModel).toBe('openai/gpt-4o-mini');
      expect(c.draftPersona).toBe('Kamu Yani.');
      expect(c.draftContact).toBe('0811-0000');
      expect(c.draftApiKey).toBe('');

      const t = text();
      expect(t).toContain('Aktif — membalas otomatis');
      expect(t).toContain('Model: openai/gpt-4o-mini di openrouter.ai (dari environment)');
      expect(t).not.toContain('Belum ada kunci API untuk openrouter.ai');
      expect(el().querySelector('.ai-card')?.classList).toContain('is-live');
      expect((el().querySelector('.switch input') as HTMLInputElement).checked).toBeTrue();
    });

    it('without an API key it warns that only the canned reply goes out', () => {
      api.getAIConfig.and.returnValue(of({ data: view({ apiKeySet: false, ready: false }) }));
      create();
      expect(text()).toContain('Kunci API belum diatur');
      expect(text()).toContain('Belum ada kunci API untuk openrouter.ai');
      expect(el().querySelector('.status-pill.is-danger')).not.toBeNull();
      expect(el().querySelector('.ai-card')?.classList).not.toContain('is-live');
    });

    it('shows "Memuat…" while loading', () => {
      const pending = new Subject<any>();
      api.getAIConfig.and.returnValue(pending.asObservable());
      create();
      expect(text()).toContain('Memuat…');
      pending.next({ data: view() });
      fixture.detectChanges();
      expect(text()).not.toContain('Memuat…');
    });

    it('a body without data leaves the panel empty', () => {
      api.getAIConfig.and.returnValue(of(null));
      create();
      expect(c.cfg()).toBeNull();
      expect(c.loading()).toBeFalse();
      expect(text()).not.toContain('Uji coba');
    });

    it('a failed load shows an error', () => {
      api.getAIConfig.and.returnValue(throwError(() => ({ status: 500 })));
      create();
      expect(c.loading()).toBeFalse();
      expect(c.error()).toBe('Pengaturan asisten AI tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
      expect(el().querySelector('.form-error')?.textContent).toContain('Pengaturan asisten AI tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
    });
  });

  describe('switch', () => {
    it('saves on the spot and shows the server answer', fakeAsync(() => {
      create();
      api.updateAIConfig.and.returnValue(of({ data: view({ chatEnabled: false, ready: false }) }));

      (el().querySelector('.switch input') as HTMLInputElement).dispatchEvent(new Event('change'));
      fixture.detectChanges();

      expect(api.updateAIConfig).toHaveBeenCalledOnceWith({ chatEnabled: false });
      expect(c.saving()).toBeFalse();
      expect(c.cfg()?.chatEnabled).toBeFalse();
      expect(text()).toContain('Nonaktif');
      expect(text()).toContain('✓ Tersimpan');

      tick(2500);
      expect(c.saved()).toBeFalse();
    }));

    it('turns it back on from off', fakeAsync(() => {
      api.getAIConfig.and.returnValue(of({ data: view({ chatEnabled: false }) }));
      create();
      api.updateAIConfig.and.returnValue(of({ data: view() }));
      c.toggleEnabled();
      expect(api.updateAIConfig).toHaveBeenCalledOnceWith({ chatEnabled: true });
      tick(2500);
    }));

    it('a failed switch puts the checkbox back where the setting is', () => {
      create();
      const box = el().querySelector('.switch input') as HTMLInputElement;
      expect(box.checked).toBeTrue();
      api.updateAIConfig.and.returnValue(throwError(() => ({ error: { error: 'Gagal menyimpan' } })));

      box.click();
      fixture.detectChanges();

      expect(c.error()).toBe('Gagal menyimpan');
      expect(c.cfg()?.chatEnabled).toBeTrue();
      expect(box.checked).withContext('the switch claims the assistant is off').toBeTrue();
    });

    it('switching keeps a persona being edited', fakeAsync(() => {
      create();
      c.draftPersona = 'Kamu Yani, versi baru.'; // typed, not yet saved
      api.updateAIConfig.and.returnValue(of({ data: view({ chatEnabled: false }) }));

      c.toggleEnabled();

      expect(c.cfg()?.chatEnabled).toBeFalse();
      expect(c.draftPersona).withContext('the switch discarded an unsaved edit').toBe('Kamu Yani, versi baru.');
      tick(2500);
    }));

    it('does nothing before the config has loaded', () => {
      api.getAIConfig.and.returnValue(of({}));
      create();
      c.toggleEnabled();
      expect(api.updateAIConfig).not.toHaveBeenCalled();
    });

    it('a second save while one is in flight is ignored', () => {
      create();
      const pending = new Subject<any>();
      api.updateAIConfig.and.returnValue(pending.asObservable());
      c.toggleEnabled();
      c.save();
      expect(api.updateAIConfig).toHaveBeenCalledTimes(1);
      expect(c.saving()).toBeTrue();
    });
  });

  describe('editor', () => {
    it('opens from its button and saves model, persona and contact; the key only when typed', fakeAsync(() => {
      create();
      button('Ubah model, kunci API, dan persona').click();
      fixture.detectChanges();
      tick();
      expect(c.expanded()).toBeTrue();
      expect((el().querySelector('#ai-key') as HTMLInputElement).placeholder)
        .toBe('Tersimpan — isi hanya untuk mengganti');

      c.draftModel = 'anthropic/claude-3.5-haiku';
      c.draftPersona = 'Baru';
      c.draftContact = '0812';
      c.draftApiKey = '   ';
      api.updateAIConfig.and.returnValue(of({ data: view({ model: 'anthropic/claude-3.5-haiku' }) }));
      button('Simpan').click();

      expect(api.updateAIConfig).toHaveBeenCalledOnceWith({
        model: 'anthropic/claude-3.5-haiku', persona: 'Baru', contactInfo: '0812',
      });
      expect(c.draftModel).toBe('anthropic/claude-3.5-haiku');
      tick(2500);

      c.draftApiKey = '  sk-test-key  ';
      c.save();
      expect(api.updateAIConfig.calls.mostRecent().args[0]).toEqual({
        model: 'anthropic/claude-3.5-haiku', persona: 'Kamu Yani.', contactInfo: '0811-0000', apiKey: 'sk-test-key',
      });
      // The key box is cleared again from the server answer.
      expect(c.draftApiKey).toBe('');
      tick(2500);

      fixture.detectChanges();
      button('Sembunyikan pengaturan').click();
      expect(c.expanded()).toBeFalse();
    }));

    it('omits baseUrl from the save when the address was not touched', fakeAsync(() => {
      // Source env with a blank draft.
      create();
      api.updateAIConfig.and.returnValue(of({ data: view() }));
      c.save();
      let payload = api.updateAIConfig.calls.mostRecent().args[0] as Record<string, unknown>;
      expect('baseUrl' in payload).toBeFalse();
      tick(2500);

      // Source db with draft equal to stored value (exact and with trailing slash).
      const dbView = view({
        baseUrl: 'https://api.groq.com/openai/v1',
        source: { baseUrl: 'db', model: 'env', persona: 'db', contactInfo: 'default', apiKey: 'db' },
      });
      api.getAIConfig.and.returnValue(of({ data: dbView }));
      api.updateAIConfig.and.returnValue(of({ data: dbView }));
      c.load();
      expect(c.draftBaseUrl).toBe('https://api.groq.com/openai/v1');

      c.save();
      payload = api.updateAIConfig.calls.mostRecent().args[0] as Record<string, unknown>;
      expect('baseUrl' in payload).toBeFalse();
      tick(2500);

      c.draftBaseUrl = '  https://api.groq.com/openai/v1/  ';
      c.save();
      payload = api.updateAIConfig.calls.mostRecent().args[0] as Record<string, unknown>;
      expect('baseUrl' in payload).toBeFalse();
      tick(2500);
    }));

    it('sends the new address when it changed', fakeAsync(() => {
      create();
      c.draftBaseUrl = ' https://api.groq.com/openai/v1/ ';
      c.draftApiKey = 'groq-key';
      api.updateAIConfig.and.returnValue(of({ data: view() }));
      c.save();
      expect(api.updateAIConfig.calls.mostRecent().args[0]).toEqual(jasmine.objectContaining({
        baseUrl: 'https://api.groq.com/openai/v1',
        apiKey: 'groq-key',
      }));
      tick(2500);
    }));

    it('sends an empty address to clear a stored one', fakeAsync(() => {
      const dbView = view({
        baseUrl: 'https://api.groq.com/openai/v1',
        source: { baseUrl: 'db', model: 'env', persona: 'db', contactInfo: 'default', apiKey: 'db' },
      });
      api.getAIConfig.and.returnValue(of({ data: dbView }));
      create();
      c.draftBaseUrl = '   ';
      api.updateAIConfig.and.returnValue(of({ data: view() }));
      c.save();
      expect(api.updateAIConfig.calls.mostRecent().args[0]).toEqual(jasmine.objectContaining({
        baseUrl: '',
      }));
      tick(2500);
    }));

    it('asks for a key when the address changes', () => {
      create();
      c.expanded.set(true);
      fixture.detectChanges();
      expect(c.needsNewKey()).toBeFalse();

      c.draftBaseUrl = 'https://api.groq.com/openai/v1';
      fixture.detectChanges();
      expect(c.needsNewKey()).toBeTrue();
      expect(text()).toContain('Alamat API berubah. Isi kunci API untuk alamat baru — kunci lama tidak dikirim ke alamat lain.');

      c.draftApiKey = 'new-key';
      fixture.detectChanges();
      expect(c.needsNewKey()).toBeFalse();
    });

    it('shows the provider host', () => {
      create();
      expect(text()).toContain('openrouter.ai');
      expect(c.host('https://openrouter.ai/api/v1')).toBe('openrouter.ai');
      expect(c.host('not a url')).toBe('not a url');
    });

    it('never mentions Gemini', () => {
      api.getAIConfig.and.returnValue(of({ data: view({ apiKeySet: false, ready: false }) }));
      create();
      c.expanded.set(true);
      fixture.detectChanges();
      expect(text()).not.toMatch(/gemini/i);
      const inputs = Array.from(el().querySelectorAll('input')) as HTMLInputElement[];
      expect(inputs.some(i => /gemini/i.test(i.placeholder))).toBeFalse();
    });

    it('the key placeholder says "Belum diatur" when no key is stored', () => {
      api.getAIConfig.and.returnValue(of({ data: view({ apiKeySet: false }) }));
      create();
      c.expanded.set(true);
      fixture.detectChanges();
      expect((el().querySelector('#ai-key') as HTMLInputElement).placeholder).toBe('Belum diatur');
    });

    it('a save answered without data keeps the drafts', fakeAsync(() => {
      create();
      c.draftPersona = 'lokal';
      api.updateAIConfig.and.returnValue(of({}));
      c.save();
      expect(c.draftPersona).toBe('lokal');
      expect(c.saved()).toBeTrue();
      tick(2500);
    }));

    it('a failed save shows the server message, or a generic one', () => {
      create();
      api.updateAIConfig.and.returnValue(throwError(() => ({ status: 400, error: { error: 'model tidak dikenal' } })));
      c.save();
      fixture.detectChanges();
      expect(c.saving()).toBeFalse();
      expect(c.error()).toBe('model tidak dikenal');
      expect(text()).toContain('model tidak dikenal');

      api.updateAIConfig.and.returnValue(throwError(() => ({ status: 500 })));
      c.save();
      expect(c.error()).toBe('Pengaturan asisten belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');

      api.updateAIConfig.and.returnValue(throwError(() => undefined));
      c.save();
      expect(c.error()).toBe('Pengaturan asisten belum tersimpan. Periksa koneksi Anda, lalu coba lagi.');
    });

    it('"Persona Bawaan" restores the shipped persona into the draft only', () => {
      create();
      c.expanded.set(true);
      fixture.detectChanges();
      button('Pakai persona bawaan').click();
      expect(c.draftPersona).toBe('Persona bawaan.');
      expect(api.updateAIConfig).not.toHaveBeenCalled();
    });

    it('restoreDefaultPersona before load does nothing', () => {
      api.getAIConfig.and.returnValue(of({}));
      create();
      c.draftPersona = 'x';
      c.restoreDefaultPersona();
      expect(c.draftPersona).toBe('x');
    });
  });

  describe('reset', () => {
    it('"Kembalikan Bawaan" clears the stored row and shows the answer', fakeAsync(() => {
      create();
      c.expanded.set(true);
      fixture.detectChanges();
      c.error.set('old');
      api.resetAIConfig.and.returnValue(of({ data: view({ apiKeySet: false, persona: 'Persona bawaan.' }) }));

      button('Kembalikan ke bawaan').click();
      expect(api.resetAIConfig).toHaveBeenCalledTimes(1);
      expect(c.saving()).toBeFalse();
      expect(c.error()).toBe('');
      expect(c.cfg()?.apiKeySet).toBeFalse();
      expect(c.draftPersona).toBe('Persona bawaan.');
      expect(c.saved()).toBeTrue();
      tick(2500);
      expect(c.saved()).toBeFalse();
    }));

    it('asks first: it deletes the stored API key too', () => {
      create();
      (window.confirm as jasmine.Spy).and.returnValue(false);
      c.resetAll();
      expect(window.confirm).toHaveBeenCalledWith(jasmine.stringMatching('Kunci API'));
      expect(api.resetAIConfig).not.toHaveBeenCalled();
    });

    it('marks itself as saving while in flight', () => {
      create();
      const pending = new Subject<any>();
      api.resetAIConfig.and.returnValue(pending.asObservable());
      c.resetAll();
      expect(c.saving()).toBeTrue();
    });

    it('a failed reset shows the server message, or a generic one', () => {
      create();
      api.resetAIConfig.and.returnValue(throwError(() => ({ status: 500, error: { error: 'db terkunci' } })));
      c.resetAll();
      expect(c.saving()).toBeFalse();
      expect(c.error()).toBe('db terkunci');

      api.resetAIConfig.and.returnValue(throwError(() => ({ status: 500 })));
      c.resetAll();
      expect(c.error()).toBe('Pengaturan belum dikembalikan ke bawaan. Coba lagi.');

      api.resetAIConfig.and.returnValue(throwError(() => undefined));
      c.resetAll();
      expect(c.error()).toBe('Pengaturan belum dikembalikan ke bawaan. Coba lagi.');
    });
  });

  describe('test question', () => {
    beforeEach(() => create());

    it('asks the trimmed question and renders a grounded reply with its citations', () => {
      const pending = new Subject<any>();
      api.testAIConfig.and.returnValue(pending.asObservable());
      c.testQuestion = '  Berapa biaya SIM A?  ';
      c.testError.set('old');

      button('Tanya').click();
      fixture.detectChanges();
      expect(api.testAIConfig).toHaveBeenCalledOnceWith('Berapa biaya SIM A?');
      expect(c.testing()).toBeTrue();
      expect(c.testError()).toBe('');
      expect(button('Menanyakan…').disabled).toBeTrue();

      pending.next({ data: { question: 'Berapa biaya SIM A?', reply: 'Rp1.500.000', citations: ['kursus#1', 'kursus#2'], grounded: true } });
      fixture.detectChanges();
      expect(c.testing()).toBeFalse();
      const t = text();
      expect(t).toContain('Rp1.500.000');
      expect(t).toContain('Berdasarkan data');
      expect(t).toContain('kursus#1, kursus#2');
    });

    it('an ungrounded reply is flagged as such', () => {
      api.testAIConfig.and.returnValue(of({ data: { question: 'q', reply: 'Silakan hubungi kantor', citations: [], grounded: false } }));
      c.runTest();
      fixture.detectChanges();
      expect(text()).toContain('Tanpa rujukan data');
    });

    it('an answer without data clears the previous result', () => {
      c.testResult.set({ question: 'q', reply: 'r', citations: [], grounded: true });
      api.testAIConfig.and.returnValue(of({}));
      c.runTest();
      expect(c.testResult()).toBeNull();
      expect(c.testing()).toBeFalse();
    });

    it('a failure shows the server message, or a generic one', () => {
      api.testAIConfig.and.returnValue(throwError(() => ({ status: 503, error: { error: 'Layanan AI tidak merespons' } })));
      c.runTest();
      fixture.detectChanges();
      expect(c.testing()).toBeFalse();
      expect(c.testError()).toBe('Layanan AI tidak merespons');
      expect(text()).toContain('Layanan AI tidak merespons');

      api.testAIConfig.and.returnValue(throwError(() => ({ status: 500 })));
      c.runTest();
      expect(c.testError()).toBe('Uji coba tidak berhasil. Periksa pengaturan di atas, lalu coba lagi.');

      api.testAIConfig.and.returnValue(throwError(() => undefined));
      c.runTest();
      expect(c.testError()).toBe('Uji coba tidak berhasil. Periksa pengaturan di atas, lalu coba lagi.');
    });
  });

  describe('labels', () => {
    it('sourceLabel says where each value came from', () => {
      create();
      c.cfg.set(view({ source: { a: 'db', b: 'env', c: 'default', d: 'unset' } }));
      expect(['a', 'b', 'c', 'd', 'missing'].map(f => c.sourceLabel(f))).toEqual([
        'diatur di sini', 'dari environment', 'bawaan', 'belum diatur', 'belum diatur',
      ]);
    });

    it('sourceLabel without a config or without a source map is "belum diatur"', () => {
      api.getAIConfig.and.returnValue(of({}));
      create();
      expect(c.sourceLabel('model')).toBe('belum diatur');
      c.cfg.set({ ...view(), source: undefined as unknown as AIConfigView['source'] });
      expect(c.sourceLabel('model')).toBe('belum diatur');
    });

    it('statusPill covers not loaded, no key, off and on', () => {
      create(false);
      expect(c.statusPill()).toEqual({ text: '—', cls: 'is-muted' });
      c.cfg.set(view({ apiKeySet: false, chatEnabled: true }));
      expect(c.statusPill()).toEqual({ text: 'Kunci API belum diatur', cls: 'is-danger' });
      c.cfg.set(view({ chatEnabled: false }));
      expect(c.statusPill()).toEqual({ text: 'Nonaktif', cls: 'is-muted' });
      c.cfg.set(view());
      expect(c.statusPill()).toEqual({ text: 'Aktif — membalas otomatis', cls: 'is-ok' });
    });
  });
});
