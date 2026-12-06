# Code review — whole codebase, thirty-fifth pass (2026-12-07)

**Scope:** the whole repository at `99312cf`. This pass covered two attendance screens no earlier pass had reviewed:
- Riwayat Absensi (`frontend/src/app/dashboard/riwayat-absensi/`), an employee's own history;
- Kehadiran Tim (`frontend/src/app/dashboard/kehadiran-tim/`), a manager's board of the day.

It also covered the gateway behind them: `GetMyAttendanceHistory`, `GetDailyAttendanceDashboard`, and the lateness rule in `ClockIn`.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Team board | A clock-in outside every office radius is counted and shown as "Tepat waktu" (on time), though its lateness is never judged | ✅ Fixed |
| 2 | pre-existing | Own history | The history shows every record as attendance: a rejected or pending clock-in reads "Tepat waktu" (on time), as does one outside every radius | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1238 tests.
- Run against the old handler and screens:
  - the new Go test fails: the outside-radius clock-in came back `present_ontime`;
  - five of the changed or new specs fail.

---

## 1. Outside every radius counts as on time

- **Files:**
  - [core/handlers/admin.go](../core/handlers/admin.go) (`GetDailyAttendanceDashboard`)
  - [kehadiran-tim.component.html](../frontend/src/app/dashboard/kehadiran-tim/kehadiran-tim.component.html) and `.ts`
- **Problem:**
  - `ClockIn` records a clock-in outside every office radius with no office and judges lateness only inside a radius (`isWithinRadius && …`). Such a record is always `is_late = false`.
  - The board read `is_late` alone, so it counted the record in "Tepat Waktu" (on time) and showed it on time.
- **Failure scenario:**
  1. An employee clocks in from home at 11:00 for an 08:00 office.
  2. The manager's board shows them "Tepat waktu" (on time), and the summary tile counts them with the punctual.
- **Fix:**
  - An employee's clock-in with no office is a new state, `present_outside`. It is counted in a new summary key of the same name, and shown as "Di luar radius" (outside the radius) with its own tile.
  - Instructors are unchanged: they clock in with no office by design.
  - The summary keeps its existing keys. An older body without the new key shows the tile as 0.
- **Tests:**
  - `TestPass35OutsideRadiusIsNotOnTime`
  - Spec `shows a clock-in outside every radius as such, with its own tile`
  - `TestPplDailyAttendanceDashboard` now gives its in-radius clock-ins their office, as `ClockIn` would.

## 2. The history does not say what a record is

- **Files:**
  - [riwayat-absensi.component.html](../frontend/src/app/dashboard/riwayat-absensi/riwayat-absensi.component.html)
  - [riwayat-absensi.component.ts](../frontend/src/app/dashboard/riwayat-absensi/riwayat-absensi.component.ts)
- **Problem:**
  - `GetMyAttendanceHistory` returns every record with its `status`, but the screen never showed it.
  - A clock-in a manager rejected on the approvals screen read "Tepat waktu" (on time), like any other. So did one still pending.
  - A clock-in outside every radius also read "Tepat waktu" (on time) for the reason in finding 1.
- **Fix:** the lateness cell now shows:
  - "Ditolak" (rejected) for a rejected record;
  - "Menunggu persetujuan" (awaiting approval) for a pending one;
  - "—" for a record with no office;
  - lateness only for a judged record.
- **Also:** "Lihat Peta" (view map) opens Maps with `noopener`.
- **Spec:** `loads the first page and shows each record`, now covering all five cases.

---

## Reviewed with no finding

- **History:**
  - the gateway clamps the page size and offset (`historyPage`);
  - the screen's pager never runs past the last page.
- **Board:**
  - approved leave takes precedence over attendance, and pending or rejected leave does not;
  - the work-hours verdict uses the manager's minimum, falling back to 8 hours.

## Noted, not changed

- A super admin's board lists every user, including other super admins and managers who never clock in, so they always appear as "Belum absen" (not clocked in yet).
- Today's board does not exclude rejected clock-ins. Rejections only apply to old pending records from before automatic approval, so none are from today.
