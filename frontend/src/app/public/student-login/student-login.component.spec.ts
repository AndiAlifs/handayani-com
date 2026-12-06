import { TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { Router, provideRouter } from '@angular/router';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { StudentLoginComponent } from './student-login.component';
import { PublicStudentService } from '../student-page/public-student.service';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

describe('StudentLoginComponent', () => {
  let component: StudentLoginComponent;
  let api: jasmine.SpyObj<PublicStudentService>;
  let router: jasmine.SpyObj<Router>;

  beforeEach(() => {
    api = jasmine.createSpyObj('PublicStudentService', ['login']);
    router = jasmine.createSpyObj('Router', ['navigate']);
    TestBed.configureTestingModule({
      providers: [
        { provide: PublicStudentService, useValue: api },
        { provide: Router, useValue: router },
      ],
    });
    // Construct in the injection context so inject() resolves the spies, without
    // rendering the template (which would drag in RouterLink and the translate pipe).
    component = TestBed.runInInjectionContext(() => new StudentLoginComponent());
  });

  it('routes to the student page on a successful single-match login', () => {
    api.login.and.returnValue(of({ token: 'tok999' }));
    component.whatsapp = '081234567890';
    component.submit();
    expect(api.login).toHaveBeenCalledWith('081234567890');
    expect(router.navigate).toHaveBeenCalledWith(['/s', 'tok999']);
    expect(component.error()).toBe('');
  });

  it('shows a chooser instead of navigating when the number is shared', () => {
    api.login.and.returnValue(of({ students: [
      { name_masked: 'Aul** R*****', token: 't1' },
      { name_masked: 'Bud** S*****', token: 't2' },
    ]}));
    component.whatsapp = '081234567890';
    component.submit();
    expect(component.choices().length).toBe(2);
    expect(router.navigate).not.toHaveBeenCalled();
    // Picking one then routes to that student's page.
    component.choose('t2');
    expect(router.navigate).toHaveBeenCalledWith(['/s', 't2']);
  });

  it('shows a not-found error when the number does not match', () => {
    api.login.and.returnValue(throwError(() => ({ status: 401 })));
    component.whatsapp = '081234567890';
    component.submit();
    expect(component.error()).toBe('not_found');
    expect(router.navigate).not.toHaveBeenCalled();
  });

  it('rejects an obviously invalid number without calling the server', () => {
    component.whatsapp = '123';
    component.submit();
    expect(api.login).not.toHaveBeenCalled();
    expect(component.error()).toBe('invalid');
  });

  // Counting digits, not characters: "0812-345" is 7 digits and must not
  // enable a button that submit() would then reject.
  it('enables submit only with enough digits', () => {
    component.whatsapp = '0812-345';
    expect(component.canSubmit()).toBeFalse();
    component.whatsapp = '0812-3456';
    expect(component.canSubmit()).toBeTrue();
  });

  it('sends the trimmed number and clears an earlier chooser and error', () => {
    api.login.and.returnValue(of({ token: 'tok1' }));
    component.choices.set([{ name_masked: 'X', token: 'old' }]);
    component.error.set('not_found');
    component.whatsapp = '  081234567890  ';
    component.submit();
    expect(api.login).toHaveBeenCalledWith('081234567890');
    expect(component.choices()).toEqual([]);
    expect(component.error()).toBe('');
    expect(component.submitting()).toBeFalse();
  });

  it('treats an empty chooser with no token as not found', () => {
    api.login.and.returnValue(of({ students: [] }));
    component.whatsapp = '081234567890';
    component.submit();
    expect(component.error()).toBe('not_found');
    expect(router.navigate).not.toHaveBeenCalled();
  });

  it('treats a response with neither token nor students as not found', () => {
    api.login.and.returnValue(of({}));
    component.whatsapp = '081234567890';
    component.submit();
    expect(component.error()).toBe('not_found');
  });

  it('says when there were too many attempts', () => {
    api.login.and.returnValue(throwError(() => ({ status: 429 })));
    component.whatsapp = '081234567890';
    component.submit();
    expect(component.error()).toBe('too_many');
    expect(component.submitting()).toBeFalse();
  });

  // Pass 32: an outage is not an unknown number.
  it('does not call the number unknown when the server is down', () => {
    for (const status of [0, 500, 503]) {
      api.login.and.returnValue(throwError(() => ({ status })));
      component.whatsapp = '081234567890';
      component.submit();
      expect(component.error()).withContext(`status ${status}`).toBe('failed');
      expect(component.submitting()).toBeFalse();
    }
  });

  it('sends one request while one is in flight (Enter bypasses the disabled button)', () => {
    api.login.and.returnValue(new Subject<never>());
    component.whatsapp = '081234567890';
    component.submit();
    component.submit();
    expect(api.login).toHaveBeenCalledTimes(1);
  });
});

describe('StudentLoginComponent (rendered)', () => {
  it('submits from the form and shows the chooser', () => {
    const api = jasmine.createSpyObj<PublicStudentService>('PublicStudentService', ['login']);
    api.login.and.returnValue(of({ students: [
      { name_masked: 'Aul** R*****', token: 't1' },
      { name_masked: 'Bud** S*****', token: 't2' },
    ]}));
    TestBed.configureTestingModule({
      imports: [StudentLoginComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [provideRouter([]), { provide: PublicStudentService, useValue: api }],
    });
    const navigate = spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
    const fixture = TestBed.createComponent(StudentLoginComponent);
    fixture.detectChanges();
    fixture.componentInstance.whatsapp = '081234567890';
    fixture.detectChanges();
    (fixture.nativeElement.querySelector('button') as HTMLButtonElement).click();
    fixture.detectChanges();
    const choices = fixture.nativeElement.querySelectorAll('.choice') as NodeListOf<HTMLButtonElement>;
    expect(choices.length).toBe(2);
    expect(choices[1].textContent).toContain('Bud** S*****');
    choices[1].click();
    expect(navigate).toHaveBeenCalledWith(['/s', 't2']);
  });
});
