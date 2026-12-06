# Code review — whole codebase, tenth pass (2026-12-07)

**Scope:** the whole repository at `916ca38`. This pass covered:
- the frontend auth (`AuthService`, the interceptor, the guards, the staff login screen);
- `AttendanceService`;
- the clock-in screen;
- the approvals screen.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Staff login | A lockout (429) or an unreachable server is shown as "Username atau password salah" | ✅ Fixed |
| 2 | nit | Clock-in | A pending clock-in shows only "Status: pending", without the gateway's reason; an old success notice stays beside a new error | ✅ Fixed |

Verification:
- `ng test` (headless Chrome): 1222 passed.
- Run against the old code, each new spec fails:
  - `LoginComponent tells a locked-out user to wait…`. The old component had no error handler, so the error went unhandled and broke the rest of that run.
  - `AuthService … passes a lockout or a server failure on as an error`
  - `AbsensiComponent … explains a pending clock-in with the gateway's reason`
- No Go or Python file changed.

---

## 1. A lockout reads as a wrong password

- **Files:**
  - [frontend/src/app/core/services/auth.service.ts](../frontend/src/app/core/services/auth.service.ts) (`login`)
  - [frontend/src/app/auth/login/login.component.ts](../frontend/src/app/auth/login/login.component.ts) (`onLogin`)
- **Problem:** `login` caught every error and returned `false`, and the screen turned `false` into "Username atau password salah" (wrong username or password).
- **Failure scenarios:**
  - After 20 failed attempts from one address, the gateway answers 429 for 15 minutes ("Terlalu banyak percobaan masuk…", too many login attempts). The user was told their password was wrong, so they kept trying it, or tried other passwords, while the lockout held.
  - A gateway that was down or unreachable gave the same message.
  - The student login screen already tells these cases apart.
- **Fix:**
  - `login` still returns `false` for a 401, or for a response without a token. Any other HTTP failure is passed on as an error.
  - The screen shows the gateway's lockout message for a 429, and a connection message for anything else.
- **Specs:**
  - `passes a lockout or a server failure on as an error, not as a wrong password` (AuthService)
  - `tells a locked-out user to wait, and an unreachable server apart from a wrong password` (LoginComponent)

## 2. Clock-in notices (nit)

- **File:** [frontend/src/app/dashboard/absensi/absensi.component.ts](../frontend/src/app/dashboard/absensi/absensi.component.ts) (new `clockInNotice`, `withPosition`)
- **Problem:**
  - The gateway explains a clock-in, for example "Berhasil melakukan clock-in - Masuk diluar radius kantor - Terlambat 12 menit" (clocked in outside the office radius, 12 minutes late). The screen showed only "Status: pending", so an employee waiting for approval could not tell why.
  - A new attempt also cleared the old error but not the old success message, so "Status: approved" could show next to a new failure.
- **Fix:**
  - The screen shows the gateway's message, adding "menunggu persetujuan manager" (waiting for manager approval) when the clock-in is pending.
  - Both notices reset at the start of each attempt.
- **Spec:** `explains a pending clock-in with the gateway's reason`

---

## Reviewed with no finding

- `authInterceptor`:
  - skips `/api/public/*`;
  - a 401 clears both the token and the cached profile;
  - other errors are passed on unchanged.
- `AuthService.isAuthenticated` decodes base64url and treats a malformed token as expired.
- `authGuard` and `roleGuard`.
- `AttendanceService`: plain pass-throughs with no fallbacks. Every caller handles errors.
- Approvals screen: a failed or conflicting decision (the 409 from the seventh pass) shows the gateway's message and reloads the list.
