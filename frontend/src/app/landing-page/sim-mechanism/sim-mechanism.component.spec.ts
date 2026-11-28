import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { SimMechanismComponent } from './sim-mechanism.component';
import { ApiService } from '../../core/services/api.service';
import { Mechanism } from '../../core/models/mechanism.model';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

describe('SimMechanismComponent', () => {
  let fixture: ComponentFixture<SimMechanismComponent>;
  let cmp: SimMechanismComponent;
  let api: jasmine.SpyObj<ApiService>;

  const steps: Mechanism[] = [
    { id: 1, requirementName: 'Pendaftaran', issuingBody: 'LPK', cost: 0, notes: 'Bawa KTP' },
    { id: 2, requirementName: 'Ujian Teori', issuingBody: 'Satpas', cost: 150000, notes: '' },
    { id: 3, requirementName: 'Ujian Praktik', issuingBody: 'Satpas', cost: 250000, notes: '' },
  ];

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['getMechanisms']);
    api.getMechanisms.and.returnValue(of(steps));
    TestBed.configureTestingModule({
      imports: [SimMechanismComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
      providers: [{ provide: ApiService, useValue: api }],
    });
    fixture = TestBed.createComponent(SimMechanismComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('loads the steps (content read, with fallback) and totals their cost', () => {
    expect(api.getMechanisms).toHaveBeenCalled();
    expect(cmp.mechanisms).toBe(steps);
    expect(cmp.totalCost).toBe(400000);
    expect(fixture.nativeElement.textContent).toContain('Ujian Praktik');
    expect(fixture.nativeElement.textContent).toContain('Bawa KTP');
  });

  it('formats a free step as "Gratis" and others as rupiah', () => {
    expect(cmp.formatPrice(0)).toBe('Gratis');
    expect(cmp.formatPrice(150000)).toContain('150.000');
    expect(cmp.formatPrice(150000)).toContain('Rp');
  });
});
