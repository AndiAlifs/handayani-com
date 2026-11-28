import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { PublicStudentService, StudentLoginResult, isGated } from './public-student.service';
import { environment } from '../../../environments/environment';

describe('PublicStudentService', () => {
  let service: PublicStudentService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [HttpClientTestingModule],
      providers: [PublicStudentService],
    });
    service = TestBed.inject(PublicStudentService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('loads the gated stub', () => {
    let result: any;
    service.load('tok123').subscribe(r => (result = r));
    http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123`)
      .flush({ name_masked: 'Bud* S******', gate: 'whatsapp_last4' });
    expect(result.gate).toBe('whatsapp_last4');
  });

  // The invariant this whole service exists to protect: ApiService falls back
  // to bundled mock data on error, and a student must NEVER see fabricated
  // quota numbers. An error has to propagate.
  it('propagates errors instead of falling back to mock data', () => {
    let errored = false;
    let emitted = false;
    service.load('tok123').subscribe({
      next: () => (emitted = true),
      error: () => (errored = true),
    });
    http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123`)
      .flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
    expect(errored).toBeTrue();
    expect(emitted).toBeFalse();
  });

  it('posts the last-4 gate value', () => {
    service.unlock('tok123', '7890').subscribe();
    const req = http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123/unlock`);
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ last4: '7890' });
    req.flush({
      name: 'Budi', qr_code: 'K7M4RQP2', remaining_quota_hours: 6.5,
      total_quota_hours: 10, is_active: true, instructor_name: 'Pak A',
      next_lesson: null, sessions: [],
    });
  });

  it('builds the QR url from the token', () => {
    expect(service.qrUrl('tok123'))
      .toBe(`${environment.apiBaseUrl}/api/public/students/tok123/qr.png`);
  });

  it('posts the whatsapp number to the student-login endpoint and returns the token', () => {
    let token: string | undefined;
    service.login('0812-3456-7890').subscribe(r => (token = r.token));
    const req = http.expectOne(`${environment.apiBaseUrl}/api/public/student-login`);
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ whatsapp: '0812-3456-7890' });
    // withCredentials so the unlock cookie the server sets comes back on the redirect.
    expect(req.request.withCredentials).toBeTrue();
    req.flush({ token: 'tok123' });
    expect(token).toBe('tok123');
  });

  it('returns the chooser list when a number is shared by several students', () => {
    let result: StudentLoginResult | undefined;
    service.login('081234567890').subscribe(r => (result = r));
    http.expectOne(`${environment.apiBaseUrl}/api/public/student-login`).flush({
      students: [
        { name_masked: 'Aul** R*****', token: 't1' },
        { name_masked: 'Bud** S*****', token: 't2' },
      ],
    });
    expect(result?.students?.length).toBe(2);
    expect(result?.token).toBeUndefined();
  });

  it('loads with credentials so the HttpOnly unlock cookie comes back', () => {
    service.load('tok123').subscribe();
    const req = http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123`);
    expect(req.request.withCredentials).toBeTrue();
    req.flush({ name_masked: 'x', gate: 'whatsapp_last4' });
  });

  it('starts a student-run session with credentials', () => {
    let name = '';
    service.startSession('tok123').subscribe(p => (name = p.name));
    const req = http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123/session/start`);
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({});
    expect(req.request.withCredentials).toBeTrue();
    req.flush({ name: 'Budi' });
    expect(name).toBe('Budi');
  });

  it('propagates a refused session start', () => {
    let status = 0;
    service.startSession('tok123').subscribe({ error: e => (status = e.status) });
    http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123/session/start`)
      .flush({ error: 'busy' }, { status: 409, statusText: 'Conflict' });
    expect(status).toBe(409);
  });

  it('posts session feedback with credentials', () => {
    service.submitFeedback('tok123', 21, 4, 'Sabar').subscribe();
    const req = http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123/sessions/21/feedback`);
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ rating: 4, comment: 'Sabar' });
    expect(req.request.withCredentials).toBeTrue();
    req.flush({});
  });

  it('builds the gated pre-read file url', () => {
    expect(service.materialFileUrl('tok123', 9))
      .toBe(`${environment.apiBaseUrl}/api/public/students/tok123/material-files/9`);
  });

  it('tells a gated stub from a full page', () => {
    expect(isGated({ name_masked: 'B*', gate: 'whatsapp_last4' })).toBeTrue();
    expect(isGated({ name: 'Budi' } as any)).toBeFalse();
  });

  // Same invariant as load(): a login failure must surface, never be masked.
  it('propagates a login failure instead of masking it', () => {
    let errored = false;
    let emitted = false;
    service.login('081234567890').subscribe({
      next: () => (emitted = true),
      error: () => (errored = true),
    });
    http.expectOne(`${environment.apiBaseUrl}/api/public/student-login`)
      .flush({ error: 'nope' }, { status: 401, statusText: 'Unauthorized' });
    expect(errored).toBeTrue();
    expect(emitted).toBeFalse();
  });
});
