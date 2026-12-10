import { Component } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { RevealDirective } from '../../shared/directives/reveal.directive';

/**
 * The questions the admins answer most on WhatsApp. Native <details>, so it
 * works by keyboard and without JavaScript, and every answer is in the page
 * for search engines and the chat bot's crawl.
 */
@Component({
  selector: 'app-faq-section',
  standalone: true,
  imports: [TranslateModule, RevealDirective],
  templateUrl: './faq-section.component.html',
  styleUrl: './faq-section.component.css',
})
export class FaqSectionComponent {
  readonly items = [1, 2, 3, 4, 5];
}
