# Code review — whole codebase, seventh pass (2026-12-07)

**Scope:** the whole repository at `9061af0`. This pass covered:
- attendance approval and clock-out;
- leave approval;
- employee accounts;
- the CRM board;
- the landing-page sign-up;
- instructor create and update.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Attendance | Approving a clock-in and clocking out each write the whole row, so one can erase the other | ✅ Fixed |
| 2 | pre-existing | Leave / attendance | Two managers deciding the same request at once: the later decision silently replaces the first | ✅ Fixed |
| 3 | pre-existing | Employees | Editing an employee writes the whole user row back, reverting columns changed meanwhile | ✅ Fixed |
| 4 | pre-existing | CRM | Phone numbers are stored as typed, so the sign-up form misses the card and greets the person again | ✅ Fixed |
| 5 | pre-existing | Sign-up | A repeat sign-up writes back the notes it read, erasing a staff note saved in between | ✅ Fixed |
| 6 | nit | CRM | Status, progress and lengths are not checked; deleting a missing card returns 204 | ✅ Fixed |
| 7 | nit | Instructors | WhatsApp, gender, transmission and vehicle lengths are not checked (a generic 500 on save) | ✅ Fixed |

Verification:
- `go build ./...`, `go vet ./...` and `go test ./...` in `core/`: all packages pass.
- All 9 new tests in `review_pass7_test.go` fail on the pre-fix code.
- No Python or frontend file changed. The approvals and CRM screens already show the server's `error` text, so the new messages reach the user.

---

## 1. Clock-in approval and clock-out erase each other

- **Files:** [core/handlers/admin.go](../core/handlers/admin.go) (`UpdateClockInStatus`), [core/handlers/attendance.go](../core/handlers/attendance.go) (`ClockOut`)
- **Problem:** both handlers read the attendance row and wrote all of it back with `Save`.
- **Failure scenarios:**
  - A manager opens a pending clock-in. The employee clocks out. The manager approves, which writes `clock_out_time = NULL` back. The clock-out and its work hours are gone, and payroll sees no hours for the day.
  - The employee's clock-out reads the row while it is still pending. A manager approves. The clock-out then writes `status = pending` back, so the approval is undone and the row reappears in the approvals list.
  - A double-tapped clock-out recorded twice. The second tap overwrote the first time.
- **Fix:**
  - The approval updates only `status`, and only while it is still `pending`.
  - The clock-out updates only its own four columns, and only while `clock_out_time IS NULL`. If the row was already closed, it gets the existing "sudah melakukan clock-out" answer.
- **Tests:**
  - `TestPass7ClockInDecisionKeepsAConcurrentClockOut`
  - `TestPass7ClockOutKeepsAConcurrentApproval`
  - `TestPass7ClockOutOnlyOnce`

## 2. Two managers deciding the same request

- **File:** [core/handlers/admin.go](../core/handlers/admin.go) (`UpdateLeaveStatus`, `UpdateClockInStatus`)
- **Problem:** the "only pending can change" check was read first and written later. Two managers deciding the same leave request or clock-in at the same moment both passed the check, and the later write replaced the first decision without either of them knowing.
- **Fix:** the write is conditional on `status = 'pending'`. When it changes nothing, the answer is 409 ("sudah diputuskan. Muat ulang halaman.").
- **Tests:**
  - `TestPass7LeaveDecisionIsOnlyMadeOnce`
  - `TestPass7ClockInDecisionIsOnlyMadeOnce`

## 3. Editing an employee reverts other columns

- **File:** [core/handlers/admin.go](../core/handlers/admin.go) (`UpdateEmployee`)
- **Problem:** the handler loaded the user, changed some fields and wrote the whole row back with `Save`. That included `whats_app`, `minimum_work_hours` and `is_super_admin`.
- **Failure scenario:** a manager saves an instructor's WhatsApp number on the instructor screen while another manager renames them on the employees screen. The rename writes the old number back, and the instructor's schedule notifications go to the old number.
- **Fix:** only the columns this request changes are written. An empty body writes nothing.
- **Test:** `TestPass7UpdateEmployeeKeepsConcurrentColumns`

## 4. CRM phone numbers are stored as typed

- **File:** [core/handlers/crm.go](../core/handlers/crm.go) (`CreateStudentCrm`, `UpdateStudentCrm`, new `cleanCrmInput`)
- **Problem:** the landing-page sign-up finds an open lead by the normalized number and its local variant (`62812…`, `0812…`). A card that staff typed as "0812-3456-7890" or "+62 812 3456 7890" matched neither.
- **Failure scenario:** a walk-in is added to CRM by hand with a formatted number. Later they fill in the website form. The form finds no open lead, so it opens a second card and sends Yani's welcome again. Their inbound WhatsApp messages also show as an unknown contact.
- **Fix:** the number is normalized as admin-created students are (`normalizeWhatsApp`).
- **Test:** `TestPass7CrmInputIsCleaned`

## 5. A repeat sign-up erases a staff note

- **File:** [core/handlers/publicleads.go](../core/handlers/publicleads.go) (`saveLeadSignup`)
- **Problem:** the sign-up read the card's notes, appended its line and wrote the result back. Staff editing the card are not covered by `leadSignupMu`, so a note they saved between the read and the write was lost.
- **Fix:** the line is appended in SQL (`notes || '\n' || line`). A blank card gets the line on its own, as before.
- **Test:** `TestPass7RepeatSignupKeepsAConcurrentStaffNote`

## 6. CRM input checks (nit)

- **File:** [core/handlers/crm.go](../core/handlers/crm.go)
- **Fix:**
  - The name is required, and the name, phone and course name are held to their column lengths (128, 32 and 128 characters). Longer values used to fail on Postgres as a bare 500.
  - The status must be `lead`, `active` or `completed`, the board's three columns. A card with any other status was shown in no column. A blank status on update keeps the card where it is.
  - The progress must be between 0 and 100.
  - Deleting a card that doesn't exist answers 404.
- **Tests:**
  - `TestPass7CrmInputIsCleaned`
  - `TestStuStudentsCrmCRUD` now uses the valid `active` status.

## 7. Instructor field lengths (nit)

- **File:** [core/handlers/instructors.go](../core/handlers/instructors.go) (`validateInstructorInput`)
- **Fix:** each field gets a 400 that names the problem when it is longer than its column:
  - WhatsApp: 24 characters
  - gender and transmission: 16 characters
  - vehicle: 64 characters
- **Test:** `TestPass7InstructorFieldLengths`

---

## Reviewed with no finding

- Instructor deletion: refused when the instructor has active students or any teaching history. The cleanup also covers the employee endpoint.
- Instructor schedule: unknown cells are dropped, and the public read masks every booked slot.
- Employee create: only a super admin can create a manager, and the office is scoped to the acting manager.
- Leave request create: rejects overlapping requests and checks the date order.
- The public sign-up: the honeypot, the per-IP budget, the course name looked up rather than taken from the client, and a lookup error that writes nothing.
