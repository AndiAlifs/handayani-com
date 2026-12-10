import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { of } from 'rxjs';
import { SimMechanismComponent } from './sim-mechanism.component';
import { LandingCatalogService } from '../landing-catalog.service';
import { ApiService } from '../../core/services/api.service';
import { Mechanism } from '../../core/models/mechanism.model';

class FakeLoader implements TranslateLoader {
  getTranslation(lang: string) { return of({ SIM: { FREE: lang === 'en' ? 'Free' : 'Gratis' } }); }
}

describe('SimMechanismComponent', () => {
  let fixture: ComponentFixture<SimMechanismComponent>;
  let cmp: SimMechanismComponent;
  let api: jasmine.SpyObj<ApiService>;

  const steps: Mechanism[] = [
    { id: 1, requirementName: 'Pendaftaran', issuingBody: 'LPK', cost: 0, notes: 'Bawa KTP' },
    { id: 2, requirementName: 'Ujian Teori', issuingBody: 'Polres', cost: 150000, notes: '' },
    { id: 3, requirementName: 'Ujian Praktik', issuingBody: 'Polres', cost: 250000, notes: '' },
  ];

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['getCourseCategories', 'getCoursesForLanding', 'getMechanisms']);
    api.getCourseCategories.and.returnValue(of([]));
    api.getCoursesForLanding.and.returnValue(of({ courses: [], live: true }));
    api.getMechanisms.and.returnValue(of(steps));
    TestBed.configureTestingModule({
      imports: [SimMechanismComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [LandingCatalogService, { provide: ApiService, useValue: api }],
    });
    TestBed.inject(TranslateService).use('id');
    fixture = TestBed.createComponent(SimMechanismComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('shows the steps from the shared catalogue and totals their cost', () => {
    expect(api.getMechanisms).toHaveBeenCalledTimes(1);
    expect(cmp.mechanisms).toEqual(steps);
    expect(cmp.totalCost).toBe(400000);
    const el: HTMLElement = fixture.nativeElement;
    expect(el.querySelectorAll('.step-card').length).toBe(3);
    expect(el.querySelector('.step-card.free')!.id).toBe('mech-1');
    expect(el.textContent).toContain('Ujian Praktik');
    expect(el.textContent).toContain('Bawa KTP');
    expect(el.querySelector('.total-value')!.textContent).toContain('400.000');
  });

  it('formats a free step in the visitor language and others as rupiah', () => {
    expect(cmp.formatPrice(0)).toBe('Gratis');
    expect(cmp.formatPrice(150000)).toContain('150.000');
    expect(cmp.formatPrice(150000)).toContain('Rp');
    TestBed.inject(TranslateService).use('en');
    expect(cmp.formatPrice(0)).toBe('Free');
    expect(cmp.formatPrice(150000)).toContain('150,000');
  });

  it('hides the total while no steps are loaded', () => {
    TestBed.inject(LandingCatalogService).mechanisms.set([]);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.total-cost')).toBeNull();
  });
});
