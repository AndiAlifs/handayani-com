import { Component, OnDestroy, OnInit, ElementRef, ViewChild, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { AttendanceService } from '../../core/services/attendance.service';
import { formatHours } from '../../core/utils/format-hours';
import { QrScanner, cameraErrorKind, ScannerError } from './qr-scanner';

type View = 'idle' | 'scanning' | 'confirm' | 'active' | 'done';

/**
 * Instructor screen for opening and closing a student's quota session.
 *
 * Deliberately not at /dashboard/sesi — that is the unrelated CRM/AI sessions
 * screen. Two different concepts share the word "session" in this codebase.
 */
@Component({
  selector: 'app-sesi-murid',
  standalone: true,
  imports: [CommonModule, FormsModule, TranslateModule],
  templateUrl: './sesi-murid.component.html',
  styleUrl: './sesi-murid.component.css',
})
export class SesiMuridComponent implements OnInit, OnDestroy {
  private api = inject(AttendanceService);
  private translate = inject(TranslateService);
  private scanner = new QrScanner();

  @ViewChild('video') videoRef?: ElementRef<HTMLVideoElement>;

  view = signal<View>('idle');
  scan = signal<any>(null);
  active = signal<any>(null);
  elapsed = signal('');
  error = signal('');
  cameraError = signal<ScannerError | ''>('');
  manualCode = '';
  students = signal<any[]>([]);
  notes = '';
  /** The selected student's recorded sessions (instructor-side riwayat). */
  riwayat = signal<any[]>([]);
  doneStudent = signal<{ id: number; name: string } | null>(null);
  /** In-flight guard for endSession — see the comment there. */
  ending = signal(false);
  /** In flight from the Mulai tap until the gateway answers, the location
   *  lookup included (up to 8 s): a second tap sent a second start, which
   *  409'd and left its error over the lesson the first one had opened. */
  starting = signal(false);
  private timer?: number;

  ngOnInit() {
    this.restoreActive();
    this.refreshStudents();
  }

  /**
   * Shows the instructor's open session, if any, so closing the browser
   * mid-lesson does not orphan it. Also used after an end request finds the
   * session on screen already gone.
   *
   * A failure is said out loud: it used to leave the screen idle with a lesson
   * still open, and every scan then failed with "Masih ada sesi aktif".
   */
  private restoreActive() {
    this.api.insActiveSession().subscribe({
      next: (r) => {
        if (r?.data) {
          this.active.set(r.data);
          this.view.set('active');
          this.startTimer();
        } else if (this.view() === 'active') {
          if (this.timer) clearInterval(this.timer);
          this.active.set(null);
          this.view.set('idle');
        }
      },
      error: (e) => this.error.set(this.requestErrorMessage(e, 'SESI_MURID.ACTIVE_LOAD_FAILED')),
    });
  }

  ngOnDestroy() {
    this.scanner.stop();
    if (this.timer) clearInterval(this.timer);
  }

  async startScanning() {
    this.error.set('');
    this.cameraError.set('');

    const video = this.videoRef?.nativeElement;
    if (!video) {
      // Never fail silently here: an earlier version returned quietly and left
      // the screen stuck on a dead viewfinder with no way forward but Cancel.
      this.cameraError.set('unknown');
      return;
    }

    this.view.set('scanning');
    try {
      await this.scanner.start(video, (code) => {
        this.scanner.stop();
        this.resolve(code);
      });
    } catch (e: any) {
      this.scanner.stop();
      this.cameraError.set(cameraErrorKind(e));
      this.view.set('idle');
    }
  }

  cancelScanning() {
    this.scanner.stop();
    this.view.set('idle');
  }

  submitManual() {
    if (this.manualCode.trim()) this.resolve(this.manualCode.trim());
  }

  /**
   * A scan resolves to a preview. It never writes — a misfire must not create
   * a quota-affecting record needing admin cleanup.
   */
  private resolve(code: string) {
    this.api.insScan(code).subscribe({
      next: (r) => {
        this.scan.set(r);
        this.view.set('confirm');
        if (r?.student?.id) this.loadRiwayat(r.student.id);
      },
      error: (e) => {
        this.error.set(this.requestErrorMessage(e, 'SESI_MURID.CODE_NOT_FOUND'));
        this.view.set('idle');
      },
    });
  }

  /**
   * Turns a failed request into something true.
   *
   * status 0 means the request never reached the gateway. Reporting "code not
   * found" then sends an instructor hunting for a bad QR when the real problem
   * is the server being down — so an unreachable gateway gets its own message,
   * and only a real response falls through to the caller's default.
   */
  private requestErrorMessage(e: any, fallbackKey: string): string {
    if (!e?.status) return this.translate.instant('SESI_MURID.CONNECTION_FAILED');
    return e?.error?.error ?? this.translate.instant(fallbackKey);
  }

  /** Indonesian writes decimals with a comma, so "6.5 jam" read wrong. */
  hours(value: number | null | undefined): string {
    return formatHours(value, this.translate.currentLang);
  }

  /**
   * Third-fallback picker. Its list comes from insGetStudents, which the gateway
   * scopes to the caller's OWN students (GetStudents: WHERE instructor_id =
   * caller), so a picked student is never a substitute — is_substitute is
   * correctly false here. The substitute path is only reachable by SCANNING
   * another instructor's QR, which goes through resolve()/insScan/ResolveScan and
   * is computed server-side. Quota/active-session are still enforced by the
   * backend on start (it 409s), so the fabricated preview cannot open a session
   * the backend would reject.
   */
  resolveById(student: any) {
    this.scan.set({
      student: {
        id: student.id,
        name: student.name,
        remaining_quota_hours: student.remaining_quota_hours,
        is_active: student.is_active,
      },
      assigned_instructor: { id: student.instructor_id, full_name: '' },
      is_substitute: false,
      today_plan: null,
      blockers: student.is_active === false
        ? ['student_inactive']
        : student.remaining_quota_hours <= 0 ? ['quota_exhausted'] : [],
      active_session: null,
    });
    this.view.set('confirm');
    this.loadRiwayat(student.id);
  }

  private loadRiwayat(studentId: number) {
    this.api.insGetStudentSessions(studentId).subscribe({
      // Completed sessions only, matching the student's own page.
      next: (r: any) => this.riwayat.set((r?.data ?? []).filter((s: any) => s.check_out_time)),
      error: () => this.riwayat.set([]),
    });
  }

  /**
   * Populates the third-fallback picker, and refreshes it after a session so
   * the listed quotas reflect the deduction. Failure is silent: the scan and
   * manual-code paths do not depend on it.
   */
  private refreshStudents() {
    this.api.insGetStudents('true').subscribe({
      next: (r: any) => this.students.set(r?.data ?? []),
      error: () => {},
    });
  }

  confirmStart() {
    const s = this.scan();
    if (!s || s.blockers?.length || this.starting()) return;
    this.starting.set(true);
    this.error.set('');
    if (!navigator.geolocation) {
      this.doStart(s, 0, 0);
      return;
    }
    navigator.geolocation.getCurrentPosition(
      (p) => this.doStart(s, p.coords.latitude, p.coords.longitude),
      // 0/0 means "no GPS" server-side, so a denied prompt must not block the
      // lesson.
      () => this.doStart(s, 0, 0),
      { enableHighAccuracy: true, timeout: 8000 },
    );
  }

  private doStart(s: any, latitude: number, longitude: number) {
    // student_id only, never qr_code: the scan already resolved the code to an
    // id, and the backend rejects a payload carrying both. The qr_code path on
    // /session/start stays available for direct API clients.
    this.api.insStartSession({
      student_id: s.student.id,
      latitude,
      longitude,
      confirm_substitute: !!s.is_substitute,
    }).subscribe({
      next: (r) => {
        this.starting.set(false);
        this.error.set('');
        this.active.set(r.data);
        this.view.set('active');
        this.startTimer();
      },
      error: (e) => {
        this.starting.set(false);
        this.error.set(this.requestErrorMessage(e, 'SESI_MURID.START_FAILED'));
      },
    });
  }

  endSession() {
    // Guard the double tap. Unlike /session/start, which the
    // uniq_open_session_per_instructor index protects server-side, two
    // in-flight /session/end requests would each deduct the student's quota
    // for the same lesson. The backend now rejects the second with a 409, but
    // not sending it at all is what keeps the instructor from seeing an error
    // for something they did nothing wrong in.
    if (this.ending()) return;
    this.ending.set(true);
    const a = this.active();
    const studentId = a?.student_id ?? a?.student?.id;
    const studentName = a?.student?.name ?? '';
    // Pinned to the session on screen. Sent without an id, the gateway closes
    // whichever session the instructor has open NOW: with the screen stale (a
    // second tab or phone, or a manager's force-close and a new lesson since)
    // that was another student's lesson, charged to them with these notes.
    const payload: { notes: string; session_id?: number } = { notes: this.notes };
    if (a?.id) payload.session_id = a.id;
    this.api.insEndSession(payload).subscribe({
      next: () => {
        this.ending.set(false);
        this.notes = '';
        if (this.timer) clearInterval(this.timer);
        this.active.set(null);
        // Show the just-recorded session in the instructor's riwayat, and refresh
        // the picker so quotas reflect the deduction.
        this.doneStudent.set(studentId ? { id: studentId, name: studentName } : null);
        if (studentId) this.loadRiwayat(studentId);
        this.refreshStudents();
        this.view.set('done');
      },
      error: (e) => {
        this.ending.set(false);
        this.error.set(this.requestErrorMessage(e, 'SESI_MURID.END_FAILED'));
        // The session on screen is no longer open: show what really is.
        if (e?.status === 404) this.restoreActive();
      },
    });
  }

  private startTimer() {
    if (this.timer) clearInterval(this.timer);
    const tick = () => {
      const a = this.active();
      if (!a?.check_in_time) return;
      const ms = Date.now() - new Date(a.check_in_time).getTime();
      const h = Math.floor(ms / 3600000);
      const m = Math.floor((ms % 3600000) / 60000);
      this.elapsed.set(h > 0 ? `${h} jam ${m} menit` : `${m} menit`);
    };
    tick();
    this.timer = setInterval(tick, 30000) as unknown as number;
  }
}
