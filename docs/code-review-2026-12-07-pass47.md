# Code review — whole codebase, forty-seventh pass (2026-12-07)

**Scope:** the whole repository at `9a90b9b`. Passes 41, 44 and 46 each found a settings read that hid its error behind defaults, so this pass swept the gateway for the rest of that pattern:
- every `load…`/`get…` helper that returns settings;
- every `First`/`Find` whose error is not checked.

This covered `core/handlers/notifications.go`, `settings.go` and `office.go`, plus the `First` re-reads after a write.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Notifikasi | A failed read lists every notification as switched off, with the shipped wording | ✅ Fixed |
| 2 | pre-existing | System settings | Failed reads of the login duration and quota presets answer the shipped defaults as if they were stored | ✅ Fixed |
| 3 | pre-existing | System settings | A failed read of the signed-in user answers "only a super admin may change this" | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- No frontend file changed.
- Run against the old code, all three new tests fail:
  - the notification list answered 200 with every kind `enabled: false`;
  - the three settings reads answered `"24"` and `"8,10"`;
  - both settings updates answered 403 to a super admin.

---

## 1. Notifikasi shows everything switched off

- **File:** [core/handlers/notifications.go](../core/handlers/notifications.go) (`loadNotificationSettings`, `ListNotifications`)
- **Problem:** `loadNotificationSettings` discarded `Find`'s error. When the read failed, it merged the catalogue with nothing, so every kind came back `enabled: false` with its default template.
- **Failure scenario:**
  1. A manager opens Notifikasi during a database stutter.
  2. They see their session reminders and daily schedules switched off, and their own wording replaced by the shipped text.
  3. They may "fix" it by switching kinds back on and retyping templates. Each of those saves is real, and the retyped text replaces the stored one.
- **Fix:**
  - The helper returns the error.
  - The list answers 500 "Gagal memuat pengaturan notifikasi" (could not load the notification settings), which the screen already shows.
  - The dispatcher was not affected: it reads one kind at a time through `notificationSetting`, and a failed read there means "not enabled", which sends nothing.
- **Test:** `TestPass47NotificationListReportsAFailedRead`

## 2. Settings reads present the defaults as stored

- **File:** [core/handlers/settings.go](../core/handlers/settings.go) (`GetSessionDuration`, `GetQuotaPresetsSetting`, `GetSystemSettings`)
- **Problem:** each answered any failed read with the shipped defaults: 24 hours and "8,10".
- **Failure scenario:** on Karyawan, the login-duration box showed 24 while logins lasted the 72 hours actually stored. A super admin who then changed something else and saved the box wrote 24.
- **Fix:**
  - The defaults stand in only for a setting never saved.
  - A failed read answers 500 "Gagal memuat pengaturan" (could not load the settings). Karyawan already shows its own error for that.
- **Test:** `TestPass47SettingsReadFailureIsNotTheDefault`

## 3. A failed read is reported as a permission problem

- **File:** [core/handlers/settings.go](../core/handlers/settings.go) (`UpdateSessionDuration`, `UpdateQuotaPresets`)
- **Problem:** both read the signed-in user with the error discarded. A failed read left an empty user, `IsSuperAdmin` false, so a super admin was told "Hanya super admin yang dapat mengubah pengaturan ini" (only a super admin may change this).
- **Fix:** `answerCurrentUserReadError` (pass 38) answers both cases:
  - a failed read is a 503;
  - a deleted account is a 401, as everywhere else.

  `TestPplSessionDurationSetting` now expects that 401 for a deleted account.
- **Test:** `TestPass47SettingsUpdateUserReadFailureIsNotForbidden`

---

## Reviewed with no finding

- **Notifications:**
  - `notificationSetting`, the dispatcher's per-kind read, fails closed: a failed read means "not enabled".
  - `UpdateNotification` on a failed read tries to create the row, and the unique `notification_type` index refuses the duplicate.
- **Settings writes:**
  - `UpdateSessionDuration` and `UpdateQuotaPresets` on a failed read do the same against the unique `setting_key`. Neither can write a second row.
- **Login duration:** `GetSessionDurationHours`, used at login, falls back to 24 hours on a failed read. A login should not fail because a setting could not be read.
- **`AIChatEnabled`** fails closed (pass 46).
- **Re-reads after a write** (`admin.go`, `attendance.go`, `admin_students.go`) only refresh the response body. The write itself was checked.

## Noted, not changed

- No screen calls any quota-presets endpoint, or `GetSystemSettings`. The instructor's `GetQuotaPresets` has the same fallback to "8, 10" on a failed read. It is left as is until a screen uses it.
- `GetOfficeLocation` answers a failed read as "No office location set". No current screen calls it.
