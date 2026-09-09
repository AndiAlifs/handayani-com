import { Component, inject } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { LanguageService } from './core/services/language.service';

@Component({
  selector: 'app-root',
  standalone: true,
  imports: [RouterOutlet],
  template: `<router-outlet></router-outlet>`,
  styles: [`:host { display: block; }`]
})
export class AppComponent {
  private language = inject(LanguageService);

  constructor() {
    // Applies the stored choice. This used to be a hardcoded use('id'), which
    // reset the language on every reload — see LanguageService.
    this.language.init();
  }
}
