import { ComponentFixture, TestBed, fakeAsync, flushMicrotasks, tick } from '@angular/core/testing';
import { Observable, Subject, of, throwError } from 'rxjs';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { SesiMuridComponent } from './sesi-murid.component';
import { AttendanceService } from '../../core/services/attendance.service';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

type Api = jasmine.SpyObj<AttendanceService>;

describe('SesiMuridComponent', () => {
  let fixture: ComponentFixture<SesiMuridComponent>;
  let component: SesiMuridComponent;
  let api: Api;
  let scanner: jasmine.SpyObj<{ start: any; stop: any }>;

  const text = () => (fixture.nativeElement as HTMLElement).textContent ?? '';
  const q = (sel: string) => (fixture.nativeElement as HTMLElement).querySelector(sel) as HTMLElement | null;
  const qa = (sel: string) => Array.from((fixture.nativeElement as HTMLElement).querySelectorAll(sel)) as HTMLElement[];

  const httpError = (status: number, body?: any) => throwError(() => ({ status, error: body }));

  const scanPreview = (over: any = {}) => ({
    student: { id: 7, name: 'Budi', remaining_quota_hours: 6.5, is_active: true },
    assigned_instructor: { id: 3, full_name: 'Pak Andi' },
    is_substitute: false,
    today_plan: null,
    blockers: [],
    active_session: null,
    ...over,
  });

  function setup(opts: { active?: Observable<any>; students?: Observable<any> } = {}) {
    api = jasmine.createSpyObj<AttendanceService>('AttendanceService', [
      'insActiveSession', 'insGetStudents', 'insScan', 'insGetStudentSessions',
      'insStartSession', 'insEndSession',
    ]);
    api.insActiveSession.and.returnValue(opts.active ?? of({ data: null }));
    api.insGetStudents.and.returnValue(opts.students ?? of({ data: [] }));
    api.insGetStudentSessions.and.returnValue(of({ data: [] }));

    TestBed.configureTestingModule({
      imports: [
        SesiMuridComponent,
        TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } }),
      ],
      providers: [{ provide: AttendanceService, useValue: api }],
    });
    fixture = TestBed.createComponent(SesiMuridComponent);
    component = fixture.componentInstance;
    scanner = jasmine.createSpyObj('QrScanner', ['start', 'stop']);
    scanner.start.and.resolveTo();
    (component as any).scanner = scanner;
    fixture.detectChanges();
  }

  afterEach(() => fixture?.destroy());

  describe('on load', () => {
    it('starts idle with the scan button, manual entry and the own-student picker', () => {
      setup({ students: of({ data: [{ id: 1, name: 'Ani' }, { id: 2, name: 'Budi' }] }) });
      expect(api.insActiveSession).toHaveBeenCalled();
      expect(api.insGetStudents).toHaveBeenCalledWith('true');
      expect(component.view()).toBe('idle');
      expect(component.students().map(s => s.name)).toEqual(['Ani', 'Budi']);
      expect(text()).toContain('SESI_MURID.SCAN');
      expect(qa('.picker li button').map(b => b.textContent!.trim())).toEqual(['Ani', 'Budi']);
    });

    it('hides the picker when the list is empty or missing', () => {
      setup({ students: of({}) });
      expect(component.students()).toEqual([]);
      expect(q('.picker')).toBeNull();
    });

    it('keeps working when the picker list fails to load', () => {
      setup({ students: httpError(500) });
      expect(component.students()).toEqual([]);
      expect(component.error()).toBe('');
      expect(component.view()).toBe('idle');
    });

    it('stays idle when there is no open session, or the check fails', () => {
      setup({ active: of(null) });
      expect(component.view()).toBe('idle');
      expect(component.active()).toBeNull();
      fixture.destroy();
      TestBed.resetTestingModule();

      // Idle, but no longer silent: a lesson may still be open.
      setup({ active: httpError(0) });
      expect(component.view()).toBe('idle');
      expect(component.error()).toBe('SESI_MURID.CONNECTION_FAILED');
    });

    // Closing the browser mid-lesson must not orphan the open session.
    it('restores an open session and runs its elapsed timer', fakeAsync(() => {
      const checkIn = new Date(Date.now() - (1 * 3600_000 + 45 * 60_000)).toISOString();
      setup({ active: of({ data: { id: 9, student_id: 7, check_in_time: checkIn, student: { name: 'Budi' } } }) });
      expect(component.view()).toBe('active');
      expect(component.active().id).toBe(9);
      expect(component.elapsed()).toBe('1 jam 45 menit');
      expect(q('.active h2')!.textContent).toContain('Budi');
      expect(q('.active .elapsed')!.textContent).toContain('1 jam 45 menit');

      tick(30 * 60_000);
      expect(component.elapsed()).toBe('2 jam 15 menit');

      fixture.destroy();
      // The interval is cleared on destroy, so nothing is left running.
      expect(scanner.stop).toHaveBeenCalled();
    }));

    it('leaves the elapsed time blank when the session has no check-in time', fakeAsync(() => {
      setup({ active: of({ data: { id: 9, student: { name: 'Budi' } } }) });
      expect(component.view()).toBe('active');
      expect(component.elapsed()).toBe('');
      tick(30_000);
      expect(component.elapsed()).toBe('');
      fixture.destroy();
    }));
  });

  describe('scanning', () => {
    beforeEach(() => setup());

    // The video element is kept in the DOM so the ViewChild always resolves.
    it('resolves the video element', () => {
      expect(component.videoRef?.nativeElement.tagName).toBe('VIDEO');
    });

    it('reports an unknown camera error rather than a dead viewfinder when the video is missing', async () => {
      component.videoRef = undefined;
      await component.startScanning();
      expect(component.cameraError()).toBe('unknown');
      expect(component.view()).toBe('idle');
      expect(scanner.start).not.toHaveBeenCalled();
      fixture.detectChanges();
      expect(text()).toContain('SESI_MURID.CAMERA_UNKNOWN');
    });

    it('opens the viewfinder, and a decoded code stops the camera and resolves it', async () => {
      component.error.set('old');
      component.cameraError.set('denied');
      api.insScan.and.returnValue(of(scanPreview()));
      await component.startScanning();

      expect(component.error()).toBe('');
      expect(component.cameraError()).toBe('');
      expect(component.view()).toBe('scanning');
      const [video, onCode] = scanner.start.calls.mostRecent().args;
      expect(video).toBe(component.videoRef!.nativeElement);
      fixture.detectChanges();
      expect(q('.scan-view')!.hidden).toBeFalse();

      onCode('ABC123');
      expect(scanner.stop).toHaveBeenCalled();
      expect(api.insScan).toHaveBeenCalledWith('ABC123');
      expect(component.view()).toBe('confirm');
    });

    const cameraCases: Array<[string, string, string]> = [
      ['NotAllowedError', 'denied', 'SESI_MURID.CAMERA_DENIED'],
      ['SecurityError', 'denied', 'SESI_MURID.CAMERA_DENIED'],
      ['NotFoundError', 'no_camera', 'SESI_MURID.NO_CAMERA'],
      ['TypeError', 'insecure_context', 'SESI_MURID.INSECURE_CONTEXT'],
      ['AbortError', 'unknown', 'SESI_MURID.CAMERA_UNKNOWN'],
    ];
    cameraCases.forEach(([name, kind, key]) => {
      it(`shows the ${kind} message when the camera fails with ${name}`, async () => {
        scanner.start.and.rejectWith({ name });
        await component.startScanning();
        expect(scanner.stop).toHaveBeenCalled();
        expect(component.cameraError()).toBe(kind as any);
        expect(component.view()).toBe('idle');
        fixture.detectChanges();
        expect(text()).toContain(key);
        // The manual path stays reachable after any camera failure.
        expect(q('#manual-code')).not.toBeNull();
      });
    });

    it('cancel stops the camera and returns to idle', async () => {
      await component.startScanning();
      component.cancelScanning();
      expect(scanner.stop).toHaveBeenCalled();
      expect(component.view()).toBe('idle');
    });
  });

  describe('resolving a code', () => {
    beforeEach(() => setup());

    it('ignores a blank manual code', () => {
      component.manualCode = '   ';
      component.submitManual();
      expect(api.insScan).not.toHaveBeenCalled();
    });

    it('trims a typed code and shows the preview with the completed riwayat', () => {
      api.insScan.and.returnValue(of(scanPreview({
        today_plan: { start_time: '09:00', end_time: '10:30' },
        meeting_number: 3,
        material: { title: 'Parkir', description: 'Parkir mundur', note: 'Bawa SIM' },
        is_substitute: true,
      })));
      api.insGetStudentSessions.and.returnValue(of({ data: [
        { id: 1, check_in_time: '2026-11-20T09:00:00', check_out_time: '2026-11-20T10:00:00', deducted_hours: 1, notes: 'Lancar' },
        { id: 2, check_in_time: '2026-11-21T09:00:00', check_out_time: '2026-11-21T10:30:00', deducted_hours: 1.5 },
        { id: 3, check_in_time: '2026-11-27T09:00:00', check_out_time: null },
      ] }));

      component.manualCode = '  abc123 ';
      component.submitManual();
      expect(api.insScan).toHaveBeenCalledWith('abc123');
      expect(component.view()).toBe('confirm');
      expect(api.insGetStudentSessions).toHaveBeenCalledWith(7);
      // The still-open session is not history yet.
      expect(component.riwayat().map(r => r.id)).toEqual([1, 2]);

      fixture.detectChanges();
      expect(q('.confirm h2')!.textContent).toContain('Budi');
      expect(q('.confirm strong')!.textContent).toContain('6,5');
      expect(text()).toContain('09:00–10:30');
      expect(q('.meeting-no')).not.toBeNull();
      expect(q('.material-title')!.textContent).toContain('Parkir');
      expect(q('.material-desc')!.textContent).toContain('Parkir mundur');
      expect(q('.material-note')!.textContent).toContain('Bawa SIM');
      expect(q('.warn')!.textContent).toContain('Pak Andi');
      expect(qa('.riwayat li').length).toBe(2);
      expect(q('.riwayat .note')!.textContent).toContain('Lancar');
      expect((q('.confirm button.primary') as HTMLButtonElement).disabled).toBeFalse();
    });

    it('does not load riwayat when the preview has no student id', () => {
      api.insScan.and.returnValue(of({ student: {} }));
      component.manualCode = 'X';
      component.submitManual();
      expect(component.view()).toBe('confirm');
      expect(api.insGetStudentSessions).not.toHaveBeenCalled();
    });

    it('tolerates an empty preview body', () => {
      api.insScan.and.returnValue(of(null));
      component.manualCode = 'X';
      component.submitManual();
      expect(component.scan()).toBeNull();
      expect(component.view()).toBe('confirm');
      expect(api.insGetStudentSessions).not.toHaveBeenCalled();
    });

    it('keeps an empty riwayat when the sessions read returns nothing or fails', () => {
      api.insScan.and.returnValue(of(scanPreview()));
      api.insGetStudentSessions.and.returnValue(of({}));
      component.manualCode = 'X';
      component.submitManual();
      expect(component.riwayat()).toEqual([]);

      component.riwayat.set([{ id: 1 }]);
      api.insGetStudentSessions.and.returnValue(httpError(500));
      component.submitManual();
      expect(component.riwayat()).toEqual([]);
    });

    // status 0 = the request never reached the gateway; "code not found" would
    // send the instructor hunting for a bad QR when the server is down.
    it('says the connection failed when the gateway is unreachable', () => {
      api.insScan.and.returnValue(httpError(0));
      component.manualCode = 'X';
      component.submitManual();
      expect(component.error()).toBe('SESI_MURID.CONNECTION_FAILED');
      expect(component.view()).toBe('idle');
    });

    it('treats an error with no status at all as a connection failure', () => {
      api.insScan.and.returnValue(throwError(() => null));
      component.manualCode = 'X';
      component.submitManual();
      expect(component.error()).toBe('SESI_MURID.CONNECTION_FAILED');
    });

    it('shows the server message, or "code not found" when there is none', () => {
      api.insScan.and.returnValue(httpError(404, { error: 'Kode tidak dikenal' }));
      component.manualCode = 'X';
      component.submitManual();
      expect(component.error()).toBe('Kode tidak dikenal');
      fixture.detectChanges();
      expect(q('p.err')!.textContent).toContain('Kode tidak dikenal');

      api.insScan.and.returnValue(httpError(404));
      component.submitManual();
      expect(component.error()).toBe('SESI_MURID.CODE_NOT_FOUND');
    });
  });

  describe('hours()', () => {
    beforeEach(() => setup());

    it('formats with the active language and blanks a missing value', () => {
      const translate = TestBed.inject(TranslateService);
      expect(component.hours(6.5)).toBe('6,5');
      translate.use('en');
      expect(component.hours(6.5)).toBe('6.5');
      expect(component.hours(null)).toBe('');
      expect(component.hours(undefined)).toBe('');
    });
  });

  describe('picking a student by hand', () => {
    beforeEach(() => setup());

    it('builds a non-substitute preview and loads their riwayat', () => {
      component.resolveById({ id: 4, name: 'Citra', remaining_quota_hours: 3, is_active: true, instructor_id: 3 });
      expect(component.view()).toBe('confirm');
      expect(component.scan()).toEqual({
        student: { id: 4, name: 'Citra', remaining_quota_hours: 3, is_active: true },
        assigned_instructor: { id: 3, full_name: '' },
        is_substitute: false,
        today_plan: null,
        blockers: [],
        active_session: null,
      });
      expect(api.insGetStudentSessions).toHaveBeenCalledWith(4);
    });

    it('blocks an inactive student', () => {
      component.resolveById({ id: 4, name: 'Citra', remaining_quota_hours: 3, is_active: false });
      expect(component.scan().blockers).toEqual(['student_inactive']);
      fixture.detectChanges();
      expect(q('.blockers')!.textContent).toContain('SESI_MURID.BLOCKER.STUDENT_INACTIVE');
      expect((q('.confirm button.primary') as HTMLButtonElement).disabled).toBeTrue();
    });

    it('blocks a student with no quota left', () => {
      component.resolveById({ id: 4, name: 'Citra', remaining_quota_hours: 0, is_active: true });
      expect(component.scan().blockers).toEqual(['quota_exhausted']);
    });

    it('picking from the rendered list resolves that student', () => {
      fixture.destroy();
      TestBed.resetTestingModule();
      setup({ students: of({ data: [{ id: 5, name: 'Dewi', remaining_quota_hours: 2, is_active: true }] }) });
      (q('.picker li button') as HTMLButtonElement).click();
      expect(component.scan().student.name).toBe('Dewi');
      expect(component.view()).toBe('confirm');
    });
  });

  describe('starting a session', () => {
    beforeEach(() => setup());

    it('does nothing without a preview', () => {
      component.confirmStart();
      expect(api.insStartSession).not.toHaveBeenCalled();
    });

    it('does nothing while the preview has blockers', () => {
      component.scan.set(scanPreview({ blockers: ['quota_exhausted'] }));
      component.confirmStart();
      expect(api.insStartSession).not.toHaveBeenCalled();
    });

    it('starts with 0/0 when the browser has no geolocation', () => {
      spyOnProperty(navigator, 'geolocation', 'get').and.returnValue(undefined as any);
      api.insStartSession.and.returnValue(of({ data: { id: 11, student: { name: 'Budi' } } }));
      component.scan.set(scanPreview({ blockers: undefined }));
      component.confirmStart();
      expect(api.insStartSession).toHaveBeenCalledWith({
        student_id: 7, latitude: 0, longitude: 0, confirm_substitute: false,
      });
      expect(component.view()).toBe('active');
    });

    it('sends the GPS position and the substitute confirmation, then shows the running session', fakeAsync(() => {
      const geo = spyOn(navigator.geolocation, 'getCurrentPosition').and.callFake((ok: PositionCallback) => {
        ok({ coords: { latitude: -8.65, longitude: 115.21 } } as GeolocationPosition);
      });
      const checkIn = new Date(Date.now() - 5 * 60_000).toISOString();
      api.insStartSession.and.returnValue(of({ data: { id: 11, check_in_time: checkIn, student: { name: 'Budi' } } }));
      component.scan.set(scanPreview({ is_substitute: true }));
      component.confirmStart();

      expect(geo.calls.mostRecent().args[2]).toEqual({ enableHighAccuracy: true, timeout: 8000 });
      expect(api.insStartSession).toHaveBeenCalledWith({
        student_id: 7, latitude: -8.65, longitude: 115.21, confirm_substitute: true,
      });
      expect(component.view()).toBe('active');
      expect(component.active().id).toBe(11);
      expect(component.elapsed()).toBe('5 menit');
      fixture.detectChanges();
      expect(q('.active h2')!.textContent).toContain('Budi');
      fixture.destroy();
    }));

    // The location lookup can take 8 s; a second tap used to send a second
    // start, whose 409 then sat over the lesson the first one opened.
    it('ignores a second tap while the first start is in flight, and clears old errors on success', () => {
      let answer!: PositionCallback;
      const geo = spyOn(navigator.geolocation, 'getCurrentPosition').and.callFake((ok: PositionCallback) => { answer = ok; });
      const start = new Subject<any>();
      api.insStartSession.and.returnValue(start);
      component.scan.set(scanPreview());
      component.scan.set(scanPreview());
      component.view.set('confirm');
      component.error.set('stale error');

      component.confirmStart();
      expect(component.starting()).toBeTrue();
      expect(component.error()).toBe('');
      fixture.detectChanges();
      expect((q('.primary') as HTMLButtonElement).disabled).toBeTrue();
      component.confirmStart();
      expect(geo).toHaveBeenCalledTimes(1);

      answer({ coords: { latitude: 1, longitude: 2 } } as GeolocationPosition);
      component.confirmStart();
      expect(api.insStartSession).toHaveBeenCalledTimes(1);

      start.next({ data: { id: 11 } });
      expect(component.starting()).toBeFalse();
      expect(component.view()).toBe('active');
      fixture.destroy();
    });

    it('re-enables Mulai after a failed start', () => {
      spyOnProperty(navigator, 'geolocation', 'get').and.returnValue(undefined as any);
      api.insStartSession.and.returnValue(throwError(() => ({ status: 409, error: { error: 'Masih ada sesi aktif' } })));
      component.scan.set(scanPreview());
      component.confirmStart();
      expect(component.starting()).toBeFalse();
      expect(component.error()).toBe('Masih ada sesi aktif');
    });

    // A denied location prompt must not block the lesson.
    it('falls back to 0/0 when location is denied', () => {
      spyOn(navigator.geolocation, 'getCurrentPosition').and.callFake((_ok: PositionCallback, fail?: PositionErrorCallback | null) => {
        fail!({ code: 1 } as GeolocationPositionError);
      });
      api.insStartSession.and.returnValue(of({ data: { id: 11 } }));
      component.scan.set(scanPreview());
      component.confirmStart();
      expect(api.insStartSession).toHaveBeenCalledWith({
        student_id: 7, latitude: 0, longitude: 0, confirm_substitute: false,
      });
    });

    it('restarts the timer when a session was already being timed', fakeAsync(() => {
      const clear = spyOn(window, 'clearInterval').and.callThrough();
      fixture.destroy();
      TestBed.resetTestingModule();
      setup({ active: of({ data: { id: 1, check_in_time: new Date().toISOString() } }) });
      spyOnProperty(navigator, 'geolocation', 'get').and.returnValue(undefined as any);
      api.insStartSession.and.returnValue(of({ data: { id: 2, check_in_time: new Date().toISOString() } }));
      component.scan.set(scanPreview());
      clear.calls.reset();
      component.confirmStart();
      expect(clear).toHaveBeenCalled();
      fixture.destroy();
    }));

    it('shows the start error, falling back to the generic message', () => {
      spyOnProperty(navigator, 'geolocation', 'get').and.returnValue(undefined as any);
      component.scan.set(scanPreview());
      component.view.set('confirm');

      api.insStartSession.and.returnValue(httpError(409, { error: 'Kuota habis' }));
      component.confirmStart();
      expect(component.error()).toBe('Kuota habis');

      api.insStartSession.and.returnValue(httpError(500));
      component.confirmStart();
      expect(component.error()).toBe('SESI_MURID.START_FAILED');

      api.insStartSession.and.returnValue(httpError(0));
      component.confirmStart();
      expect(component.error()).toBe('SESI_MURID.CONNECTION_FAILED');
      expect(component.view()).toBe('confirm');
    });
  });

  describe('ending a session', () => {
    it('records the session, shows it in riwayat and refreshes the picker', fakeAsync(() => {
      setup({ active: of({ data: { id: 9, student_id: 7, check_in_time: new Date().toISOString(), student: { name: 'Budi' } } }) });
      api.insEndSession.and.returnValue(of({}));
      api.insGetStudentSessions.and.returnValue(of({ data: [
        { id: 1, check_in_time: '2026-11-27T09:00:00', check_out_time: '2026-11-27T10:00:00', deducted_hours: 1 },
      ] }));
      api.insGetStudents.calls.reset();
      const clear = spyOn(window, 'clearInterval').and.callThrough();

      component.notes = 'Lancar parkir';
      component.endSession();

      expect(api.insEndSession).toHaveBeenCalledWith({ notes: 'Lancar parkir', session_id: 9 });
      expect(component.notes).toBe('');
      expect(component.ending()).toBeFalse();
      expect(component.active()).toBeNull();
      expect(clear).toHaveBeenCalled();
      expect(component.doneStudent()).toEqual({ id: 7, name: 'Budi' });
      expect(api.insGetStudentSessions).toHaveBeenCalledWith(7);
      expect(api.insGetStudents).toHaveBeenCalledWith('true');
      expect(component.view()).toBe('done');

      fixture.detectChanges();
      expect(q('.done .saved')!.textContent).toContain('Budi');
      expect(qa('.done .riwayat li').length).toBe(1);
      (q('.done button.primary') as HTMLButtonElement).click();
      expect(component.view()).toBe('idle');
      fixture.destroy();
    }));

    it('takes the student id from the nested student when student_id is absent', () => {
      setup();
      component.active.set({ student: { id: 8, name: 'Eka' } });
      api.insEndSession.and.returnValue(of({}));
      component.endSession();
      expect(component.doneStudent()).toEqual({ id: 8, name: 'Eka' });
      expect(api.insGetStudentSessions).toHaveBeenCalledWith(8);
    });

    it('still finishes when the session carries no student', () => {
      setup();
      api.insEndSession.and.returnValue(of({}));
      component.endSession();
      expect(component.doneStudent()).toBeNull();
      expect(api.insGetStudentSessions).not.toHaveBeenCalled();
      expect(component.view()).toBe('done');
    });

    // Without the id the gateway closed whatever was open now, which on a
    // stale screen was another student's lesson.
    it('when the session on screen is gone, says so and shows the one really open', () => {
      setup({ active: of({ data: { id: 9, student_id: 7, check_in_time: new Date().toISOString(), student: { name: 'Budi' } } }) });
      api.insEndSession.and.returnValue(httpError(404, { error: 'Sesi aktif tidak ditemukan' }));
      const other = { id: 12, student_id: 8, check_in_time: new Date().toISOString(), student: { name: 'Eka' } };
      api.insActiveSession.and.returnValue(of({ data: other }));

      component.endSession();

      expect(api.insEndSession).toHaveBeenCalledWith({ notes: '', session_id: 9 });
      expect(component.error()).toBe('Sesi aktif tidak ditemukan');
      expect(component.active()).toEqual(other);
      expect(component.view()).toBe('active');

      api.insEndSession.and.returnValue(httpError(404, { error: 'Sesi aktif tidak ditemukan' }));
      api.insActiveSession.and.returnValue(of({ data: null }));
      component.endSession();
      expect(component.active()).toBeNull();
      expect(component.view()).toBe('idle');
    });

    it('says when the open session could not be checked on load', () => {
      setup({ active: httpError(500) });
      expect(component.error()).toBe('SESI_MURID.ACTIVE_LOAD_FAILED');
      expect(component.view()).toBe('idle');
    });

    // Two in-flight /session/end requests would each deduct quota.
    it('ignores a second tap while the first end request is in flight', () => {
      setup();
      const pending = new Subject<any>();
      api.insEndSession.and.returnValue(pending.asObservable());
      component.active.set({ student_id: 7, student: { name: 'Budi' } });

      component.endSession();
      component.endSession();
      expect(api.insEndSession).toHaveBeenCalledTimes(1);
      expect(component.ending()).toBeTrue();

      pending.next({});
      pending.complete();
      expect(component.ending()).toBeFalse();
    });

    it('shows the end error and allows a retry', () => {
      setup();
      component.active.set({ student_id: 7 });
      component.view.set('active');

      api.insEndSession.and.returnValue(httpError(409, { error: 'Sesi sudah ditutup' }));
      component.endSession();
      expect(component.error()).toBe('Sesi sudah ditutup');
      expect(component.ending()).toBeFalse();
      expect(component.view()).toBe('active');

      api.insEndSession.and.returnValue(httpError(500));
      component.endSession();
      expect(component.error()).toBe('SESI_MURID.END_FAILED');
      expect(api.insEndSession).toHaveBeenCalledTimes(2);
    });
  });

  describe('destroy', () => {
    it('stops the camera even when no timer ever ran', () => {
      setup();
      const clear = spyOn(window, 'clearInterval');
      fixture.destroy();
      expect(scanner.stop).toHaveBeenCalled();
      expect(clear).not.toHaveBeenCalled();
    });
  });

  describe('template', () => {
    beforeEach(() => setup());

    it('the cancel button on the preview returns to idle', () => {
      component.resolveById({ id: 4, name: 'Citra', remaining_quota_hours: 3, is_active: true });
      fixture.detectChanges();
      const buttons = qa('.confirm button');
      buttons[buttons.length - 1].click();
      expect(component.view()).toBe('idle');
    });

    it('the start button runs confirmStart', () => {
      spyOnProperty(navigator, 'geolocation', 'get').and.returnValue(undefined as any);
      api.insStartSession.and.returnValue(of({ data: { id: 3 } }));
      component.resolveById({ id: 4, name: 'Citra', remaining_quota_hours: 3, is_active: true });
      fixture.detectChanges();
      (q('.confirm button.primary') as HTMLButtonElement).click();
      expect(api.insStartSession).toHaveBeenCalled();
    });

    it('the scan button starts scanning', fakeAsync(() => {
      (q('button.primary') as HTMLButtonElement).click();
      flushMicrotasks();
      expect(scanner.start).toHaveBeenCalled();
      expect(component.view()).toBe('scanning');
    }));
  });
});
