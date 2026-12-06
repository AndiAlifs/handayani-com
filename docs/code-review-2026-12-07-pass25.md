# Code review — whole codebase, twenty-fifth pass (2026-12-07)

**Scope:** the whole repository at `839db9d`. This pass covered leave requests and the approvals they go through:
- `core/handlers/leave.go`, which no earlier pass had reviewed;
- the leave and clock-in decision handlers in `core/handlers/admin.go` (`GetAllLeaveRequests`, `UpdateLeaveStatus`, `GetPendingClockIns`, `UpdateClockInStatus`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Approvals | A manager who works at an office they manage can approve their own leave, and their own clock-in from outside the radius | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `admin.go`, the new test fails five times:
  - both approval lists show the manager their own request;
  - both decisions are accepted;
  - both requests end up approved.

---

## 1. Managers approving their own requests

- **File:** [core/handlers/admin.go](../core/handlers/admin.go) (`GetAllLeaveRequests`, `UpdateLeaveStatus`, `GetPendingClockIns`, `UpdateClockInStatus`, new `decidesOwnRequest`)
- **Problem:**
  - Leave and the attendance screens are self-service for everyone, managers included.
  - A manager account can be given an office (`office_id`, set on the Karyawan screen), for example a branch head who also works there. That office can be one they manage.
  - The approval scope was "staff of the offices you manage", and that includes the manager.
- **Failure scenario:**
  1. A branch head requests three days of leave, or clocks in from home, which puts the clock-in outside the radius and makes it pending.
  2. The request appears in their own Persetujuan (approvals) list.
  3. They approve it. Nobody else is involved, so the approval step does nothing for a manager's own requests.
- **Fix:**
  - A regular manager cannot decide their own leave or clock-in. The request is refused with 403 "Pengajuan Anda sendiri harus diputuskan oleh manajer lain." (your own request must be decided by another manager).
  - Their own requests are left out of their approval lists, so they wait for another manager of that office or for the super admin.
  - The super admin has nobody above them, so they can still decide their own requests.
- **Test:** `TestPass25ManagersCannotApproveTheirOwnRequests` covers:
  - both lists and both decisions;
  - the manager's staff, as before;
  - the super admin deciding the manager's requests and their own.

---

## Reviewed with no finding

- `CreateLeaveRequest`:
  - refuses an end date before the start date;
  - refuses a range that overlaps a pending or approved request.
- `GetTodayLeave` counts only approved leave.
- Leave and clock-in decisions are conditional on the request still being pending, and only the status column is written.

## Noted, not changed

- The leave `reason` is a `text` column with no length check. Only the employee's own request is affected; it is not a shared resource.
- The overlap check in `CreateLeaveRequest` runs before the insert, so a double submit at the same moment could store two pending requests for the same days. A manager would then see both and reject one.
