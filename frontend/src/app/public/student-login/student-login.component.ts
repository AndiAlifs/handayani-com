import { Component, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { Router, RouterModule } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { PublicStudentService, StudentLoginChoice } from '../student-page/public-student.service';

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

  submit(): void {
    const wa = this.whatsapp.trim();
    if (wa.replace(/\D/g, '').length < 8) {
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
        this.error.set(e?.status === 429 ? 'too_many' : 'not_found');
      },
    });
  }

  choose(token: string): void {
    this.router.navigate(['/s', token]);
  }
}
