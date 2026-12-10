import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Observable, Subject, of, throwError } from 'rxjs';
import { WhatsappComponent } from './whatsapp.component';
import { ApiService } from '../../core/services/api.service';
import { AttendanceService } from '../../core/services/attendance.service';
import { WhatsAppEventsService } from '../../core/services/whatsapp-events.service';
import {
  EMPTY_MESSAGE_FILTER,
  WhatsAppConfig,
  WhatsAppConfigTest,
  WhatsAppEvent,
  WhatsAppMessage,
  WhatsAppMessageFilter,
  WhatsAppSessionStatus,
  WhatsAppStatus,
} from '../../core/models/whatsapp.model';
import { environment } from '../../../environments/environment';

const status = (s: WhatsAppSessionStatus, extra: Partial<WhatsAppStatus> = {}): WhatsAppStatus => ({
  sessionName: 'default',
  status: s,
  phoneNumber: '6281234567',
  pairedAt: null,
  lastSyncedAt: '2026-11-27T08:00:00+08:00',
  ...extra,
});

const msg = (id: number, extra: Partial<WhatsAppMessage> = {}): WhatsAppMessage => ({
  id,
  direction: 'outbound',
  phoneNumber: '6281111222',
  messageType: 'text',
  content: 'Halo kak',
  status: 'sent',
  context: 'manual',
  createdAt: '2026-11-27T08:00:00+08:00',
  ...extra,
});

const config = (extra: Partial<WhatsAppConfig> = {}): WhatsAppConfig => ({
  baseUrl: 'http://waha:3000',
  sessionName: 'default',
  apiKeySet: true,
  hmacKeySet: false,
  source: { baseUrl: 'env', apiKey: 'env', hmacKey: 'env', sessionName: 'env' },
  ...extra,
});

/**
 * Stand-in for the SSE service: the test pushes events through a Subject and
 * can count how many subscriptions are currently open.
 */
class FakeEvents {
  subject = new Subject<WhatsAppEvent>();
  active = 0;
  stream$ = jasmine.createSpy('stream$').and.callFake(() => new Observable<WhatsAppEvent>(sub => {
    this.active++;
    const s = this.subject.subscribe(sub);
    return () => { this.active--; s.unsubscribe(); };
  }));
}

type ApiSpy = jasmine.SpyObj<ApiService>;

function makeApi(): ApiSpy {
  const api = jasmine.createSpyObj<ApiService>('ApiService', [
    'getWhatsAppStatus', 'startWhatsApp', 'stopWhatsApp', 'restartWhatsApp', 'logoutWhatsApp',
    'getWhatsAppQR', 'sendTestMessage', 'getMessageLog',
    'getWhatsAppConfig', 'saveWhatsAppConfig', 'resetWhatsAppConfig', 'testWhatsAppConfig',
  ]);
  api.getWhatsAppStatus.and.returnValue(of(status('WORKING')));
  api.getMessageLog.and.returnValue(of([msg(1)]));
  api.getWhatsAppConfig.and.returnValue(of(config()));
  return api;
}

const text = (f: ComponentFixture<unknown>) => (f.nativeElement as HTMLElement).textContent ?? '';
const buttonByText = (f: ComponentFixture<unknown>, label: string) =>
  Array.from((f.nativeElement as HTMLElement).querySelectorAll('button'))
    .find(b => b.textContent?.trim() === label) as HTMLButtonElement;

describe('WhatsappComponent', () => {
  let api: ApiSpy;
  let events: FakeEvents;
  let fixture: ComponentFixture<WhatsappComponent>;
  let c: WhatsappComponent;

  function create(init = true) {
    fixture = TestBed.createComponent(WhatsappComponent);
    c = fixture.componentInstance;
    if (init) fixture.detectChanges();
  }

  beforeEach(() => {
    api = makeApi();
    events = new FakeEvents();
    TestBed.configureTestingModule({
      imports: [WhatsappComponent],
      providers: [
        { provide: ApiService, useValue: api },
        { provide: WhatsAppEventsService, useValue: events },
        // Injected by the component but not used by it.
        { provide: AttendanceService, useValue: {} },
      ],
    });
  });

  describe('initial load', () => {
    it('fetches status, the first message page and the settings, then renders them', () => {
      create();

      expect(api.getWhatsAppStatus).toHaveBeenCalledTimes(1);
      expect(api.getMessageLog).toHaveBeenCalledOnceWith({ ...EMPTY_MESSAGE_FILTER }, { limit: 50 });
      expect(api.getWhatsAppConfig).toHaveBeenCalledTimes(1);
      expect(events.stream$).toHaveBeenCalledTimes(1);

      expect(c.status?.status).toBe('WORKING');
      expect(c.messages.map(m => m.id)).toEqual([1]);
      expect(c.hasMore).toBeFalse();
      expect(c.config?.baseUrl).toBe('http://waha:3000');

      const t = text(fixture);
      expect(t).toContain('🟢 Terhubung');
      expect(t).toContain('6281234567');
      expect(t).toContain('Luring');
      expect(t).toContain('Halo kak');
      expect(t).not.toContain('Muat lebih banyak');
    });

    it('offers "load more" only when a full page of 50 came back', () => {
      api.getMessageLog.and.returnValue(of(Array.from({ length: 50 }, (_, i) => msg(100 - i))));
      create();

      expect(c.hasMore).toBeTrue();
      expect(text(fixture)).toContain('Muat lebih banyak');
    });

    it('shows the empty-log text, which changes when a filter is active', () => {
      api.getMessageLog.and.returnValue(of([]));
      create();
      expect(text(fixture)).toContain('Belum ada pesan.');

      c.filter.direction = 'inbound';
      c.onFilterPicked();
      fixture.detectChanges();
      expect(text(fixture)).toContain('Tidak ada pesan yang cocok dengan filter ini.');
      expect(text(fixture)).toContain('Hapus filter');
    });

    it('shows an error and leaves the form blank when the settings cannot be loaded', () => {
      api.getWhatsAppConfig.and.returnValue(throwError(() => ({ status: 500 })));
      create();

      expect(c.config).toBeNull();
      expect(c.form).toEqual({ baseUrl: '', sessionName: '', apiKey: '', hmacKey: '' });
      expect(c.configError).toBe('Pengaturan koneksi tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
      expect(text(fixture)).toContain('Pengaturan koneksi tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
    });
  });

  describe('live event stream', () => {
    it('a status event flips the badge to LIVE and applies the new status', () => {
      create();
      events.subject.next({ type: 'status', data: status('STARTING') });
      fixture.detectChanges();

      expect(c.live).toBeTrue();
      expect(c.status?.status).toBe('STARTING');
      expect(text(fixture)).toContain('Daring');
      expect(text(fixture)).toContain('🟡 Memulai…');
    });

    it('a new message is prepended; an ack for a row on screen replaces it in place', () => {
      api.getMessageLog.and.returnValue(of([msg(2), msg(1)]));
      create();

      events.subject.next({ type: 'message', data: msg(3, { content: 'baru' }) });
      expect(c.messages.map(m => m.id)).toEqual([3, 2, 1]);

      events.subject.next({ type: 'message', data: msg(2, { status: 'read' }) });
      expect(c.messages.map(m => m.id)).toEqual([3, 2, 1]);
      expect(c.messages[1].status).toBe('read');
      expect(c.hiddenNew).toBe(0);
      expect(c.live).toBeTrue();
    });

    it('a new message outside the filter is counted, not shown, and the pill clears the filter', () => {
      create();
      c.filter.direction = 'inbound';
      events.subject.next({ type: 'message', data: msg(5, { direction: 'outbound' }) });
      fixture.detectChanges();

      expect(c.messages.map(m => m.id)).toEqual([1]);
      expect(c.hiddenNew).toBe(1);
      const pill = (fixture.nativeElement as HTMLElement).querySelector('.wa-newpill') as HTMLButtonElement;
      expect(pill.textContent).toContain('1 pesan baru di luar filter');

      api.getMessageLog.calls.reset();
      pill.click();
      expect(c.filter).toEqual({ ...EMPTY_MESSAGE_FILTER });
      expect(c.hiddenNew).toBe(0);
      expect(api.getMessageLog).toHaveBeenCalledOnceWith({ ...EMPTY_MESSAGE_FILTER }, { limit: 50 });
    });

    it('an ack that pushes a visible row out of the filter removes the row', () => {
      api.getMessageLog.and.returnValue(of([msg(2, { status: 'sent' }), msg(1, { status: 'sent' })]));
      create();
      c.filter.status = 'sent';
      events.subject.next({ type: 'message', data: msg(2, { status: 'read' }) });

      expect(c.messages.map(m => m.id)).toEqual([1]);
      expect(c.hiddenNew).toBe(0);
    });

    it('goes OFFLINE when the stream errors', () => {
      create();
      events.subject.next({ type: 'status', data: status('WORKING') });
      events.subject.error(new Error('down'));
      fixture.detectChanges();

      expect(c.live).toBeFalse();
      expect(text(fixture)).toContain('Luring');
    });

    it('goes OFFLINE when the stream completes', () => {
      create();
      events.subject.next({ type: 'status', data: status('WORKING') });
      expect(c.live).toBeTrue();
      events.subject.complete();
      expect(c.live).toBeFalse();
    });

    it('reconnects by itself with backoff, re-reading status and the log', fakeAsync(() => {
      create();
      expect(events.stream$).toHaveBeenCalledTimes(1);
      events.subject.error(new Error('down'));
      expect(c.live).toBeFalse();

      // A dead Subject would error again at once; the new connection is fresh.
      events.subject = new Subject<WhatsAppEvent>();
      tick(999);
      expect(events.stream$).toHaveBeenCalledTimes(1);
      tick(1);
      expect(events.stream$).toHaveBeenCalledTimes(2);
      expect(api.getWhatsAppStatus).toHaveBeenCalledTimes(2);
      expect(events.active).toBe(1);

      const logReads = api.getMessageLog.calls.count();
      events.subject.next({ type: 'status', data: status('WORKING') });
      expect(c.live).toBeTrue();
      expect(api.getMessageLog.calls.count()).toBe(logReads + 1);
    }));

    it('backs off further on each failed attempt, capped at 30 s', fakeAsync(() => {
      create();
      // Every attempt fails at once against the errored Subject.
      events.subject.error(new Error('down'));
      tick(1000); // attempt 2
      tick(2000); // attempt 3
      tick(4000); // attempt 4
      expect(events.stream$).toHaveBeenCalledTimes(4);
      tick(7999);
      expect(events.stream$).toHaveBeenCalledTimes(4);
      tick(1);
      expect(events.stream$).toHaveBeenCalledTimes(5);
      fixture.destroy();
      tick(60000);
      expect(events.stream$).toHaveBeenCalledTimes(5);
    }));

    it('Refresh reconnects at once while the stream is down', fakeAsync(() => {
      create();
      events.subject.complete();
      events.subject = new Subject<WhatsAppEvent>();
      buttonByText(fixture, 'Muat ulang').click();
      expect(events.stream$).toHaveBeenCalledTimes(2);
      tick(30000); // the pending backoff was cancelled
      expect(events.stream$).toHaveBeenCalledTimes(2);
    }));

    it('Refresh leaves a live stream alone', () => {
      create();
      events.subject.next({ type: 'status', data: status('WORKING') });
      buttonByText(fixture, 'Muat ulang').click();
      expect(events.stream$).toHaveBeenCalledTimes(1);
    });

    it('re-subscribing drops the previous stream subscription first', () => {
      create();
      expect(events.active).toBe(1);
      (c as any).subscribeToEvents();
      expect(events.stream$).toHaveBeenCalledTimes(2);
      expect(events.active).toBe(1);
    });

    it('destroy closes the stream', () => {
      create();
      fixture.destroy();
      expect(events.active).toBe(0);
    });

    it('destroy before init is safe (no stream to close)', () => {
      create(false);
      expect(() => c.ngOnDestroy()).not.toThrow();
      expect(events.stream$).not.toHaveBeenCalled();
    });
  });

  describe('live-row filter (mirrors the server)', () => {
    /** Pushes `m` live under `filter`; true when it landed in the visible list. */
    function passes(filter: Partial<WhatsAppMessageFilter>, m: WhatsAppMessage): boolean {
      c.messages = [];
      c.hiddenNew = 0;
      c.filter = { ...EMPTY_MESSAGE_FILTER, ...filter };
      events.subject.next({ type: 'message', data: m });
      const shown = c.messages.length === 1;
      expect(c.hiddenNew).toBe(shown ? 0 : 1);
      return shown;
    }

    beforeEach(() => create());

    it('no filter lets everything through', () => {
      expect(passes({}, msg(1))).toBeTrue();
    });

    it('direction, status, context and recipient type must match exactly when set', () => {
      expect(passes({ direction: 'outbound' }, msg(1, { direction: 'outbound' }))).toBeTrue();
      expect(passes({ direction: 'outbound' }, msg(1, { direction: 'inbound' }))).toBeFalse();
      expect(passes({ status: 'sent' }, msg(1, { status: 'sent' }))).toBeTrue();
      expect(passes({ status: 'read' }, msg(1, { status: 'sent' }))).toBeFalse();
      expect(passes({ context: 'manual' }, msg(1, { context: 'manual' }))).toBeTrue();
      expect(passes({ context: 'reminder' }, msg(1, { context: 'manual' }))).toBeFalse();
      expect(passes({ contactType: 'student' }, msg(1, { contactType: 'student' }))).toBeTrue();
      expect(passes({ contactType: 'student' }, msg(1, { contactType: 'instructor' }))).toBeFalse();
    });

    it('text search is a case-insensitive substring of the content; a row with no content never matches', () => {
      expect(passes({ q: 'HALO' }, msg(1, { content: 'Halo kak' }))).toBeTrue();
      expect(passes({ q: 'bayar' }, msg(1, { content: 'Halo kak' }))).toBeFalse();
      expect(passes({ q: 'halo' }, msg(1, { content: null as unknown as string }))).toBeFalse();
    });

    it('the phone box matches a normalised number fragment', () => {
      expect(passes({ phone: '0811-11' }, msg(1, { phoneNumber: '6281111222' }))).toBeTrue();
      expect(passes({ phone: '0899' }, msg(1, { phoneNumber: '6281111222', contactName: 'Budi' }))).toBeFalse();
      expect(passes({ phone: '0811' }, msg(1, { phoneNumber: null as unknown as string, contactName: null }))).toBeFalse();
    });

    it('the phone box also matches a contact name, so a name search does not let every row through', () => {
      expect(passes({ phone: 'aul' }, msg(1, { contactName: 'Aulia Rahman' }))).toBeTrue();
      expect(passes({ phone: 'Aulia' }, msg(1, { contactName: 'Budi' }))).toBeFalse();
      expect(passes({ phone: 'aul' }, msg(1, { contactName: null }))).toBeFalse();
    });

    it('a whitespace-only phone box is no filter, as the server (which trims it) treats it', () => {
      // It used to hide every live row while the server's list showed them all.
      expect(passes({ phone: '   ' }, msg(1, { contactName: 'Aulia' }))).toBeTrue();
    });
  });

  describe('filters and paging', () => {
    it('typed filters are debounced to one request 300ms after the last keystroke', fakeAsync(() => {
      create();
      api.getMessageLog.calls.reset();

      c.filter.phone = '08';
      c.onFilterTyped();
      tick(200);
      c.filter.phone = '0811';
      c.onFilterTyped();
      tick(299);
      expect(api.getMessageLog).not.toHaveBeenCalled();
      tick(1);
      expect(api.getMessageLog).toHaveBeenCalledOnceWith(
        { ...EMPTY_MESSAGE_FILTER, phone: '0811' }, { limit: 50 });
      fixture.destroy();
    }));

    it('picked filters reload immediately and reset the hidden counter and the expanded row', () => {
      create();
      c.hiddenNew = 4;
      c.expandedId = 1;
      api.getMessageLog.calls.reset();
      api.getMessageLog.and.returnValue(of([msg(9, { context: 'reminder' })]));

      c.filter.context = 'reminder';
      c.onFilterPicked();

      expect(api.getMessageLog).toHaveBeenCalledOnceWith(
        { ...EMPTY_MESSAGE_FILTER, context: 'reminder' }, { limit: 50 });
      expect(c.hiddenNew).toBe(0);
      expect(c.expandedId).toBeNull();
      expect(c.messages.map(m => m.id)).toEqual([9]);
    });

    it('hasActiveFilter is true as soon as any field is non-empty', () => {
      create();
      expect(c.hasActiveFilter()).toBeFalse();
      c.filter.q = 'x';
      expect(c.hasActiveFilter()).toBeTrue();
    });

    it('clearFilters resets every field and reloads', () => {
      create();
      c.filter = { phone: '08', direction: 'inbound', status: 'read', context: 'manual', contactType: 'lead', q: 'x' };
      api.getMessageLog.calls.reset();
      c.clearFilters();
      expect(c.filter).toEqual({ ...EMPTY_MESSAGE_FILTER });
      expect(api.getMessageLog).toHaveBeenCalledOnceWith({ ...EMPTY_MESSAGE_FILTER }, { limit: 50 });
    });

    it('the reload uses the latest filter object, not a stale copy', () => {
      create();
      c.filter.status = 'failed';
      api.getMessageLog.calls.reset();
      c.loadMessages();
      expect(api.getMessageLog.calls.mostRecent().args[0]).toEqual({ ...EMPTY_MESSAGE_FILTER, status: 'failed' });
    });

    it('loadMore fetches the page before the oldest row and appends it', () => {
      const firstPage = Array.from({ length: 50 }, (_, i) => msg(200 - i));
      api.getMessageLog.and.returnValue(of(firstPage));
      create();

      const next = new Subject<WhatsAppMessage[]>();
      api.getMessageLog.and.returnValue(next.asObservable());
      c.filter.direction = 'outbound';
      c.loadMore();
      expect(c.loadingMore).toBeTrue();
      expect(api.getMessageLog).toHaveBeenCalledWith(
        { ...EMPTY_MESSAGE_FILTER, direction: 'outbound' }, { before: 151, limit: 50 });

      // A second click while the first is in flight does nothing.
      c.loadMore();
      expect(api.getMessageLog).toHaveBeenCalledTimes(2);

      next.next([msg(150), msg(149)]);
      expect(c.loadingMore).toBeFalse();
      expect(c.messages.length).toBe(52);
      expect(c.messages.slice(-2).map(m => m.id)).toEqual([150, 149]);
      expect(c.hasMore).toBeFalse();
    });

    it('loadMore keeps offering more when another full page arrives, via the button', () => {
      api.getMessageLog.and.returnValue(of(Array.from({ length: 50 }, (_, i) => msg(200 - i))));
      create();
      api.getMessageLog.and.returnValue(of(Array.from({ length: 50 }, (_, i) => msg(150 - i))));

      buttonByText(fixture, 'Muat lebih banyak').click();
      expect(c.messages.length).toBe(100);
      expect(c.hasMore).toBeTrue();
    });

    it('loadMore with an empty list does nothing', () => {
      api.getMessageLog.and.returnValue(of([]));
      create();
      api.getMessageLog.calls.reset();
      c.loadMore();
      expect(api.getMessageLog).not.toHaveBeenCalled();
      expect(c.loadingMore).toBeFalse();
    });
  });

  describe('rows', () => {
    it('clicking a failed row toggles its error detail; rows without a detail do nothing', () => {
      api.getMessageLog.and.returnValue(of([
        msg(2, { status: 'failed', errorDetail: 'number not on WhatsApp' }),
        msg(1),
      ]));
      create();
      const rows = () => (fixture.nativeElement as HTMLElement).querySelectorAll('tbody tr');

      (rows()[1] as HTMLElement).click();
      expect(c.expandedId).toBeNull();

      (rows()[0] as HTMLElement).click();
      fixture.detectChanges();
      expect(c.expandedId).toBe(2);
      expect(text(fixture)).toContain('number not on WhatsApp');

      (rows()[0] as HTMLElement).click();
      fixture.detectChanges();
      expect(c.expandedId).toBeNull();
      expect(text(fixture)).not.toContain('number not on WhatsApp');
    });

    it('renders the recipient as name + Indonesian role, or "Tidak dikenal"', () => {
      api.getMessageLog.and.returnValue(of([
        msg(3, { contactName: 'Aulia', contactType: 'student' }),
        msg(2, { contactName: null, contactType: 'unknown' }),
      ]));
      create();
      const cells = Array.from((fixture.nativeElement as HTMLElement).querySelectorAll('.wa-contact'))
        .map(td => Array.from(td.querySelectorAll('span')).map(s => s.textContent?.trim()));
      expect(cells).toEqual([['Aulia', 'Murid'], ['Tidak dikenal']]);
    });

    it('contactLabel maps known types, passes unknown values through, and blanks empties', () => {
      create(false);
      expect(c.contactLabel('instructor')).toBe('Instruktur');
      expect(c.contactLabel('lead')).toBe('Calon murid');
      expect(c.contactLabel('robot')).toBe('robot');
      expect(c.contactLabel('')).toBe('');
      expect(c.contactLabel(null)).toBe('');
      expect(c.contactLabel(undefined)).toBe('');
    });
  });

  describe('session actions', () => {
    const cases: [string, keyof ApiSpy, (c: WhatsappComponent) => void][] = [
      ['Start', 'startWhatsApp', x => x.start()],
      ['Stop', 'stopWhatsApp', x => x.stop()],
      ['Mulai ulang', 'restartWhatsApp', x => x.restart()],
      ['Logout', 'logoutWhatsApp', x => x.logout()],
    ];

    for (const [label, method, run] of cases) {
      it(`${label} calls ${String(method)} and applies the returned status`, () => {
        create();
        (api[method] as jasmine.Spy).and.returnValue(of(status('STOPPED')));
        run(c);
        expect(api[method] as jasmine.Spy).toHaveBeenCalledTimes(1);
        expect(c.busy).toBeFalse();
        expect(c.status?.status).toBe('STOPPED');
      });
    }

    it('a failed action shows the error and re-reads the real status', () => {
      create();
      api.logoutWhatsApp.and.returnValue(throwError(() => ({ status: 502, error: { error: 'WAHA tidak dapat dihubungi' } })));
      api.getWhatsAppStatus.calls.reset();
      c.logout();
      fixture.detectChanges();
      expect(c.busy).toBeFalse();
      expect(c.actionError).toBe('WAHA tidak dapat dihubungi');
      expect(api.getWhatsAppStatus).toHaveBeenCalledTimes(1);
      expect(c.status?.status).toBe('WORKING');
      expect(text(fixture)).toContain('WAHA tidak dapat dihubungi');
    });

    it('a log that cannot be read says so instead of "Belum ada pesan"', () => {
      api.getMessageLog.and.returnValue(throwError(() => ({ status: 500 })));
      create();
      expect(c.logError).toContain('Riwayat pesan tidak bisa dimuat');
      expect(text(fixture)).toContain('Riwayat pesan tidak bisa dimuat');
      expect(text(fixture)).not.toContain('Belum ada pesan');
    });

    it('buttons are disabled while an action is in flight', () => {
      create();
      const pending = new Subject<WhatsAppStatus>();
      api.startWhatsApp.and.returnValue(pending.asObservable());

      buttonByText(fixture, 'Mulai').click();
      fixture.detectChanges();
      expect(c.busy).toBeTrue();
      expect(buttonByText(fixture, 'Mulai ulang').disabled).toBeTrue();

      pending.next(status('STARTING'));
      fixture.detectChanges();
      expect(c.busy).toBeFalse();
      expect(buttonByText(fixture, 'Mulai ulang').disabled).toBeFalse();
      expect(text(fixture)).toContain('🟡 Memulai…');
    });

    // A failed read used to come back as a bundled "STOPPED", which looked
    // like WAHA's real state and invited a needless Start or Restart.
    it('a failed status read keeps the last known status and says so', () => {
      create();
      expect(c.status?.status).toBe('WORKING');
      api.getWhatsAppStatus.and.returnValue(throwError(() => ({ status: 502 })));
      buttonByText(fixture, 'Muat ulang').click();
      fixture.detectChanges();
      expect(c.status?.status).toBe('WORKING');
      expect(text(fixture)).toContain('Status WhatsApp tidak bisa dibaca');

      api.getWhatsAppStatus.and.returnValue(of(status('WORKING')));
      c.loadStatus();
      fixture.detectChanges();
      expect(text(fixture)).not.toContain('Status WhatsApp tidak bisa dibaca');
    });

    it('Refresh re-reads the status', () => {
      create();
      api.getWhatsAppStatus.and.returnValue(of(status('FAILED')));
      buttonByText(fixture, 'Muat ulang').click();
      fixture.detectChanges();
      expect(api.getWhatsAppStatus).toHaveBeenCalledTimes(2);
      expect(text(fixture)).toContain('🔴 Terputus');
    });
  });

  describe('QR pairing', () => {
    let created: string[];

    beforeEach(() => {
      created = [];
      spyOn(URL, 'createObjectURL').and.callFake(() => {
        const u = `data:,qr${created.length + 1}`;
        created.push(u);
        return u;
      });
      spyOn(URL, 'revokeObjectURL');
    });

    it('a connected session never polls the QR or revokes anything', () => {
      create();
      expect(api.getWhatsAppQR).not.toHaveBeenCalled();
      expect(URL.revokeObjectURL).not.toHaveBeenCalled();
      expect(c.qrUrl).toBeNull();
    });

    it('SCAN_QR_CODE loads the QR, polls every 5s replacing (and revoking) the old image, then stops when paired', fakeAsync(() => {
      const blob = new Blob(['png'], { type: 'image/png' });
      api.getWhatsAppQR.and.returnValue(of(blob));
      api.getWhatsAppStatus.and.returnValue(of(status('SCAN_QR_CODE')));
      create();

      expect(api.getWhatsAppQR).toHaveBeenCalledTimes(1);
      expect(URL.createObjectURL).toHaveBeenCalledWith(blob);
      expect(c.qrUrl).not.toBeNull();
      fixture.detectChanges();
      expect(text(fixture)).toContain('Pindai kode QR');
      expect((fixture.nativeElement as HTMLElement).querySelector('img.wa-qr-img')).not.toBeNull();

      tick(5000);
      expect(api.getWhatsAppQR).toHaveBeenCalledTimes(2);
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('data:,qr1');

      // A repeated SCAN_QR_CODE status reloads now but does not start a second timer.
      events.subject.next({ type: 'status', data: status('SCAN_QR_CODE') });
      expect(api.getWhatsAppQR).toHaveBeenCalledTimes(3);
      tick(5000);
      expect(api.getWhatsAppQR).toHaveBeenCalledTimes(4);

      // Paired: polling stops and the last object URL is released.
      events.subject.next({ type: 'status', data: status('WORKING') });
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('data:,qr4');
      expect(c.qrUrl).toBeNull();
      tick(15000);
      expect(api.getWhatsAppQR).toHaveBeenCalledTimes(4);
      fixture.detectChanges();
      expect(text(fixture)).not.toContain('Pindai kode QR');
    }));

    it('a QR fetch failure leaves the image hidden and keeps polling', fakeAsync(() => {
      api.getWhatsAppQR.and.returnValue(throwError(() => ({ status: 502 })));
      api.getWhatsAppStatus.and.returnValue(of(status('SCAN_QR_CODE')));
      create();

      expect(c.qrUrl).toBeNull();
      expect(URL.createObjectURL).not.toHaveBeenCalled();
      expect(text(fixture)).toContain('Memuat QR…');
      tick(5000);
      expect(api.getWhatsAppQR).toHaveBeenCalledTimes(2);
      fixture.destroy();
    }));

    it('destroy stops polling and revokes the current image', fakeAsync(() => {
      api.getWhatsAppQR.and.returnValue(of(new Blob(['png'])));
      api.getWhatsAppStatus.and.returnValue(of(status('SCAN_QR_CODE')));
      create();

      fixture.destroy();
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('data:,qr1');
      tick(20000);
      expect(api.getWhatsAppQR).toHaveBeenCalledTimes(1);
    }));
  });

  describe('test message', () => {
    it('does nothing without both a phone and a text', () => {
      create();
      c.testPhone = '';
      c.testText = 'halo';
      c.sendTest();
      c.testPhone = '0811';
      c.testText = '';
      c.sendTest();
      expect(api.sendTestMessage).not.toHaveBeenCalled();
    });

    it('sends, says it is queued, clears the text (keeps the number) and reloads the log', () => {
      create();
      const pending = new Subject<WhatsAppMessage>();
      api.sendTestMessage.and.returnValue(pending.asObservable());
      c.testPhone = '08111';
      c.testText = 'tes';
      c.sendNotice = 'old';

      c.sendTest();
      expect(c.sending).toBeTrue();
      expect(c.sendNotice).toBe('');
      expect(api.sendTestMessage).toHaveBeenCalledOnceWith('08111', 'tes');

      api.getMessageLog.calls.reset();
      pending.next(msg(50, { status: 'queued' }));
      fixture.detectChanges();
      expect(c.sending).toBeFalse();
      // Queued, not sent: it may wait out quiet hours.
      expect(c.sendNotice).toContain('antrean');
      expect(c.sendNotice).not.toContain('terkirim');
      expect(c.testText).toBe('');
      expect(c.testPhone).toBe('08111');
      expect(api.getMessageLog).toHaveBeenCalledTimes(1);
      expect(text(fixture)).toContain('antrean');
    });

    it('a failure keeps the typed message and shows the gateway\'s reason', () => {
      create();
      api.sendTestMessage.and.returnValue(throwError(() => ({
        status: 400, error: { error: 'Nomor WhatsApp tidak valid (10–15 digit dengan kode negara)' },
      })));
      c.testPhone = '08111';
      c.testText = 'tes panjang yang sudah diketik';
      c.sendTest();
      expect(c.sending).toBeFalse();
      expect(c.sendNotice).toContain('Nomor WhatsApp tidak valid');
      expect(c.testText).toBe('tes panjang yang sudah diketik');
    });

    it('a failure with no reason from the gateway says so plainly', () => {
      create();
      api.sendTestMessage.and.returnValue(throwError(() => ({ status: 0 })));
      c.testPhone = '08111';
      c.testText = 'tes';
      c.sendTest();
      expect(c.sendNotice).toBe('Pesan tidak bisa dikirim. Periksa nomornya, lalu coba lagi.');
      expect(c.testText).toBe('tes');
    });
  });

  it('the status filter offers queued and blocked, the messages that have not gone out', () => {
    create();
    const select = fixture.nativeElement.querySelector('select[aria-label="Status"]') as HTMLSelectElement;
    const values = Array.from(select.options).map(o => o.value);
    expect(values).toContain('queued');
    expect(values).toContain('blocked');
  });

  describe('connection settings', () => {
    it('only database overrides are put in the boxes; environment values stay placeholders', () => {
      api.getWhatsAppConfig.and.returnValue(of(config({
        baseUrl: 'http://custom:3000', sessionName: 'kantor',
        source: { baseUrl: 'db', apiKey: 'db', hmacKey: 'env', sessionName: 'db' },
      })));
      create();
      expect(c.form).toEqual({ baseUrl: 'http://custom:3000', sessionName: 'kantor', apiKey: '', hmacKey: '' });
    });

    it('environment sources leave the boxes blank', () => {
      create();
      expect(c.form).toEqual({ baseUrl: '', sessionName: '', apiKey: '', hmacKey: '' });
    });

    it('the settings panel opens from its button and shows sources and secret placeholders', () => {
      api.getWhatsAppConfig.and.returnValue(of(config({
        apiKeySet: true, hmacKeySet: false,
        source: { baseUrl: 'env', apiKey: 'db', hmacKey: 'env', sessionName: 'env' },
      })));
      create();
      expect(text(fixture)).not.toContain('Host WAHA');

      buttonByText(fixture, 'Ubah').click();
      fixture.detectChanges();
      expect(c.showSettings).toBeTrue();
      expect(text(fixture)).toContain('Host WAHA');
      expect(buttonByText(fixture, 'Tutup')).toBeTruthy();

      const inputs = Array.from((fixture.nativeElement as HTMLElement)
        .querySelectorAll<HTMLInputElement>('.wa-settings input'));
      expect(inputs.map(i => i.placeholder)).toEqual([
        'http://waha:3000',
        'default',
        'Tersimpan di sini — biarkan kosong agar tidak berubah',
        'Belum diatur',
      ]);
    });

    it('secretPlaceholder distinguishes unset, stored here, and supplied by the environment', () => {
      create(false);
      expect(c.secretPlaceholder(false, 'db')).toBe('Belum diatur');
      expect(c.secretPlaceholder(true, 'db')).toBe('Tersimpan di sini — biarkan kosong agar tidak berubah');
      expect(c.secretPlaceholder(true, 'env')).toBe('Dari environment — isi untuk menggantinya');
      expect(c.secretPlaceholder(true)).toBe('Dari environment — isi untuk menggantinya');
    });

    describe('testConfig', () => {
      function runTest(r: Observable<WhatsAppConfigTest>) {
        api.testWhatsAppConfig.and.returnValue(r);
        c.configNotice = 'stale';
        c.configError = 'stale';
        c.testConfig();
      }

      beforeEach(() => create());

      it('probes the form as typed and names the session it found', () => {
        c.form = { baseUrl: 'http://x:3000', sessionName: 'kantor', apiKey: 'k', hmacKey: '' };
        runTest(of({ ok: true, sessionExists: true, sessionCount: 1 }));
        expect(api.testWhatsAppConfig).toHaveBeenCalledOnceWith(c.form);
        expect(c.testingConfig).toBeFalse();
        expect(c.configError).toBe('');
        expect(c.configNotice).toBe('Terhubung. Sesi "kantor" ditemukan.');
      });

      it('falls back to the configured session name when the box is blank', () => {
        runTest(of({ ok: true, sessionExists: true }));
        expect(c.configNotice).toBe('Terhubung. Sesi "default" ditemukan.');
      });

      it('still reports success when the settings never loaded, without quoting a name it lacks', () => {
        c.config = null;
        runTest(of({ ok: true, sessionExists: true }));
        // It used to read 'Sesi "undefined" ditemukan.'
        expect(c.configNotice).toBe('Terhubung. Sesi ditemukan.');
      });

      it('connected but the session does not exist yet: says so with the server session count', () => {
        runTest(of({ ok: true, sessionExists: false, sessionCount: 3 }));
        expect(c.configNotice).toBe(
          'Terhubung, tetapi sesi ini belum ada. Pilih Mulai untuk membuatnya. (3 sesi di server)');
      });

      it('an unreachable server reports its reason, or a generic one', () => {
        runTest(of({ ok: false, error: 'ECONNREFUSED' }));
        expect(c.configError).toBe('Tidak dapat terhubung: ECONNREFUSED');
        expect(c.configNotice).toBe('');

        runTest(of({ ok: false }));
        expect(c.configError).toBe('Tidak dapat terhubung: gagal');
      });

      it('an HTTP error shows the server message, or a generic one', () => {
        runTest(throwError(() => ({ status: 400, error: { error: 'baseUrl tidak valid' } })));
        expect(c.testingConfig).toBeFalse();
        expect(c.configError).toBe('baseUrl tidak valid');

        runTest(throwError(() => ({ status: 0, error: null })));
        expect(c.configError).toBe('Uji koneksi tidak berhasil. Periksa host dan kunci, lalu coba lagi.');

        runTest(throwError(() => undefined));
        expect(c.configError).toBe('Uji koneksi tidak berhasil. Periksa host dan kunci, lalu coba lagi.');
      });

      it('disables the settings buttons while testing', () => {
        c.showSettings = true;
        const pending = new Subject<WhatsAppConfigTest>();
        runTest(pending.asObservable());
        fixture.detectChanges();
        expect(buttonByText(fixture, 'Menguji…').disabled).toBeTrue();
        expect(buttonByText(fixture, 'Simpan').disabled).toBeTrue();
        pending.next({ ok: true, sessionExists: true });
        fixture.detectChanges();
        expect(buttonByText(fixture, 'Uji koneksi').disabled).toBeFalse();
      });
    });

    describe('saveConfig', () => {
      beforeEach(() => create());

      it('saves the form, shows the stored values and re-reads the status', () => {
        c.form = { baseUrl: 'http://new:3000', sessionName: '', apiKey: 'secret', hmacKey: '' };
        const saved = config({
          baseUrl: 'http://new:3000',
          source: { baseUrl: 'db', apiKey: 'db', hmacKey: 'env', sessionName: 'env' },
        });
        api.saveWhatsAppConfig.and.returnValue(of(saved));
        c.configError = 'stale';

        c.saveConfig();

        expect(api.saveWhatsAppConfig).toHaveBeenCalledOnceWith(
          { baseUrl: 'http://new:3000', sessionName: '', apiKey: 'secret', hmacKey: '' });
        expect(c.savingConfig).toBeFalse();
        expect(c.config).toBe(saved);
        // The key box is cleared: the secret is never echoed back into the form.
        expect(c.form).toEqual({ baseUrl: 'http://new:3000', sessionName: '', apiKey: '', hmacKey: '' });
        expect(c.configNotice).toBe('Pengaturan tersimpan.');
        expect(c.configError).toBe('');
        expect(api.getWhatsAppStatus).toHaveBeenCalledTimes(2);
      });

      it('a failed save shows the server message, or a generic one, and does not claim success', () => {
        api.saveWhatsAppConfig.and.returnValue(throwError(() => ({ status: 400, error: { error: 'URL wajib http' } })));
        c.saveConfig();
        expect(c.savingConfig).toBeFalse();
        expect(c.configError).toBe('URL wajib http');
        expect(c.configNotice).toBe('');

        api.saveWhatsAppConfig.and.returnValue(throwError(() => ({ status: 500 })));
        c.saveConfig();
        expect(c.configError).toBe('Pengaturan belum tersimpan. Periksa isiannya, lalu coba lagi.');
        expect(api.getWhatsAppStatus).toHaveBeenCalledTimes(1);
      });

      it('marks the save as in flight', () => {
        const pending = new Subject<WhatsAppConfig>();
        api.saveWhatsAppConfig.and.returnValue(pending.asObservable());
        c.saveConfig();
        expect(c.savingConfig).toBeTrue();
        pending.next(config());
        expect(c.savingConfig).toBeFalse();
      });
    });

    describe('resetConfig', () => {
      beforeEach(() => create());

      it('does nothing unless the manager confirms', () => {
        spyOn(window, 'confirm').and.returnValue(false);
        c.resetConfig();
        expect(window.confirm).toHaveBeenCalled();
        expect(api.resetWhatsAppConfig).not.toHaveBeenCalled();
      });

      it('on confirm, drops overrides, blanks the form and re-reads the status', () => {
        spyOn(window, 'confirm').and.returnValue(true);
        c.form = { baseUrl: 'http://x', sessionName: 'y', apiKey: 'z', hmacKey: 'w' };
        api.resetWhatsAppConfig.and.returnValue(of(config()));
        c.resetConfig();
        expect(api.resetWhatsAppConfig).toHaveBeenCalledTimes(1);
        expect(c.savingConfig).toBeFalse();
        expect(c.form).toEqual({ baseUrl: '', sessionName: '', apiKey: '', hmacKey: '' });
        expect(c.configNotice).toBe('Koneksi kembali memakai pengaturan environment.');
        expect(api.getWhatsAppStatus).toHaveBeenCalledTimes(2);
      });

      it('a failed reset shows an error', () => {
        spyOn(window, 'confirm').and.returnValue(true);
        c.configNotice = 'stale';
        api.resetWhatsAppConfig.and.returnValue(throwError(() => ({ status: 500 })));
        c.resetConfig();
        expect(c.savingConfig).toBeFalse();
        expect(c.configNotice).toBe('');
        expect(c.configError).toBe('Pengaturan belum dikembalikan ke environment. Coba lagi.');
        fixture.detectChanges();
        expect(text(fixture)).toContain('Pengaturan belum dikembalikan ke environment. Coba lagi.');
      });
    });
  });

  describe('badge', () => {
    it('maps each session state to a label and class', () => {
      create(false);
      // Not read yet: unknown, not "disconnected".
      expect(c.badge()).toEqual({ label: '⚪ Status belum diketahui', cls: 'unknown' });
      c.status = status('WORKING');
      expect(c.badge()).toEqual({ label: '🟢 Terhubung', cls: 'ok' });
      c.status = status('SCAN_QR_CODE');
      expect(c.badge()).toEqual({ label: '🟡 Menunggu pindai QR', cls: 'warn' });
      c.status = status('STARTING');
      expect(c.badge()).toEqual({ label: '🟡 Memulai…', cls: 'warn' });
      c.status = status('STOPPED');
      expect(c.badge()).toEqual({ label: '🔴 Terputus', cls: 'down' });
      c.status = status('FAILED');
      expect(c.badge()).toEqual({ label: '🔴 Terputus', cls: 'down' });
    });
  });
});

/**
 * The same screen against the real ApiService. Status and the message log fall
 * back to mock data when the gateway is down; the connection settings
 * deliberately do not — a settings form that invented values would misreport
 * how the connection is really configured.
 */
describe('WhatsappComponent with the real ApiService (fallback contract)', () => {
  const base = `${environment.apiBaseUrl}/api/admin/whatsapp`;
  let http: HttpTestingController;
  let fixture: ComponentFixture<WhatsappComponent>;
  let c: WhatsappComponent;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [WhatsappComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: WhatsAppEventsService, useValue: new FakeEvents() },
        { provide: AttendanceService, useValue: {} },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(WhatsappComponent);
    c = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => http.verify());

  function flushInitial(opts: { configFails: boolean }) {
    http.expectOne(`${base}/status`).flush('down', { status: 500, statusText: 'Server Error' });
    http.expectOne(r => r.url === `${base}/messages` && r.params.get('limit') === '50' && r.params.keys().length === 1)
      .flush('down', { status: 500, statusText: 'Server Error' });
    const cfgReq = http.expectOne(`${base}/config`);
    expect(cfgReq.request.method).toBe('GET');
    if (opts.configFails) cfgReq.flush('down', { status: 500, statusText: 'Server Error' });
    else cfgReq.flush(config());
  }

  it('gateway down: the status, the log and the settings show an error instead of invented values', () => {
    flushInitial({ configFails: true });
    fixture.detectChanges();

    // No bundled "STOPPED": an unknown status is said to be unknown.
    expect(c.status).toBeNull();
    expect(c.statusError).toContain('Status WhatsApp tidak bisa dibaca');
    expect(c.messages).toEqual([]);
    expect(c.config).toBeNull();
    expect(c.configError).toBe('Pengaturan koneksi tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
    const t = text(fixture);
    expect(t).toContain('Status belum diketahui');
    expect(t).not.toContain('🔴 Terputus');
    expect(t).toContain('Riwayat pesan tidak bisa dimuat.');
    expect(t).not.toContain('Belum ada pesan.');
    expect(t).toContain('Pengaturan koneksi tidak bisa dimuat. Muat ulang halaman untuk mencoba lagi.');
  });

  it('a failed save surfaces the gateway error rather than echoing the form back as saved', () => {
    flushInitial({ configFails: false });
    c.form = { baseUrl: 'http://bad', sessionName: '', apiKey: '', hmacKey: '' };
    c.saveConfig();

    const req = http.expectOne(`${base}/config`);
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ baseUrl: 'http://bad', sessionName: '', apiKey: '', hmacKey: '' });
    req.flush({ error: 'host tidak dapat dihubungi' }, { status: 400, statusText: 'Bad Request' });

    expect(c.configError).toBe('host tidak dapat dihubungi');
    expect(c.configNotice).toBe('');
    expect(c.config?.baseUrl).toBe('http://waha:3000');
  });

  it('a failed probe and a failed reset surface errors too', () => {
    flushInitial({ configFails: false });

    c.testConfig();
    const probe = http.expectOne(`${base}/config/test`);
    expect(probe.request.method).toBe('POST');
    probe.flush({ error: 'timeout' }, { status: 502, statusText: 'Bad Gateway' });
    expect(c.configError).toBe('timeout');

    spyOn(window, 'confirm').and.returnValue(true);
    c.resetConfig();
    const reset = http.expectOne(`${base}/config`);
    expect(reset.request.method).toBe('DELETE');
    reset.flush('down', { status: 500, statusText: 'Server Error' });
    expect(c.configError).toBe('Pengaturan belum dikembalikan ke environment. Coba lagi.');
  });
});
