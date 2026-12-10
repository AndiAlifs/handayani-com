import { Component, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { AuthService } from '../../core/services/auth.service';
import { ThemeService } from '../../core/services/theme.service';

@Component({
  selector: 'app-login',
  standalone: true,
  imports: [CommonModule, FormsModule],
  templateUrl: './login.component.html',
  styleUrl: './login.component.css'
})
export class LoginComponent {
  username = '';
  password = '';
  isLoading = signal(false);
  errorMessage = signal('');
  showPassword = signal(false);
  readonly theme = inject(ThemeService);

  constructor(
    private authService: AuthService,
    private router: Router
  ) {
    // If already logged in, redirect to dashboard
    if (this.authService.isAuthenticated()) {
      this.router.navigate([this.authService.homeRoute()]);
    }
  }

  onLogin(): void {
    if (!this.username || !this.password) {
      this.errorMessage.set('Isi nama pengguna dan kata sandi Anda.');
      return;
    }

    this.isLoading.set(true);
    this.errorMessage.set('');
    this.authService.login(this.username, this.password).subscribe({
      next: (success) => {
        this.isLoading.set(false);
        if (success) {
          this.router.navigate([this.authService.homeRoute()]);
        } else {
          this.errorMessage.set('Nama pengguna atau kata sandi tidak cocok. Periksa keduanya, lalu coba lagi.');
        }
      },
      // Not a wrong password: the gateway's lockout (429, with its own
      // message) or a server that could not be reached. Saying "salah" here
      // sent a locked-out user back to retry and extend the lockout.
      error: (e) => {
        this.isLoading.set(false);
        this.errorMessage.set(e?.status === 429
          ? (e?.error?.error || 'Terlalu banyak percobaan masuk. Coba lagi dalam 15 menit.')
          : 'Tidak dapat terhubung ke server. Periksa koneksi Anda, lalu coba lagi.');
      },
    });
  }

  togglePassword(): void {
    this.showPassword.update(v => !v);
  }
}
