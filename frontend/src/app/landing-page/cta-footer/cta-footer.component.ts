import { Component } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { SignupFormComponent } from '../signup-form/signup-form.component';
import { IconComponent } from '../../shared/components/icon/icon.component';

@Component({
  selector: 'app-cta-footer',
  standalone: true,
  imports: [TranslateModule, SignupFormComponent, IconComponent],
  templateUrl: './cta-footer.component.html',
  styleUrl: './cta-footer.component.css'
})
export class CtaFooterComponent {
  currentYear = new Date().getFullYear();
}
