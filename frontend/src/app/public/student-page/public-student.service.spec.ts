import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { PublicStudentService } from './public-student.service';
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
});
