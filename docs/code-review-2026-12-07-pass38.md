# Code review — whole codebase, thirty-eighth pass (2026-12-07)

**Scope:** the whole repository at `cb92c10`. This pass covered:
- the Laporan Absensi (attendance report) screen (`frontend/src/app/dashboard/laporan-absensi/`), which no earlier pass had reviewed;
- the gateway reads behind it: `GetAllRecords` and the minimum-work-hours setting;
- the pattern those reads share with the other manager handlers in `core/handlers/admin.go`, `attendance.go`, `instructors.go` and `settings.go`.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Session handling | A failed read of the signed-in user's own row is answered 401, which the SPA treats as signed out, so a database stutter logs people out, mid-clock-in included (14 handlers) | ✅ Fixed |
| 2 | pre-existing | Manager lists | A failed read of a manager's offices or their staff is ignored and answered as an empty list: the report, approval queues, employee list and team board show "nothing here" (8 reads, 5 handlers) | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `admin.go`, `attendance.go`, `instructors.go` and `settings.go`, every case of the new tests fails:
  - all eight handlers answered 401 for a failed read;
  - all five lists answered an empty 200.

---

## 1. A failed read signs the user out

- **Files:**
  - [core/handlers/currentuser.go](../core/handlers/currentuser.go) (new: `answerCurrentUserReadError`)
  - [core/handlers/admin.go](../core/handlers/admin.go) (ten handlers)
  - [core/handlers/attendance.go](../core/handlers/attendance.go) (`ClockIn`)
  - [core/handlers/instructors.go](../core/handlers/instructors.go)
  - [core/handlers/settings.go](../core/handlers/settings.go) (`GetMinimumWorkHours`, `UpdateMinimumWorkHours`)
- **Problem:**
  - `AuthMiddleware` trusts the token alone. Each of these handlers then reads the signed-in user's row, and answered **any** error 401 "Manager tidak ditemukan" (manager not found) or "User tidak ditemukan" (user not found).
  - `authInterceptor` treats every 401 as a dead session. It deletes the token and the cached profile and opens `/login`.
- **Failure scenario:**
  1. The database restarts for a few seconds at 07:58.
  2. An employee pressing "Absen Masuk" (clock in) is thrown out to the login page and has to sign in again before they can clock in, now late.
  3. A manager with the attendance report open is signed out too.
- **Fix:**
  - Only `gorm.ErrRecordNotFound` is 401, since the account really is gone.
  - A failed read is logged and answered 503 "Data tidak dapat dimuat saat ini…" (the data cannot be loaded right now). The session is left alone, and the screen shows its error.
- **Tests:**
  - `TestPass38FailedReadOfTheSignedInUserDoesNotSignThemOut`, across eight handlers including `ClockIn`
  - `TestPass38MissingSignedInUserIsStillUnauthorized`

## 2. A failed scope read looks like an empty list

- **File:** [core/handlers/admin.go](../core/handlers/admin.go):
  - `GetAllRecords`
  - `GetAllLeaveRequests`
  - `GetAllEmployees`
  - `GetDailyAttendanceDashboard`
  - `GetPendingClockIns`
- **Problem:**
  - A regular manager's lists are scoped in two reads: `Pluck("office_id")` from `manager_offices`, then `Pluck("id")` of the users in those offices. Neither read's error was checked.
  - A failed read left the slice empty, which takes the "no offices assigned" or "no staff" branch: 200 with an empty list.
- **Failure scenario:**
  1. A manager opens Laporan Absensi (the attendance report) for month-end payroll while the database stutters.
  2. The report says there were no clock-ins this month, and the export button has nothing to export.
  3. The approvals screen likewise reads "nothing pending", so the manager concludes the queue is clear.
- **Fix:** every one of those reads checks its error and answers 500 "Gagal memuat data kantor Anda. Coba lagi." (could not load your offices' data, try again). The screens show the gateway's message, except Kehadiran Tim (the team board), which shows its own "Gagal memuat data absensi harian" (could not load today's attendance).
- **Test:** `TestPass38FailedScopeReadIsNotAnEmptyList` (the offices read in five handlers, and the staff read in three).

---

## Reviewed with no finding

- **Laporan Absensi:**
  - day keys are built from local dates, never `new Date('YYYY-MM-DD')`;
  - "on time" is claimed only for clock-ins whose punctuality the gateway judged (a validating office);
  - the summary's on-time percentage leaves the unjudged rows out;
  - the CSV export carries a BOM, quotes every cell, and neutralises a leading `= + - @` in typed text;
  - the minimum-hours input mirrors the gateway's 1–24 binding, and the table waits for both reads before judging rows.
- **`UpdateMinimumWorkHours`** binds a float, so 7.5 hours is accepted, as the screen allows.

## Noted, not changed

- Several error texts in `admin.go` are English ("Failed to fetch records") on an Indonesian screen that shows the gateway's message as-is.
- `/admin/records` returns a manager's whole history in one response, and the report filters it in the browser. It will grow with every month of clock-ins.
- The report keys days and times in the browser's zone. A manager away from WITA, in WIB for example, sees and exports clock-in times an hour off.
