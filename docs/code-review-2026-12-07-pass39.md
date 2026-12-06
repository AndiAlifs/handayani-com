# Code review — whole codebase, thirty-ninth pass (2026-12-07)

**Scope:** the whole repository at `3f036e9`. This pass covered:
- the Karyawan (employees) screen (`frontend/src/app/dashboard/karyawan/`), which no earlier pass had reviewed;
- its gateway handlers: `CreateEmployee`, `UpdateEmployee` and `DeleteEmployee` in `core/handlers/admin.go`, and the instructor delete they hand over to (`deleteInstructorAccount`);
- the payroll master data those deletes leave behind.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Account delete | Deleting an employee or instructor leaves their payroll profile (bank account, NPWP, BPJS numbers), compensation and components behind, still listed as active | ✅ Fixed |
| 2 | pre-existing | Account delete | `DeleteEmployee` ignores the commit's error, so a failed commit is reported as "deleted" | ✅ Fixed |
| 3 | pre-existing | Account save | A full name over 255 characters fails as a bare "Failed to create employee"; an API call can store a username with spaces around it | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: the Karyawan specs pass (64).
- Run against the old `admin.go` and `instructors.go`, all three new tests fail:
  - the payroll rows were left behind on both delete paths;
  - a failing payroll step did not stop the delete;
  - the 256-character name was accepted.

---

## 1. Payroll data outlives the account

- **Files:**
  - [core/handlers/payroll_cleanup.go](../core/handlers/payroll_cleanup.go) (new: `deletePayrollRows`)
  - [core/handlers/admin.go](../core/handlers/admin.go) (`DeleteEmployee`)
  - [core/handlers/instructors.go](../core/handlers/instructors.go) (`deleteInstructorAccount`)
- **Problem:**
  - `employee_profiles`, `employee_compensations` and `employee_components` carry no foreign key to `users`, by design (see `models/payroll.go`).
  - Neither delete path removed them. The deleted person's bank account, NPWP (tax ID) and BPJS (social insurance) numbers stayed in the database.
  - `GET /api/payroll/employees` went on listing the profile, `isActive: true`, for a user who no longer exists. Anything that pays from that list would pay them.
- **Fix:**
  - `deletePayrollRows` clears all three tables for the user.
  - It runs inside both delete transactions, before the user row, so the account and its payroll go together or not at all.
  - A failure answers "Failed to delete employee payroll data" and leaves the account in place.
- **Tests:**
  - `TestPass39DeletingAnAccountDeletesItsPayroll` (employee and instructor)
  - `TestPass39PayrollDeleteFailureKeepsTheAccount`

## 2. A failed commit reads as a delete

- **File:** [core/handlers/admin.go](../core/handlers/admin.go) (`DeleteEmployee`)
- **Problem:** the transaction was `Begin` … `tx.Commit()` with the commit's error discarded. A commit that failed answered 200 "Employee deleted successfully", and the screen dropped the row until the next reload brought it back.
- **Fix:**
  - The delete runs through `database.DB.Transaction`, which returns the commit's error.
  - Each step keeps its own error message, which `TestPplDeleteEmployeeFailures` checks.
- **Test:** not separately tested. sqlite gives no way to make a commit fail. The existing per-step failure tests cover the new structure.

## 3. Names are not cleaned or bounded

- **Files:**
  - [core/handlers/employee_input.go](../core/handlers/employee_input.go) (new: `cleanEmployeeNames`)
  - [core/handlers/admin.go](../core/handlers/admin.go) (`CreateEmployee`, `UpdateEmployee`)
  - [karyawan.component.html](../frontend/src/app/dashboard/karyawan/karyawan.component.html)
- **Problem:**
  - `users.full_name` is `varchar(255)`, unchecked. A longer name failed on Postgres as "Failed to create employee" or "Failed to update employee". This is the same class of bug as passes 24, 33 and 37.
  - The screen trims the username and full name before sending them; the gateway did not. A direct API call could create `"  budi "`, which cannot sign in as `budi`, or a username of only spaces.
- **Fix:**
  - Both handlers trim the two fields and refuse a full name over 255 characters.
  - Create refuses a blank username. On update, blank still means unchanged.
  - The input has `maxlength="255"`.
- **Test:** `TestPass39EmployeeNamesAreTrimmedAndBounded`

---

## Reviewed with no finding

- **Role grants:** only a super admin may create a manager or change anyone's role. Demoting a super admin clears the flag.
- **Scoping:** a regular manager acts only on staff of their own offices, and never on another manager's account. Editing themselves is allowed and cannot widen anything.
- **Deleting:** managers cannot be deleted here. Instructors go through `deleteInstructorAccount`'s checks for students and teaching history.
- **Password resets** are held to the create minimum (6).
- **The screen:**
  - one save at a time;
  - the role select offers only what the gateway will accept;
  - the update payload sends a role or office only when it changed.

## Noted, not changed

- The username check before create is check-then-insert. Two simultaneous creates of one name meet the unique index, and the second answers a 500 rather than a 409.
- `UpdateEmployee` and `CreateEmployee` ignore an error counting the manager's offices. It reads as "not your office", a 403 for a failed read.
