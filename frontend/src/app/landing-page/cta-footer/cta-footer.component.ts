import { Component } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

@Component({
  selector: 'app-cta-footer',
  standalone: true,
  imports: [TranslateModule],
  templateUrl: './cta-footer.component.html',
  styleUrl: './cta-footer.component.css'
})
export class CtaFooterComponent {
  currentYear = new Date().getFullYear();
}
