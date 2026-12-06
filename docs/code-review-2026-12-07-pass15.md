# Code review — whole codebase, fifteenth pass (2026-12-07)

**Scope:** the whole repository at `6d53f16`. This pass covered the payroll API (`core/handlers/payroll_*.go`), which no earlier pass reviewed:
- employee profiles;
- compensation history;
- the pay-component master;
- per-employee component assignments.

No dashboard screen calls it yet; it is reached at `/api/payroll`, super admins only.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Employee profiles | An edit writes the whole row back, reverting a change saved in between | ✅ Fixed |
| 2 | pre-existing | Compensation and components | Negative pay, ranges that end before they start, and rows for user ids that do not exist are all accepted | ✅ Fixed |
| 3 | nit | Employee profiles | A second profile for the same user is a 500, and a profile for a user who does not exist is accepted | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old handlers, both new tests fail on every case.
- No frontend or Python file changed.

---

## 1. A profile edit reverts a concurrent change

- **File:** [core/handlers/payroll_employees.go](../core/handlers/payroll_employees.go) (`UpdateEmployeeProfile`)
- **Problem:** the handler read the row, overlaid the fields it was sent, and wrote the whole row back with `Save`. This is the same stale-`Save` pattern fixed elsewhere in passes 7 and 8.
- **Failure scenario:** one super admin corrects an employee's bank account, or switches the employee off. Another super admin, with the old values loaded, then fixes the NIK. The NIK save puts the old account number and `is_active` back, so salary goes to the old account.
- **Fix:**
  - Only the columns the request sent are written, with a column-scoped `Updates`.
  - The response is the row as stored after the update.
- **Test:** `TestPass15EmployeeProfileEditKeepsAConcurrentChange`

## 2. Unchecked pay rows

- **Files:**
  - [core/handlers/payroll_employees.go](../core/handlers/payroll_employees.go) (`UpsertEmployeeCompensation`)
  - [core/handlers/payroll_components.go](../core/handlers/payroll_components.go) (`AssignEmployeeComponent`)
  - [core/handlers/payroll_validate.go](../core/handlers/payroll_validate.go) (new `payrollUserExists`, `validEffectiveRange`)
- **Problem:** these rows were all accepted:
  - a negative `baseSalary`, `rate` or component `amount`;
  - an `effectiveTo` before `effectiveFrom`;
  - any user id in the URL.
- **Failure scenarios:**
  - A negative amount on an earning component silently becomes a deduction, because the component's type decides the sign.
  - A range that ends before it starts is in force on no day.
  - The payroll tables have no foreign key, so a mistyped employee id stores pay for nobody, and the real employee's record shows nothing.
- **Fix:**
  - Amounts must be zero or more.
  - An end date must not be before the start.
  - The user must exist: 404 "Employee not found" if not.
- **Test:** `TestPass15PayrollRowsAreChecked`

## 3. Profile create (nit)

- **File:** [core/handlers/payroll_employees.go](../core/handlers/payroll_employees.go) (`CreateEmployeeProfile`)
- **Problem:**
  - A second profile for a user hit the unique index and came back as a 500, "Failed to create employee profile".
  - A `userId` that is not a user was stored.
- **Fix:**
  - A missing user answers 400.
  - An existing profile answers 409.
- **Tests:**
  - `TestPass15PayrollRowsAreChecked`
  - `TestPplEmployeeProfiles` now expects the 409.
  - The payroll tests now seed the users they write for.

---

## Reviewed with no finding

- `UpdatePayComponent`:
  - only the fields it is sent change;
  - the merged row is re-validated.
- `DeletePayComponent` is refused while the component is assigned to anyone.
- The payroll routes admit super admins only (`TestEmployeeProfile_requiresSuperAdmin`).
