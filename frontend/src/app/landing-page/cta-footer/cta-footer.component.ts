import { Component } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { SignupFormComponent } from '../signup-form/signup-form.component';

@Component({
  selector: 'app-cta-footer',
  standalone: true,
  imports: [TranslateModule, SignupFormComponent],
  templateUrl: './cta-footer.component.html',
  styleUrl: './cta-footer.component.css'
})
export class CtaFooterComponent {
  currentYear = new Date().getFullYear();
}
