import { Component, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { Router, RouterModule } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { PublicStudentService, StudentLoginChoice } from '../student-page/public-student.service';

/** Matches the server's own pre-lookup guard in PublicStudentLogin. */
const MIN_WHATSAPP_DIGITS = 8;

/**
 * Student login by WhatsApp number. On success the server sets the unlock cookie
 * and returns the page token; we route to /s/<token>, which then loads already
 * unlocked. Public — no auth, no dashboard shell.
 *
 * Knowing the full WhatsApp number is the credential (a deliberate product
 * choice); the server rate-limits guessing and never reveals whether a number
 * matched, so the only feedback here is a single generic "not found".
 */
@Component({
  selector: 'app-student-login',
  standalone: true,
  imports: [CommonModule, FormsModule, RouterModule, TranslateModule],
  templateUrl: './student-login.component.html',
  styleUrl: './student-login.component.css',
})
export class StudentLoginComponent {
  private api = inject(PublicStudentService);
  private router = inject(Router);

  whatsapp = '';
  submitting = signal(false);
  error = signal('');
  /** Non-empty when the number is shared by several students; shows a chooser. */
  choices = signal<StudentLoginChoice[]>([]);

  /**
   * The same digit-count rule submit() enforces, so the button cannot enable on
   * input submit() will immediately reject. Counting raw characters here — as
   * the template used to — let a punctuated "0812-345" enable the button and
   * then fail validation.
   */
  canSubmit(): boolean {
    return this.whatsapp.replace(/\D/g, '').length >= MIN_WHATSAPP_DIGITS;
  }

  submit(): void {
    // Enter in the field submits too, and the disabled button does not stop it.
    if (this.submitting()) return;
    const wa = this.whatsapp.trim();
    if (!this.canSubmit()) {
      this.error.set('invalid');
      return;
    }
    this.submitting.set(true);
    this.error.set('');
    this.choices.set([]);
    this.api.login(wa).subscribe({
      next: (res) => {
        this.submitting.set(false);
        if (res.students?.length) {
          this.choices.set(res.students);
        } else if (res.token) {
          this.router.navigate(['/s', res.token]);
        } else {
          this.error.set('not_found');
        }
      },
      error: (e) => {
        this.submitting.set(false);
        // Only a 401 means the number matched nobody. An outage used to say
        // so too, and a registered student went to ask the office why their
        // number was unknown.
        switch (e?.status) {
          case 429:
            this.error.set('too_many');
            break;
          case 400:
          case 401:
            this.error.set('not_found');
            break;
          default:
            this.error.set('failed');
        }
      },
    });
  }

  choose(token: string): void {
    this.router.navigate(['/s', token]);
  }
}
