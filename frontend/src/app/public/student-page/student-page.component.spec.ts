import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ActivatedRoute, convertToParamMap } from '@angular/router';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { StudentPageComponent } from './student-page.component';
import { PublicStudentService, StudentPage } from './public-student.service';
import { environment } from '../../../environments/environment';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

const BASE = `${environment.apiBaseUrl}/api/public/students`;
const CACHE_KEY = 'hdy_student_page_tok123';

function page(over: Partial<StudentPage> = {}): StudentPage {
  return {
    name: 'Budi Santoso',
    qr_code: 'K7M4RQP2',
    instructor_name: 'Pak Andi',
    remaining_quota_hours: 6.5,
    total_quota_hours: 10,
    quota_unit: 'jam',
    is_active: true,
    meeting_number: 3,
    can_start_session: true,
    active_session: null,
    next_lesson: {
      scheduled_date: '2026-12-01', start_time: '08:00', end_time: '09:00', material_note: '',
      material: {
        id: 4, sort_order: 3, title: 'Parkir Paralel', description: 'Baca dulu',
        files: [{ id: 9, original_name: 'parkir.pdf', mime_type: 'application/pdf', size_bytes: 100 }],
      },
    },
    upcoming_materials: [
      { id: 5, sort_order: 4, title: 'Tanjakan', description: 'Rem tangan', files: [{ id: 10, original_name: 'tanjakan.pdf', mime_type: 'application/pdf', size_bytes: 1 }] },
      { id: 6, sort_order: 5, title: 'Jalan Raya', description: '', files: [] },
    ],
    sessions: [
      {
        id: 21, meeting_number: 1, check_in_time: '2026-11-20T08:00:00', check_out_time: '2026-11-20T09:00:00',
        deducted_hours: 1, notes: 'Bagus', material: null, material_note: 'Pengenalan', feedback: null,
      },
      {
        id: 22, meeting_number: 2, check_in_time: '2026-11-22T08:00:00', check_out_time: '2026-11-22T09:30:00',
        deducted_hours: 1.5, material: { id: 3, sort_order: 2, title: 'Kopling', description: '', files: [] },
        material_note: '', feedback: { rating: 5, comment: 'Mantap' },
      },
      {
        id: 23, meeting_number: 0, check_in_time: '2026-11-25T08:00:00', check_out_time: '',
        deducted_hours: 0, material: null, material_note: '', feedback: null,
      },
    ],
    ...over,
  };
}

describe('StudentPageComponent', () => {
  let fixture: ComponentFixture<StudentPageComponent>;
  let cmp: StudentPageComponent;
  let http: HttpTestingController;
  let svc: PublicStudentService;

  beforeEach(() => {
    localStorage.removeItem(CACHE_KEY);
    TestBed.configureTestingModule({
      imports: [StudentPageComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ActivatedRoute, useValue: { snapshot: { paramMap: convertToParamMap({ token: 'tok123' }) } } },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    svc = TestBed.inject(PublicStudentService);
    // Keep the QR <img> from requesting the gateway.
    spyOn(svc, 'qrUrl').and.returnValue('data:image/gif;base64,R0lGODlhAQABAAAAACw=');
    TestBed.inject(TranslateService).use('id');
    fixture = TestBed.createComponent(StudentPageComponent);
    cmp = fixture.componentInstance;
  });

  afterEach(() => {
    http.verify();
    localStorage.removeItem(CACHE_KEY);
  });

  const el = (): HTMLElement => fixture.nativeElement;
  const text = (): string => el().textContent ?? '';

  /** Initial render: ngOnInit fires the load request. */
  function start() {
    fixture.detectChanges();
    const req = http.expectOne(`${BASE}/tok123`);
    expect(req.request.method).toBe('GET');
    expect(req.request.withCredentials).toBeTrue();
    return req;
  }

  function loaded(p: StudentPage = page()) {
    start().flush(p);
    fixture.detectChanges();
  }

  it('shows a loading state until the gateway answers', () => {
    const req = start();
    expect(cmp.token).toBe('tok123');
    expect(cmp.loading()).toBeTrue();
    expect(el().querySelector('.state')).not.toBeNull();
    req.flush(page());
  });

  it('reads an empty token when the route has none', () => {
    (TestBed.inject(ActivatedRoute).snapshot as { paramMap: unknown }).paramMap = convertToParamMap({});
    fixture.detectChanges();
    expect(cmp.token).toBe('');
    http.expectOne(`${BASE}/`).flush(page());
  });

  describe('the WhatsApp gate', () => {
    beforeEach(() => {
      start().flush({ name_masked: 'Bud* S******', gate: 'whatsapp_last4' });
      fixture.detectChanges();
    });

    it('asks for the last four digits', () => {
      expect(cmp.gated()?.name_masked).toBe('Bud* S******');
      expect(cmp.page()).toBeNull();
      expect(el().querySelector('.gate h1')?.textContent).toContain('Bud* S******');
    });

    it('unlocks with the trimmed digits and caches the page', () => {
      cmp.last4 = ' 7890 ';
      cmp.unlock();
      expect(cmp.unlocking()).toBeTrue();
      const req = http.expectOne(`${BASE}/tok123/unlock`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ last4: '7890' });
      expect(req.request.withCredentials).toBeTrue();
      req.flush(page());
      fixture.detectChanges();
      expect(cmp.unlocking()).toBeFalse();
      expect(cmp.gated()).toBeNull();
      expect(text()).toContain('Budi Santoso');
      expect(JSON.parse(localStorage.getItem(CACHE_KEY)!).name).toBe('Budi Santoso');
    });

    it('says the number was wrong', () => {
      cmp.last4 = '0000';
      cmp.unlock();
      http.expectOne(`${BASE}/tok123/unlock`).flush({ error: 'no' }, { status: 401, statusText: 'Unauthorized' });
      fixture.detectChanges();
      expect(cmp.error()).toBe('wrong_number');
      expect(cmp.unlocking()).toBeFalse();
      expect(el().querySelector('.gate .err')?.textContent).toContain('STUDENT_PAGE.WRONG_NUMBER');
    });

    it('says there were too many attempts', () => {
      cmp.last4 = '0000';
      cmp.unlock();
      http.expectOne(`${BASE}/tok123/unlock`).flush({}, { status: 429, statusText: 'Too Many' });
      expect(cmp.error()).toBe('too_many_attempts');
    });

    // Pass 31: only a refused number is a wrong number. An outage used to
    // tell a student with the right digits that they were wrong.
    it('does not blame the number for an outage', () => {
      for (const status of [0, 500, 502]) {
        cmp.last4 = '7890';
        cmp.unlock();
        http.expectOne(`${BASE}/tok123/unlock`).flush(null, { status, statusText: 'Error' });
        fixture.detectChanges();
        expect(cmp.error()).withContext(`status ${status}`).toBe('unlock_failed');
        expect(el().querySelector('.gate .err')?.textContent).toContain('STUDENT_PAGE.UNLOCK_FAILED');
        expect(text()).not.toContain('STUDENT_PAGE.WRONG_NUMBER');
      }
    });

    it('says a retired link is no longer valid instead of asking for the number again', () => {
      localStorage.setItem(CACHE_KEY, JSON.stringify(page()));
      cmp.last4 = '7890';
      cmp.unlock();
      http.expectOne(`${BASE}/tok123/unlock`).flush({ error: 'gone' }, { status: 404, statusText: 'Not Found' });
      fixture.detectChanges();
      expect(cmp.error()).toBe('not_found');
      expect(cmp.gated()).toBeNull();
      expect(el().querySelector('.gate')).toBeNull();
      expect(text()).toContain('STUDENT_PAGE.NOT_FOUND');
      expect(localStorage.getItem(CACHE_KEY)).toBeNull();
    });
  });

  describe('the unlocked page', () => {
    it('renders QR, quota in the student language, next lesson, read-ahead and history', () => {
      loaded();
      expect(cmp.stale()).toBeFalse();
      expect(el().querySelector('.code')?.textContent).toContain('K7M4RQP2');
      expect(el().querySelector('.quota')?.textContent).toContain('6,5');
      expect(el().querySelector('.quota')?.textContent).toContain('STUDENT_PAGE.HOURS');
      expect(text()).toContain('Parkir Paralel');
      expect(text()).toContain('Tanjakan');
      expect(text()).toContain('Mantap');
      const links = Array.from(el().querySelectorAll<HTMLAnchorElement>('.files a')).map(a => a.getAttribute('href'));
      expect(links).toContain(`${BASE}/tok123/material-files/9`);
      // One unrated finished session can be rated; the rated and the open one cannot.
      expect(el().querySelectorAll('.rate-btn').length).toBe(1);
    });

    it('labels a meetings-based quota in meetings', () => {
      loaded(page({ quota_unit: 'pertemuan' }));
      expect(cmp.quotaUnitLabel()).toBe('STUDENT_PAGE.MEETINGS_UNIT');
    });

    it('reads a page cached before the unit existed as hours', () => {
      loaded(page({ quota_unit: undefined }));
      expect(cmp.quotaUnitLabel()).toBe('STUDENT_PAGE.HOURS');
    });

    it('labels hours when there is no page at all', () => {
      expect(cmp.quotaUnitLabel()).toBe('STUDENT_PAGE.HOURS');
    });

    it('formats hours with a point in English', () => {
      TestBed.inject(TranslateService).use('en');
      expect(cmp.hours(6.5)).toBe('6.5');
      expect(cmp.hours(null)).toBe('');
    });

    it('shows a free-text plan when the next lesson has no curriculum item', () => {
      const p = page();
      p.next_lesson = { ...p.next_lesson!, material: null, material_note: 'Latihan bebas' };
      p.upcoming_materials = [];
      p.sessions = [];
      loaded(p);
      expect(el().querySelector('.material-note')?.textContent).toContain('Latihan bebas');
      expect(el().querySelector('.preread')).toBeNull();
      expect(el().querySelector('.history')).toBeNull();
    });

    it('shows a running session instead of the start button', () => {
      loaded(page({ active_session: { id: 30, meeting_number: 3, check_in_time: '2026-11-28T08:00:00', source: 'student' } }));
      expect(el().querySelector('.session-live')).not.toBeNull();
      expect(el().querySelector('.start-session')).toBeNull();
    });
  });

  describe('loading failures', () => {
    // A dead link is not a connectivity problem: never fall back to the cache.
    it('says not found for a 404 even with a cached page', () => {
      localStorage.setItem(CACHE_KEY, JSON.stringify(page()));
      start().flush({ error: 'gone' }, { status: 404, statusText: 'Not Found' });
      fixture.detectChanges();
      expect(cmp.error()).toBe('not_found');
      expect(cmp.page()).toBeNull();
      expect(cmp.stale()).toBeFalse();
      expect(text()).toContain('STUDENT_PAGE.NOT_FOUND');
      // Pass 31: a retired link's page (name, QR, quota) is not kept.
      expect(localStorage.getItem(CACHE_KEY)).toBeNull();
    });

    it('keeps the cached page when the unlock has merely expired (the gate is back)', () => {
      localStorage.setItem(CACHE_KEY, JSON.stringify(page()));
      start().flush({ name_masked: 'Bud* S******', gate: 'whatsapp_last4' });
      expect(cmp.gated()).not.toBeNull();
      expect(localStorage.getItem(CACHE_KEY)).not.toBeNull();
    });

    it('shows this student\'s own cached page, labelled stale, when the gateway is unreachable', () => {
      localStorage.setItem(CACHE_KEY, JSON.stringify(page({ name: 'Budi (cached)' })));
      start().flush(null, { status: 0, statusText: 'Unknown Error' });
      fixture.detectChanges();
      expect(cmp.page()?.name).toBe('Budi (cached)');
      expect(cmp.stale()).toBeTrue();
      expect(cmp.error()).toBe('');
      expect(el().querySelector('.stale')).not.toBeNull();
    });

    // PublicStudentService never substitutes mock data: with no cache the
    // student sees an error, not invented quota numbers.
    it('shows an error with a retry, never sample data, when there is no cache', () => {
      start().flush(null, { status: 500, statusText: 'Server Error' });
      fixture.detectChanges();
      expect(cmp.page()).toBeNull();
      expect(cmp.error()).toBe('load_failed');
      el().querySelector<HTMLButtonElement>('.state.err button')!.click();
      const retry = http.expectOne(`${BASE}/tok123`);
      expect(cmp.loading()).toBeTrue();
      retry.flush(page());
      expect(cmp.error()).toBe('');
      expect(cmp.page()?.name).toBe('Budi Santoso');
    });

    it('treats an unreadable cache as no cache', () => {
      localStorage.setItem(CACHE_KEY, '{broken');
      start().flush(null, { status: 503, statusText: 'Unavailable' });
      expect(cmp.error()).toBe('load_failed');
      expect(cmp.page()).toBeNull();
    });

    it('still shows the page when storage refuses the cache write', () => {
      spyOn(Storage.prototype, 'setItem').and.throwError('QuotaExceededError');
      loaded();
      expect(cmp.page()?.name).toBe('Budi Santoso');
    });
  });

  describe('starting a session', () => {
    beforeEach(() => loaded());

    it('posts the start and applies the refreshed page', () => {
      el().querySelector<HTMLButtonElement>('.start-session button')!.click();
      expect(cmp.starting()).toBeTrue();
      cmp.startSession(); // a double tap must not open two sessions
      const req = http.expectOne(`${BASE}/tok123/session/start`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      expect(req.request.withCredentials).toBeTrue();
      req.flush(page({ active_session: { id: 31, meeting_number: 3, check_in_time: '2026-11-28T08:00:00', source: 'student' } }));
      expect(cmp.starting()).toBeFalse();
      expect(cmp.page()?.active_session?.id).toBe(31);
    });

    it('shows the gateway reason when it refuses', () => {
      cmp.startSession();
      http.expectOne(`${BASE}/tok123/session/start`)
        .flush({ error: 'Instruktur sedang mengajar murid lain.' }, { status: 409, statusText: 'Conflict' });
      fixture.detectChanges();
      expect(cmp.starting()).toBeFalse();
      expect(cmp.error()).toBe('Instruktur sedang mengajar murid lain.');
      expect(el().querySelector('.start-session .err')?.textContent).toContain('Instruktur sedang mengajar');
    });

    it('reloads into the gate when the unlock has expired', () => {
      cmp.startSession();
      http.expectOne(`${BASE}/tok123/session/start`)
        .flush({ error: 'Sesi Anda berakhir, buka ulang halaman' }, { status: 401, statusText: 'Unauthorized' });
      http.expectOne(`${BASE}/tok123`).flush({ name_masked: 'Bud* S******', gate: 'whatsapp_last4' });
      fixture.detectChanges();
      expect(cmp.gated()).not.toBeNull();
      expect(cmp.page()).toBeNull();
      expect(el().querySelector('.gate')).not.toBeNull();
    });

    it('falls back to a generic message without a reason', () => {
      cmp.startSession();
      http.expectOne(`${BASE}/tok123/session/start`).flush(null, { status: 500, statusText: 'Server Error' });
      fixture.detectChanges();
      expect(cmp.error()).toBe('start_failed');
      expect(el().querySelector('.start-session .err')?.textContent).toContain('STUDENT_PAGE.START_FAILED');
    });
  });

  describe('rating a session', () => {
    beforeEach(() => loaded());

    it('only offers finished, unrated sessions', () => {
      const [unrated, rated, open] = cmp.page()!.sessions;
      expect(cmp.canRate(unrated)).toBeTrue();
      expect(cmp.canRate(rated)).toBeFalse();
      expect(cmp.canRate(open)).toBeFalse();
    });

    it('opens a clean form and closes it again', () => {
      cmp.rating = 3;
      cmp.ratingComment = 'old';
      cmp.ratingError.set('rating_failed');
      el().querySelector<HTMLButtonElement>('.rate-btn')!.click();
      fixture.detectChanges();
      expect(cmp.ratingFor()).toBe(21);
      expect(cmp.rating).toBe(0);
      expect(cmp.ratingComment).toBe('');
      expect(cmp.ratingError()).toBe('');
      expect(el().querySelectorAll('.star').length).toBe(5);
      el().querySelectorAll<HTMLButtonElement>('.rating-actions button')[1].click();
      expect(cmp.ratingFor()).toBeNull();
    });

    it('needs at least one star', () => {
      cmp.openRating(21);
      cmp.submitRating(21);
      expect(cmp.submittingRating()).toBeFalse();
    });

    it('submits the stars and trimmed comment once, then applies the page', () => {
      cmp.openRating(21);
      fixture.detectChanges();
      el().querySelectorAll<HTMLButtonElement>('.star')[3].click(); // 4 stars
      cmp.ratingComment = '  Sabar sekali  ';
      cmp.submitRating(21);
      cmp.submitRating(21); // in flight: ignored
      const req = http.expectOne(`${BASE}/tok123/sessions/21/feedback`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ rating: 4, comment: 'Sabar sekali' });
      expect(req.request.withCredentials).toBeTrue();
      const after = page();
      after.sessions[0].feedback = { rating: 4, comment: 'Sabar sekali' };
      req.flush(after);
      expect(cmp.submittingRating()).toBeFalse();
      expect(cmp.ratingFor()).toBeNull();
      expect(cmp.page()?.sessions[0].feedback?.rating).toBe(4);
    });

    it('says when the session was already rated, and reloads to show that rating', () => {
      cmp.openRating(21);
      cmp.rating = 5;
      cmp.submitRating(21);
      http.expectOne(`${BASE}/tok123/sessions/21/feedback`).flush({}, { status: 409, statusText: 'Conflict' });
      // Pass 31: the old code promised a reload here and never made one.
      const rated = page();
      rated.sessions[0].feedback = { rating: 3, comment: 'dari tab lain' };
      http.expectOne(`${BASE}/tok123`).flush(rated);
      fixture.detectChanges();
      expect(cmp.ratingError()).toBe('already_rated');
      expect(cmp.submittingRating()).toBeFalse();
      expect(text()).toContain('STUDENT_PAGE.ALREADY_RATED');
      expect(cmp.page()?.sessions[0].feedback?.rating).toBe(3);
      // No send is offered for a session that cannot be rated again.
      expect(el().querySelector('.rating-form .star')).toBeNull();
      expect(el().querySelector('.rating-actions .primary')).toBeNull();
    });

    it('reloads into the gate when the unlock expired before the rating was sent', () => {
      cmp.openRating(21);
      cmp.rating = 4;
      cmp.submitRating(21);
      http.expectOne(`${BASE}/tok123/sessions/21/feedback`)
        .flush({ error: 'Sesi Anda berakhir' }, { status: 401, statusText: 'Unauthorized' });
      http.expectOne(`${BASE}/tok123`).flush({ name_masked: 'Bud* S******', gate: 'whatsapp_last4' });
      fixture.detectChanges();
      expect(cmp.ratingFor()).toBeNull();
      expect(cmp.gated()).not.toBeNull();
      expect(el().querySelector('.gate')).not.toBeNull();
    });

    it('says when sending the rating failed', () => {
      cmp.openRating(21);
      cmp.rating = 2;
      cmp.submitRating(21);
      http.expectOne(`${BASE}/tok123/sessions/21/feedback`).flush(null, { status: 500, statusText: 'Server Error' });
      expect(cmp.ratingError()).toBe('rating_failed');
    });
  });
});
