import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Observable } from 'rxjs';
import { ApiService } from './api.service';
import {
  MOCK_COURSES,
  MOCK_COURSE_CATEGORIES,
  MOCK_INSTRUCTORS,
  MOCK_MECHANISMS,
  MOCK_SESSIONS,
  MOCK_STUDENTS_CRM,
  MOCK_WHATSAPP_STATUS,
} from './mock-data';
import { Course } from '../models/course.model';
import { Instructor } from '../models/instructor.model';
import { Session } from '../models/session.model';
import { environment } from '../../../environments/environment';

const BASE = environment.apiBaseUrl;

/** Subscribes and records what the observable did, so a test can assert that
 *  an error surfaced rather than being swapped for a value. */
function record<T>(obs: Observable<T>) {
  const out: { values: T[]; error: any; completed: boolean } = { values: [], error: undefined, completed: false };
  obs.subscribe({
    next: v => out.values.push(v),
    error: e => (out.error = e),
    complete: () => (out.completed = true),
  });
  return out;
}

const SERVER_ERROR = { status: 500, statusText: 'Server Error' };

const course: Course = {
  id: 7, category: 'Mengemudi', programType: 'Reguler', specifics: 'Manual 10x',
  duration: '10 Pertemuan', durationValue: 10, price: 1500000, registrationFee: 0,
  remarks: '', imageName: 'abc123.jpg',
};

const session: Session = {
  id: 5, studentId: 1, studentName: 'Budi', instructorId: 2, instructorName: 'Pak A',
  courseId: 7, courseName: 'Manual', startTime: new Date(0), endTime: new Date(0),
  status: 'scheduled', sessionNumber: 3, totalSessions: 10,
};

describe('ApiService', () => {
  let api: ApiService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    api = TestBed.inject(ApiService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  // ── Content reads: fall back to bundled mock data ───────────────────────
  describe('content reads fall back to mock data', () => {
    const cases: Array<[string, () => Observable<unknown>, string, unknown]> = [
      ['getCourseCategories', () => api.getCourseCategories(), '/api/course-categories', MOCK_COURSE_CATEGORIES],
      ['getMechanisms', () => api.getMechanisms(), '/api/mechanisms', MOCK_MECHANISMS],
      ['getStudentsCrm', () => api.getStudentsCrm(), '/api/crm/students', MOCK_STUDENTS_CRM],
      ['getSessions', () => api.getSessions(), '/api/sessions', MOCK_SESSIONS],
    ];

    for (const [name, call, path, mock] of cases) {
      it(`${name} returns the live body when the gateway answers`, () => {
        const r = record(call());
        const req = http.expectOne(`${BASE}${path}`);
        expect(req.request.method).toBe('GET');
        req.flush([{ id: 99 }]);
        expect(r.values).toEqual([[{ id: 99 }]]);
        expect(r.error).toBeUndefined();
      });

      it(`${name} falls back to the bundled sample when the gateway fails`, () => {
        const r = record(call());
        http.expectOne(`${BASE}${path}`).flush(null, SERVER_ERROR);
        expect(r.values).toEqual([mock]);
        expect(r.error).toBeUndefined();
      });
    }
  });

  // ── Admin edit-target reads: no fallback ────────────────────────────────
  describe('admin edit-target reads have no fallback', () => {
    const cases: Array<[string, () => Observable<unknown>, string]> = [
      ['getCoursesForAdmin', () => api.getCoursesForAdmin(), '/api/courses'],
      ['getCourseCategoriesForAdmin', () => api.getCourseCategoriesForAdmin(), '/api/course-categories'],
      ['getInstructorSchedules', () => api.getInstructorSchedules(), '/api/instructors/schedule'],
      ['getMechanismsForAdmin', () => api.getMechanismsForAdmin(), '/api/mechanisms'],
      ['getStudentsCrmForAdmin', () => api.getStudentsCrmForAdmin(), '/api/crm/students'],
      ['getSessionsForAdmin', () => api.getSessionsForAdmin(), '/api/sessions'],
    ];

    for (const [name, call, path] of cases) {
      it(`${name} passes the live body through`, () => {
        const r = record(call());
        const req = http.expectOne(`${BASE}${path}`);
        expect(req.request.method).toBe('GET');
        req.flush([{ id: 1 }]);
        expect(r.values).toEqual([[{ id: 1 }]]);
      });

      it(`${name} propagates an error instead of returning mock rows`, () => {
        const r = record(call());
        http.expectOne(`${BASE}${path}`).flush({ error: 'down' }, SERVER_ERROR);
        expect(r.values).toEqual([]);
        expect(r.error?.status).toBe(500);
      });
    }
  });

  // ── Dashboard writes: errors surface, nothing is echoed ─────────────────
  describe('dashboard writes do not echo', () => {
    const instructorInput = { name: 'Pak B', gender: 'L', age: 40, vehicle: 'Avanza', transmission: 'Manual' };
    const cases: Array<[string, () => Observable<unknown>, string, string, unknown]> = [
      ['createCourse', () => api.createCourse(course), 'POST', '/api/courses', course],
      ['updateCourse', () => api.updateCourse(course), 'PUT', '/api/courses/7', course],
      ['deleteCourse', () => api.deleteCourse(7), 'DELETE', '/api/courses/7', null],
      ['createCourseCategory', () => api.createCourseCategory({ name: 'Jahit' }), 'POST', '/api/course-categories', { name: 'Jahit' }],
      ['updateCourseCategory', () => api.updateCourseCategory({ ...MOCK_COURSE_CATEGORIES[0], id: 3 }), 'PUT', '/api/course-categories/3', { ...MOCK_COURSE_CATEGORIES[0], id: 3 }],
      ['deleteCourseCategory', () => api.deleteCourseCategory(3), 'DELETE', '/api/course-categories/3', null],
      ['createInstructor', () => api.createInstructor(instructorInput), 'POST', '/api/instructors', instructorInput],
      ['updateInstructor', () => api.updateInstructor(4, instructorInput), 'PUT', '/api/instructors/4', instructorInput],
      ['deleteInstructor', () => api.deleteInstructor(4), 'DELETE', '/api/instructors/4', null],
      ['updateInstructorSchedule', () => api.updateInstructorSchedule(4, [{ day: 'Senin', timeSlot: '08:00', status: 'Tersedia' }]), 'PUT', '/api/instructors/4/schedule', [{ day: 'Senin', timeSlot: '08:00', status: 'Tersedia' }]],
      ['createMechanism', () => api.createMechanism({ ...MOCK_MECHANISMS[0] }), 'POST', '/api/mechanisms', { ...MOCK_MECHANISMS[0] }],
      ['updateMechanism', () => api.updateMechanism({ ...MOCK_MECHANISMS[0], id: 8 }), 'PUT', '/api/mechanisms/8', { ...MOCK_MECHANISMS[0], id: 8 }],
      ['deleteMechanism', () => api.deleteMechanism(8), 'DELETE', '/api/mechanisms/8', null],
      ['createStudentCrm', () => api.createStudentCrm({ name: 'Ani' }), 'POST', '/api/crm/students', { name: 'Ani' }],
      ['updateStudentCrm', () => api.updateStudentCrm({ ...MOCK_STUDENTS_CRM[0], id: 11 }), 'PUT', '/api/crm/students/11', { ...MOCK_STUDENTS_CRM[0], id: 11 }],
      ['deleteStudentCrm', () => api.deleteStudentCrm(11), 'DELETE', '/api/crm/students/11', null],
      ['submitLeadSignup', () => api.submitLeadSignup({ name: 'Ani', whatsapp: '0812', courseId: 0, website: '' }), 'POST', '/api/public/leads', { name: 'Ani', whatsapp: '0812', courseId: 0, website: '' }],
      ['createSession', () => api.createSession({ studentId: 1 }), 'POST', '/api/sessions', { studentId: 1 }],
      ['updateSession', () => api.updateSession(5, { status: 'cancelled' }), 'PUT', '/api/sessions/5', { status: 'cancelled' }],
      ['deleteSession', () => api.deleteSession(5), 'DELETE', '/api/sessions/5', null],
    ];

    for (const [name, call, method, path, body] of cases) {
      it(`${name} sends ${method} ${path}`, () => {
        const r = record(call());
        const req = http.expectOne(`${BASE}${path}`);
        expect(req.request.method).toBe(method);
        expect(req.request.body).toEqual(body);
        req.flush({ id: 1 });
        expect(r.values).toEqual([{ id: 1 }]);
      });

      it(`${name} surfaces a failure instead of echoing the payload`, () => {
        const r = record(call());
        http.expectOne(`${BASE}${path}`).flush({ error: 'nope' }, { status: 422, statusText: 'Unprocessable' });
        expect(r.values).toEqual([]);
        expect(r.error?.status).toBe(422);
        expect(r.error?.error).toEqual({ error: 'nope' });
      });
    }
  });

  // ── Landing catalogue ───────────────────────────────────────────────────
  describe('getCoursesForLanding', () => {
    it('reports live:true with the gateway catalogue', () => {
      const r = record(api.getCoursesForLanding());
      http.expectOne(`${BASE}/api/courses`).flush([course]);
      expect(r.values).toEqual([{ courses: [course], live: true }]);
    });

    it('treats a null body as an empty live catalogue', () => {
      const r = record(api.getCoursesForLanding());
      http.expectOne(`${BASE}/api/courses`).flush(null);
      expect(r.values).toEqual([{ courses: [], live: true }]);
    });

    // The sign-up form keys off this flag: a sample course id must never be
    // written into a real lead.
    it('reports live:false with the bundled sample when the gateway fails', () => {
      const r = record(api.getCoursesForLanding());
      http.expectOne(`${BASE}/api/courses`).flush(null, SERVER_ERROR);
      expect(r.values).toEqual([{ courses: MOCK_COURSES, live: false }]);
      expect(r.error).toBeUndefined();
    });
  });

  describe('course images', () => {
    it('uploads the file as multipart form data with no fallback', () => {
      const file = new File(['x'], 'photo.jpg', { type: 'image/jpeg' });
      const r = record(api.uploadCourseImage(7, file));
      const req = http.expectOne(`${BASE}/api/courses/7/image`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body instanceof FormData).toBeTrue();
      expect((req.request.body as FormData).get('file')).toBe(file);
      req.flush(null, SERVER_ERROR);
      expect(r.error?.status).toBe(500);
      expect(r.values).toEqual([]);
    });

    it('builds a cache-busting image url from the stored name', () => {
      expect(api.courseImageUrl(course)).toBe(`${BASE}/api/courses/7/image?v=abc123.jpg`);
    });
  });

  // ── Public schedule: booked slots never leak a name ─────────────────────
  describe('getPublicInstructorSchedules', () => {
    const live: Instructor[] = [{
      id: 1, name: 'Pak A', gender: 'L', age: 40, vehicle: 'Avanza', transmission: 'Manual',
      schedule: [
        { day: 'Senin', timeSlot: '08:00', status: 'Tersedia' },
        { day: 'Senin', timeSlot: '10:00', status: 'Libur' },
        { day: 'Senin', timeSlot: '13:00', status: 'Budi Santoso' },
      ],
    }];

    it('masks any booked status that slipped through from the gateway', () => {
      const r = record(api.getPublicInstructorSchedules());
      const req = http.expectOne(`${BASE}/api/instructors/schedule/public`);
      expect(req.request.method).toBe('GET');
      req.flush(live);
      expect(r.values[0][0].schedule.map(s => s.status)).toEqual(['Tersedia', 'Libur', 'Terisi']);
    });

    it('falls back to the bundled roster, masked, without mutating it', () => {
      const before = JSON.stringify(MOCK_INSTRUCTORS);
      const r = record(api.getPublicInstructorSchedules());
      http.expectOne(`${BASE}/api/instructors/schedule/public`).flush(null, SERVER_ERROR);
      const statuses = r.values[0].flatMap(i => i.schedule.map(s => s.status));
      expect(r.values[0].length).toBe(MOCK_INSTRUCTORS.length);
      expect(statuses.every(s => ['Tersedia', 'Libur', 'Terisi'].includes(s))).toBeTrue();
      expect(JSON.stringify(MOCK_INSTRUCTORS)).toBe(before);
    });
  });

  // ── AI analysis ─────────────────────────────────────────────────────────
  describe('analyzeSession', () => {
    it('posts the raw notes to the analyze endpoint', () => {
      const r = record(api.analyzeSession(session, 'parkir masih ragu'));
      const req = http.expectOne(`${BASE}/api/sessions/5/analyze`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ rawNotes: 'parkir masih ragu' });
      req.flush({ ...session, status: 'completed' });
      expect(r.values[0].status).toBe('completed');
    });

    // It writes the notes and the analysis, so a failure must not be dressed
    // up as an invented result.
    it('propagates a failure instead of inventing an analysis', () => {
      const r = record(api.analyzeSession(session, 'catatan'));
      http.expectOne(`${BASE}/api/sessions/5/analyze`).flush(null, SERVER_ERROR);
      expect(r.values).toEqual([]);
      expect(r.error?.status).toBe(500);
    });
  });

  // ── WhatsApp session controls ───────────────────────────────────────────
  describe('WhatsApp session controls', () => {
    const cases: Array<[string, () => Observable<unknown>, string, string]> = [
      ['getWhatsAppStatus', () => api.getWhatsAppStatus(), 'GET', '/api/admin/whatsapp/status'],
      ['startWhatsApp', () => api.startWhatsApp(), 'POST', '/api/admin/whatsapp/start'],
      ['stopWhatsApp', () => api.stopWhatsApp(), 'POST', '/api/admin/whatsapp/stop'],
      ['restartWhatsApp', () => api.restartWhatsApp(), 'POST', '/api/admin/whatsapp/restart'],
      ['logoutWhatsApp', () => api.logoutWhatsApp(), 'POST', '/api/admin/whatsapp/logout'],
    ];

    for (const [name, call, method, path] of cases) {
      it(`${name} calls ${method} ${path}`, () => {
        const r = record(call());
        const req = http.expectOne(`${BASE}${path}`);
        expect(req.request.method).toBe(method);
        req.flush({ status: 'WORKING' });
        expect(r.values).toEqual([{ status: 'WORKING' }]);
      });

      // Only the status read falls back; a failed action must say so.
      if (name === 'getWhatsAppStatus') {
        it(`${name} falls back to the offline status`, () => {
          const r = record(call());
          http.expectOne(`${BASE}${path}`).flush(null, SERVER_ERROR);
          expect(r.values).toEqual([MOCK_WHATSAPP_STATUS]);
        });
      } else {
        it(`${name} propagates a failure`, () => {
          const r = record(call());
          http.expectOne(`${BASE}${path}`).flush(null, SERVER_ERROR);
          expect(r.values).toEqual([]);
          expect(r.error?.status).toBe(500);
        });
      }
    }

    it('fetches the pairing QR as a blob with no fallback', () => {
      const r = record(api.getWhatsAppQR());
      const req = http.expectOne(`${BASE}/api/admin/whatsapp/qr`);
      expect(req.request.responseType).toBe('blob');
      req.flush(new Blob(['png']));
      expect(r.values[0] instanceof Blob).toBeTrue();
    });

    it('propagates a QR failure', () => {
      const r = record(api.getWhatsAppQR());
      http.expectOne(`${BASE}/api/admin/whatsapp/qr`).flush(new Blob([]), SERVER_ERROR);
      expect(r.error?.status).toBe(500);
    });

    it('sends a test message and returns the logged row', () => {
      const r = record(api.sendTestMessage('62812', 'halo'));
      const req = http.expectOne(`${BASE}/api/admin/whatsapp/send-test`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ phone: '62812', text: 'halo' });
      req.flush({ id: 3 });
      expect(r.values).toEqual([{ id: 3 } as any]);
    });

    it('propagates a failed test message, so the screen can say why', () => {
      const r = record(api.sendTestMessage('62812', 'halo'));
      http.expectOne(`${BASE}/api/admin/whatsapp/send-test`).flush(null, SERVER_ERROR);
      expect(r.values).toEqual([]);
      expect(r.error?.status).toBe(500);
    });
  });

  describe('getMessageLog', () => {
    it('sends no params when called bare', () => {
      record(api.getMessageLog());
      const req = http.expectOne(r => r.url === `${BASE}/api/admin/whatsapp/messages`);
      expect(req.request.params.keys()).toEqual([]);
      req.flush([]);
    });

    // Filtering is server-side; empty filter fields must not be sent as
    // blank params that would match nothing.
    it('sends only non-empty filters plus the paging cursor', () => {
      record(api.getMessageLog({ direction: 'inbound', phone: '', context: 'manual' } as any, { before: 40, limit: 25 }));
      const req = http.expectOne(r => r.url === `${BASE}/api/admin/whatsapp/messages`);
      const p = req.request.params;
      expect(p.get('direction')).toBe('inbound');
      expect(p.get('context')).toBe('manual');
      expect(p.has('phone')).toBeFalse();
      expect(p.get('before')).toBe('40');
      expect(p.get('limit')).toBe('25');
      req.flush([{ id: 1 }]);
    });

    it('omits zero paging values', () => {
      record(api.getMessageLog({}, {}));
      const req = http.expectOne(r => r.url === `${BASE}/api/admin/whatsapp/messages`);
      expect(req.request.params.keys()).toEqual([]);
      req.flush([]);
    });

    it('propagates a failure rather than showing an empty log', () => {
      const r = record(api.getMessageLog());
      http.expectOne(r2 => r2.url === `${BASE}/api/admin/whatsapp/messages`).flush(null, SERVER_ERROR);
      expect(r.values).toEqual([]);
      expect(r.error?.status).toBe(500);
    });
  });

  // ── WAHA settings: never invent values ──────────────────────────────────
  describe('WhatsApp connection settings have no fallback', () => {
    const input = { baseUrl: 'http://waha:3000', sessionName: 'default', apiKey: '' } as any;
    const cases: Array<[string, () => Observable<unknown>, string, string, unknown]> = [
      ['getWhatsAppConfig', () => api.getWhatsAppConfig(), 'GET', '/api/admin/whatsapp/config', null],
      ['saveWhatsAppConfig', () => api.saveWhatsAppConfig(input), 'PUT', '/api/admin/whatsapp/config', input],
      ['resetWhatsAppConfig', () => api.resetWhatsAppConfig(), 'DELETE', '/api/admin/whatsapp/config', null],
      ['testWhatsAppConfig', () => api.testWhatsAppConfig(input), 'POST', '/api/admin/whatsapp/config/test', input],
    ];

    for (const [name, call, method, path, body] of cases) {
      it(`${name} sends ${method} ${path}`, () => {
        const r = record(call());
        const req = http.expectOne(`${BASE}${path}`);
        expect(req.request.method).toBe(method);
        expect(req.request.body).toEqual(body);
        req.flush({ ok: true });
        expect(r.values).toEqual([{ ok: true }]);
      });

      it(`${name} propagates errors`, () => {
        const r = record(call());
        http.expectOne(`${BASE}${path}`).flush(null, SERVER_ERROR);
        expect(r.values).toEqual([]);
        expect(r.error?.status).toBe(500);
      });
    }
  });
});
