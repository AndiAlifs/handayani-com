import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Observable } from 'rxjs';
import { AttendanceService } from './attendance.service';
import { environment } from '../../../environments/environment';

const B = environment.apiBaseUrl;
const A = `${B}/api/attendance`;
const ADM = `${B}/api/admin`;
const INS = `${B}/api/instructor`;

describe('AttendanceService', () => {
  let svc: AttendanceService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    svc = TestBed.inject(AttendanceService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const gps = { latitude: -5.1, longitude: 119.4 };
  const plan = { student_id: 3, days_of_week: [1, 3], start_time: '08:00', end_time: '09:00', from_date: '2026-11-01', to_date: '2026-11-30' };

  // [label, call, method, url, body]
  const cases: Array<[string, () => Observable<unknown>, string, string, unknown]> = [
    // Employee attendance + leave
    ['clockIn', () => svc.clockIn(gps), 'POST', `${A}/clock-in`, gps],
    ['clockOut', () => svc.clockOut(gps), 'POST', `${A}/clock-out`, gps],
    ['getTodayAttendance', () => svc.getTodayAttendance(), 'GET', `${A}/my-attendance/today`, null],
    ['getMyAttendanceHistory (defaults)', () => svc.getMyAttendanceHistory(), 'GET', `${A}/my-attendance/history?limit=50&offset=0`, null],
    ['getMyAttendanceHistory (paged)', () => svc.getMyAttendanceHistory(10, 20), 'GET', `${A}/my-attendance/history?limit=10&offset=20`, null],
    ['getMyOffices', () => svc.getMyOffices(), 'GET', `${A}/my-offices`, null],
    ['getOfficeLocation', () => svc.getOfficeLocation(), 'GET', `${A}/office-location`, null],
    ['submitLeave', () => svc.submitLeave({ reason: 'sakit' }), 'POST', `${A}/leave`, { reason: 'sakit' }],
    ['getTodayLeave', () => svc.getTodayLeave(), 'GET', `${A}/my-leave/today`, null],
    ['getMyLeaveHistory', () => svc.getMyLeaveHistory(), 'GET', `${A}/my-leave/history`, null],

    // Manager / admin
    ['getAllRecords', () => svc.getAllRecords(), 'GET', `${ADM}/records`, null],
    ['getDailyAttendance', () => svc.getDailyAttendance(), 'GET', `${ADM}/daily-attendance`, null],
    ['getPendingClockIns', () => svc.getPendingClockIns(), 'GET', `${ADM}/pending-clockins`, null],
    ['updateClockInStatus', () => svc.updateClockInStatus(4, 'approved'), 'PATCH', `${ADM}/clockin/4`, { status: 'approved' }],
    ['getAllLeaveRequests', () => svc.getAllLeaveRequests(), 'GET', `${ADM}/leaves`, null],
    ['updateLeaveStatus', () => svc.updateLeaveStatus(5, 'rejected'), 'PATCH', `${ADM}/leave/5`, { status: 'rejected' }],
    ['getAllEmployees', () => svc.getAllEmployees(), 'GET', `${ADM}/employees`, null],
    ['createEmployee', () => svc.createEmployee({ username: 'a' }), 'POST', `${ADM}/employees`, { username: 'a' }],
    ['updateEmployee', () => svc.updateEmployee(6, { username: 'b' }), 'PUT', `${ADM}/employees/6`, { username: 'b' }],
    ['deleteEmployee', () => svc.deleteEmployee(6), 'DELETE', `${ADM}/employees/6`, null],
    ['getAllOffices', () => svc.getAllOffices(), 'GET', `${ADM}/offices`, null],
    ['createOffice', () => svc.createOffice({ name: 'HQ' }), 'POST', `${ADM}/offices`, { name: 'HQ' }],
    ['updateOffice', () => svc.updateOffice(2, { name: 'HQ2' }), 'PUT', `${ADM}/offices/2`, { name: 'HQ2' }],
    ['deleteOffice', () => svc.deleteOffice(2), 'DELETE', `${ADM}/offices/2`, null],
    ['getManagerOffices', () => svc.getManagerOffices(), 'GET', `${ADM}/my-offices`, null],
    ['assignOffice', () => svc.assignOffice({ office_id: 1, manager_id: 2 }), 'POST', `${ADM}/offices/assign`, { office_id: 1, manager_id: 2 }],
    ['unassignOffice', () => svc.unassignOffice({ office_id: 1, manager_id: 2 }), 'POST', `${ADM}/offices/unassign`, { office_id: 1, manager_id: 2 }],
    ['getSettings', () => svc.getSettings(), 'GET', `${ADM}/settings`, null],
    ['getMinimumWorkHours', () => svc.getMinimumWorkHours(), 'GET', `${ADM}/settings/minimum-work-hours`, null],
    ['updateMinimumWorkHours', () => svc.updateMinimumWorkHours({ hours: 8 }), 'PUT', `${ADM}/settings/minimum-work-hours`, { hours: 8 }],
    ['getSessionDuration', () => svc.getSessionDuration(), 'GET', `${ADM}/settings/session-duration`, null],
    ['updateSessionDuration', () => svc.updateSessionDuration({ minutes: 60 }), 'PUT', `${ADM}/settings/session-duration`, { minutes: 60 }],
    ['getQuotaPresets', () => svc.getQuotaPresets(), 'GET', `${ADM}/settings/quota-presets`, null],
    ['updateQuotaPresets', () => svc.updateQuotaPresets({ presets: [10] }), 'PUT', `${ADM}/settings/quota-presets`, { presets: [10] }],

    // Students / learning plans (admin)
    ['getStudents', () => svc.getStudents(), 'GET', `${ADM}/students`, null],
    ['createStudent', () => svc.createStudent({ name: 'Ani' }), 'POST', `${ADM}/students`, { name: 'Ani' }],
    ['updateStudent', () => svc.updateStudent(3, { name: 'Ani' }), 'PUT', `${ADM}/students/3`, { name: 'Ani' }],
    ['archiveStudent', () => svc.archiveStudent(3), 'PUT', `${ADM}/students/3/archive`, {}],
    ['getStudentSessions', () => svc.getStudentSessions(3), 'GET', `${ADM}/students/3/sessions`, null],
    ['adjustStudentQuota', () => svc.adjustStudentQuota(3, 4.5), 'PUT', `${ADM}/students/3/adjust-quota`, { remaining_quota_hours: 4.5 }],
    ['reassignStudent', () => svc.reassignStudent(3, 9), 'PUT', `${ADM}/students/3/reassign`, { instructor_id: 9 }],
    ['getLearningPlans (no params)', () => svc.getLearningPlans(), 'GET', `${ADM}/learning-plans`, null],
    ['getLearningPlans (empty params)', () => svc.getLearningPlans({}), 'GET', `${ADM}/learning-plans`, null],
    ['getLearningPlans (all params)', () => svc.getLearningPlans({ instructor_id: 0, student_id: 3, period: 'week', start_date: '2026-11-01', end_date: '2026-11-07' }),
      'GET', `${ADM}/learning-plans?instructor_id=0&student_id=3&period=week&start_date=2026-11-01&end_date=2026-11-07`, null],
    ['createLearningPlan', () => svc.createLearningPlan({ student_id: 3 }), 'POST', `${ADM}/learning-plans`, { student_id: 3 }],
    ['updateLearningPlan', () => svc.updateLearningPlan(8, { status: 'done' }), 'PUT', `${ADM}/learning-plans/8`, { status: 'done' }],
    ['deleteLearningPlan', () => svc.deleteLearningPlan(8), 'DELETE', `${ADM}/learning-plans/8`, null],
    ['bulkCreateLearningPlans', () => svc.bulkCreateLearningPlans(plan), 'POST', `${ADM}/learning-plans/bulk`, plan],
    ['getAdminInstructors', () => svc.getAdminInstructors(), 'GET', `${ADM}/instructors`, null],
    ['getInstructorLoad', () => svc.getInstructorLoad(), 'GET', `${ADM}/instructor-load`, null],

    // Instructor self-service
    ['insGetStudents (all)', () => svc.insGetStudents(), 'GET', `${INS}/students`, null],
    ['insGetStudents (filtered)', () => svc.insGetStudents('true'), 'GET', `${INS}/students?active=true`, null],
    ['insCreateStudent', () => svc.insCreateStudent({ name: 'Ani', total_quota_hours: 10, whatsapp: '0812', gender: 'P' }), 'POST', `${INS}/students`, { name: 'Ani', total_quota_hours: 10, whatsapp: '0812', gender: 'P' }],
    ['insUpdateStudent', () => svc.insUpdateStudent(3, { name: 'Ani' }), 'PUT', `${INS}/students/3`, { name: 'Ani' }],
    ['insAdjustQuota', () => svc.insAdjustQuota(3, 2), 'PUT', `${INS}/students/3/adjust-quota`, { remaining_quota_hours: 2 }],
    ['insArchiveStudent', () => svc.insArchiveStudent(3), 'PUT', `${INS}/students/3/archive`, {}],
    ['insGetStudentSessions', () => svc.insGetStudentSessions(3), 'GET', `${INS}/students/3/sessions`, null],
    ['insGetSchedule (default)', () => svc.insGetSchedule(), 'GET', `${INS}/schedule?period=month`, null],
    ['insGetSchedule (range)', () => svc.insGetSchedule('week', '2026-11-02', '2026-11-08'), 'GET', `${INS}/schedule?period=week&start_date=2026-11-02&end_date=2026-11-08`, null],
    ['insCreateLearningPlan', () => svc.insCreateLearningPlan({ student_id: 3, scheduled_date: '2026-11-02', start_time: '08:00', end_time: '09:00' }), 'POST', `${INS}/schedule`, { student_id: 3, scheduled_date: '2026-11-02', start_time: '08:00', end_time: '09:00' }],
    ['insUpdateLearningPlan', () => svc.insUpdateLearningPlan(8, { status: 'cancelled' }), 'PUT', `${INS}/schedule/8`, { status: 'cancelled' }],
    ['insDeleteLearningPlan', () => svc.insDeleteLearningPlan(8), 'DELETE', `${INS}/schedule/8`, null],
    ['insBulkCreateLearningPlans', () => svc.insBulkCreateLearningPlans(plan), 'POST', `${INS}/schedule/bulk`, plan],
    // A scanned code is user input headed for a path segment.
    ['insScan', () => svc.insScan('AB/12 3'), 'GET', `${INS}/scan/AB%2F12%203`, null],
    ['insStartSession', () => svc.insStartSession({ qr_code: 'K7M4', latitude: 0, longitude: 0 }), 'POST', `${INS}/session/start`, { qr_code: 'K7M4', latitude: 0, longitude: 0 }],
    ['insEndSession', () => svc.insEndSession({ session_id: 2, notes: 'ok' }), 'POST', `${INS}/session/end`, { session_id: 2, notes: 'ok' }],
    ['insActiveSession', () => svc.insActiveSession(), 'GET', `${INS}/session/active`, null],
    ['insGetQuotaPresets', () => svc.insGetQuotaPresets(), 'GET', `${INS}/quota-presets`, null],

    // Curriculum
    ['listMaterials (all)', () => svc.listMaterials(), 'GET', `${B}/api/materials`, null],
    ['listMaterials (course)', () => svc.listMaterials(7), 'GET', `${B}/api/materials?course_id=7`, null],
    ['createMaterial', () => svc.createMaterial({ course_id: 7, title: 'Parkir' }), 'POST', `${ADM}/materials`, { course_id: 7, title: 'Parkir' }],
    ['updateMaterial', () => svc.updateMaterial(4, { title: 'Parkir 2' }), 'PUT', `${ADM}/materials/4`, { title: 'Parkir 2' }],
    ['deleteMaterial', () => svc.deleteMaterial(4), 'DELETE', `${ADM}/materials/4`, null],
    ['deleteMaterialFile', () => svc.deleteMaterialFile(12), 'DELETE', `${ADM}/material-files/12`, null],
    ['getSessionFeedback', () => svc.getSessionFeedback(), 'GET', `${B}/api/session-feedback`, null],

    // Notifications + send policy + opt-outs
    ['listNotifications', () => svc.listNotifications(), 'GET', `${ADM}/notifications`, null],
    ['updateNotification', () => svc.updateNotification('lead_welcome', { enabled: true }), 'PUT', `${ADM}/notifications/lead_welcome`, { enabled: true }],
    ['getSendPolicy', () => svc.getSendPolicy(), 'GET', `${ADM}/whatsapp/send-policy`, null],
    ['updateSendPolicy', () => svc.updateSendPolicy({ paused: true }), 'PUT', `${ADM}/whatsapp/send-policy`, { paused: true }],
    ['listOptOuts', () => svc.listOptOuts(), 'GET', `${ADM}/whatsapp/opt-outs`, null],
    ['createOptOut', () => svc.createOptOut({ phone: '62812' }), 'POST', `${ADM}/whatsapp/opt-outs`, { phone: '62812' }],
    ['deleteOptOut', () => svc.deleteOptOut(3), 'DELETE', `${ADM}/whatsapp/opt-outs/3`, null],

    // AI assistant
    ['getAIConfig', () => svc.getAIConfig(), 'GET', `${ADM}/ai/config`, null],
    ['updateAIConfig', () => svc.updateAIConfig({ persona: 'Yani' }), 'PUT', `${ADM}/ai/config`, { persona: 'Yani' }],
    ['resetAIConfig', () => svc.resetAIConfig(), 'DELETE', `${ADM}/ai/config`, null],
    ['testAIConfig (message)', () => svc.testAIConfig('halo'), 'POST', `${ADM}/ai/config/test`, { message: 'halo' }],
    ['testAIConfig (blank)', () => svc.testAIConfig(), 'POST', `${ADM}/ai/config/test`, { message: '' }],
  ];

  for (const [label, call, method, url, body] of cases) {
    it(`${label} → ${method} ${url.replace(B, '')}`, () => {
      let got: unknown;
      call().subscribe(v => (got = v));
      const req = http.expectOne(url);
      expect(req.request.method).toBe(method);
      expect(req.request.body).toEqual(body);
      req.flush({ ok: label });
      expect(got).toEqual({ ok: label });
    });
  }

  it('propagates errors (no fallback anywhere in this service)', () => {
    let status = 0;
    svc.getTodayAttendance().subscribe({ error: e => (status = e.status) });
    http.expectOne(`${A}/my-attendance/today`).flush(null, { status: 503, statusText: 'Unavailable' });
    expect(status).toBe(503);
  });

  it('downloads the roster as a blob', () => {
    let got: Blob | undefined;
    svc.downloadStudentRoster().subscribe(b => (got = b));
    const req = http.expectOne(`${ADM}/students/roster.xlsx`);
    expect(req.request.method).toBe('GET');
    expect(req.request.responseType).toBe('blob');
    req.flush(new Blob(['xlsx']));
    expect(got instanceof Blob).toBeTrue();
  });

  it('uploads a material file as multipart with the file under "file"', () => {
    const file = new File(['pdf'], 'modul.pdf', { type: 'application/pdf' });
    svc.uploadMaterialFile(4, file).subscribe();
    const req = http.expectOne(`${ADM}/materials/4/files`);
    expect(req.request.method).toBe('POST');
    expect(req.request.body instanceof FormData).toBeTrue();
    expect((req.request.body as FormData).get('file')).toBe(file);
    // The browser must set the multipart boundary itself.
    expect(req.request.headers.has('Content-Type')).toBeFalse();
    req.flush({ id: 1 });
  });

  it('builds the material file url on the plain /api group', () => {
    expect(svc.materialFileUrl(12)).toBe(`${B}/api/material-files/12`);
  });
});
