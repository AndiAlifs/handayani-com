import { Component, inject } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { LandingCatalogService } from '../landing-catalog.service';
import { Mechanism } from '../../core/models/mechanism.model';
import { IconComponent } from '../../shared/components/icon/icon.component';
import { RevealDirective } from '../../shared/directives/reveal.directive';
import { formatRupiah } from '../../shared/directives/count-up.directive';

/**
 * The official SIM steps and what each costs. The steps come from the landing
 * catalogue, which reads them once for this section and the price estimate,
 * so the two can never show different totals.
 */
@Component({
  selector: 'app-sim-mechanism',
  standalone: true,
  imports: [TranslateModule, IconComponent, RevealDirective],
  templateUrl: './sim-mechanism.component.html',
  styleUrl: './sim-mechanism.component.css'
})
export class SimMechanismComponent {
  private catalog = inject(LandingCatalogService);
  private translate = inject(TranslateService);

  /** The services Handayani's certificate counts towards. */
  readonly services = ['SIM.SERVICE_A', 'SIM.SERVICE_C', 'SIM.SERVICE_UPGRADE'];

  get mechanisms(): Mechanism[] {
    return this.catalog.mechanisms();
  }

  get totalCost(): number {
    return this.catalog.simCost();
  }

  formatPrice(price: number): string {
    if (price === 0) return this.translate.instant('SIM.FREE');
    return formatRupiah(price, this.translate.currentLang === 'en');
  }
}
