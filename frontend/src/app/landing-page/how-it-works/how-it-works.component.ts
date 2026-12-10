import { Component } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { IconComponent } from '../../shared/components/icon/icon.component';
import { RevealDirective } from '../../shared/directives/reveal.directive';

/**
 * "Tiga langkah": sign up, practise, get the SIM. A road runs through the
 * three steps and a car drives along it as the section scrolls past; that is
 * CSS only (scroll-driven animation), so browsers without it, and visitors
 * who ask for reduced motion, see the finished road.
 */
@Component({
  selector: 'app-how-it-works',
  standalone: true,
  imports: [TranslateModule, IconComponent, RevealDirective],
  templateUrl: './how-it-works.component.html',
  styleUrl: './how-it-works.component.css',
})
export class HowItWorksComponent {
  readonly steps = [1, 2, 3];
}
