import { TestBed } from '@angular/core/testing';
import { of, throwError } from 'rxjs';
import { Router } from '@angular/router';
import { StudentLoginComponent } from './student-login.component';
import { PublicStudentService } from '../student-page/public-student.service';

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
});
