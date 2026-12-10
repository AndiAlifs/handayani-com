import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { CutiComponent } from './cuti.component';
import { environment } from '../../../environments/environment';

const leaveUrl = `${environment.apiBaseUrl}/api/attendance/leave`;

describe('CutiComponent', () => {
  beforeEach(() => TestBed.configureTestingModule({
    imports: [CutiComponent],
    providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
  }));
  it('renders', () => {
    const f = TestBed.createComponent(CutiComponent);
    f.detectChanges();
    expect(f.componentInstance).toBeTruthy();
  });

  describe('behaviour', () => {
    let fixture: ComponentFixture<CutiComponent>;
    let component: CutiComponent;
    let http: HttpTestingController;
    const el = () => fixture.nativeElement as HTMLElement;
    const submitBtn = () => el().querySelector('button[type=submit]') as HTMLButtonElement;
    const valid = { start_date: '2026-12-01', end_date: '2026-12-03', reason: 'Acara keluarga' };

    beforeEach(() => {
      http = TestBed.inject(HttpTestingController);
      fixture = TestBed.createComponent(CutiComponent);
      component = fixture.componentInstance;
      fixture.detectChanges();
    });

    afterEach(() => http.verify());

    it('does not submit an incomplete form', () => {
      expect(submitBtn().disabled).toBeTrue();
      component.form.patchValue({ start_date: '2026-12-01', end_date: '2026-12-03' });
      component.onSubmit();
      http.expectNone(leaveUrl);
      expect(component.submitting()).toBeFalse();
      expect(component.message()).toBe('');
    });

    // The gateway rejects end < start with its API field names; the form
    // keeps the button off and says so in Indonesian instead.
    it('refuses an end date before the start date', () => {
      component.form.setValue({ start_date: '2026-12-12', end_date: '2026-12-10', reason: 'Acara keluarga' });
      fixture.detectChanges();
      expect(component.form.hasError('endBeforeStart')).toBeTrue();
      expect(submitBtn().disabled).toBeTrue();
      expect(el().textContent).toContain('Tanggal selesai tidak boleh sebelum tanggal mulai.');
      expect((el().querySelector('#end-date') as HTMLInputElement).min).toBe('2026-12-12');
      component.onSubmit();
      http.expectNone(leaveUrl);

      component.form.patchValue({ end_date: '2026-12-12' });
      fixture.detectChanges();
      expect(component.form.valid).toBeTrue();
      expect(el().textContent).not.toContain('Tanggal selesai tidak boleh');
    });

    it('posts the request, confirms and clears the form', () => {
      component.form.setValue(valid);
      fixture.detectChanges();
      expect(submitBtn().disabled).toBeFalse();
      (el().querySelector('form') as HTMLFormElement).dispatchEvent(new Event('submit'));

      expect(component.submitting()).toBeTrue();
      fixture.detectChanges();
      expect(submitBtn().textContent).toContain('Mengirim…');

      const req = http.expectOne(leaveUrl);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(valid);
      req.flush({ id: 9 });
      fixture.detectChanges();

      expect(component.submitting()).toBeFalse();
      expect(component.isError()).toBeFalse();
      expect(component.message()).toBe('Permohonan cuti terkirim. Pantau statusnya di Riwayat cuti.');
      expect(component.form.value).toEqual({ start_date: null, end_date: null, reason: null });
      const notice = el().querySelector('.notice')!;
      expect(notice.classList).toContain('is-ok');
      expect(notice.textContent).toContain('Permohonan cuti terkirim.');
    });

    it('shows the gateway error and keeps what was typed', () => {
      component.form.setValue(valid);
      component.onSubmit();
      http.expectOne(leaveUrl).flush({ error: 'Tanggal bertabrakan' }, { status: 409, statusText: 'Conflict' });
      fixture.detectChanges();
      expect(component.submitting()).toBeFalse();
      expect(component.isError()).toBeTrue();
      expect(component.message()).toBe('Tanggal bertabrakan');
      expect(component.form.value).toEqual(valid);
      expect(el().querySelector('.notice')!.classList).toContain('is-danger');
    });

    it('falls back to a generic error without a gateway message', () => {
      component.form.setValue(valid);
      component.onSubmit();
      http.expectOne(leaveUrl).flush(null, { status: 500, statusText: 'Server Error' });
      expect(component.message()).toBe('Permohonan cuti belum terkirim. Periksa koneksi Anda, lalu coba lagi.');
      expect(component.isError()).toBeTrue();
    });

    it('a new submit clears the previous message', () => {
      component.form.setValue(valid);
      component.message.set('lama');
      component.onSubmit();
      expect(component.message()).toBe('');
      http.expectOne(leaveUrl).flush({});
    });
  });
});
