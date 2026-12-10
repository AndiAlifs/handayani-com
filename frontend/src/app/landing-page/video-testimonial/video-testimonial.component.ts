import { Component } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { IconComponent } from '../../shared/components/icon/icon.component';
import { RevealDirective } from '../../shared/directives/reveal.directive';

/**
 * "Cerita alumni": three short quotes and a link to the Instagram account.
 * The Instagram embeds this section used to load were heavy, slow to paint
 * and styled by Instagram, so the page now links out instead.
 */
@Component({
  selector: 'app-video-testimonial',
  standalone: true,
  imports: [TranslateModule, IconComponent, RevealDirective],
  templateUrl: './video-testimonial.component.html',
  styleUrls: ['./video-testimonial.component.css']
})
export class VideoTestimonialComponent {
  readonly quotes = [1, 2, 3];
}
