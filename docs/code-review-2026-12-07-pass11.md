# Code review — whole codebase, eleventh pass (2026-12-07)

**Scope:** the whole repository at `f022df9`. This pass covered:
- student administration in the gateway (`core/handlers/admin_students.go`: create, update, quota adjust, archive, reassign, session history);
- the student login lookup and the quota-unit rules it depends on;
- the manager's student screen (`frontend/src/app/dashboard/murid/`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Students | Any text is accepted as a student's WhatsApp number, which locks the student out of their page | ✅ Fixed |
| 2 | pre-existing | Students | A course id that does not exist is stored on create or update | ✅ Fixed |
| 3 | nit | Student screen | A student list that fails to load shows "Belum ada murid" | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1223 tests.
- Run against the old handlers, both new Go tests fail.
- The new frontend spec reads the new `studentsError` field, so it does not compile against the old component. Its text check also contradicts the old screen, which showed "Belum ada murid".
- Not checked in a browser.
- No Python file changed.

---

## 1. A student's number is not checked

- **File:** [core/handlers/admin_students.go](../core/handlers/admin_students.go) (`AdminCreateStudent`, `AdminUpdateStudent`, new `studentPhone`)
- **Problem:** any non-empty string was accepted and normalized. For example, "-" or "abc" became `62`, and "0812" became `62812`.
- **Failure scenario:** the number is how a student signs in at `/murid`. That lookup needs at least 8 digits, and the last four digits unlock `/s/<token>`. With a typo in the number:
  - the student could never sign in;
  - their welcome WhatsApp went to an undeliverable chat id, and only the log recorded the failure.

  The landing sign-up form already refuses such numbers.
- **Fix:**
  - Create checks the normalized number against the landing form's Indonesian mobile rule (`leadPhonePattern`).
  - Update checks it only when the number changes, so a student saved before this rule can still have other fields edited.
- **Test:** `TestPass11StudentWhatsAppMustBeAPhoneNumber`. The fixtures in `cov_students_admin_test.go` now use real-length numbers.

## 2. A missing course is stored

- **File:** the same file (`AdminCreateStudent`, `AdminUpdateStudent`, new `respondIfCourseMissing`)
- **Problem:** `students.course_id` is a soft reference with no database constraint, and neither handler checked that the course existed.
- **Failure scenario:** a manager has the form open while another manager deletes the course. The student is then stored against a course that does not exist. The student gets no curriculum or pre-read, and the quota unit falls back to hours, even for a meetings course.
- **Fix:**
  - A course id that changes must exist; otherwise the handler answers 400 "Kursus tidak ditemukan" (course not found).
  - On create, 0 is now stored as "no course", the same as on update.
- **Test:** `TestPass11StudentCourseMustExist`

## 3. A failed student list looks empty (nit)

- **File:** [frontend/src/app/dashboard/murid/murid.component.ts](../frontend/src/app/dashboard/murid/murid.component.ts) (`loadStudents`)
- **Problem:** the error handler only stopped the spinner. The table then said "Belum ada murid. Klik "Tambah Murid" untuk membuat." (no students yet, click Add Student), and a manager could start entering students again.
- **Fix:** a separate `studentsError` notice shows the gateway's error or a default message, and the empty-roster row is hidden while it shows. A later successful load clears it.
- **Spec:** `says the student list failed instead of showing an empty roster`

---

## Reviewed with no finding

- Every profile, quota, archive and reassign write is column-scoped, from the earlier passes.
- Moving a student to another instructor re-reads under both instructors' locks and refuses while a session is open.
- Changing an active student's course to a different quota unit is refused.
- A meetings quota with less than one meeting left deducts only what remains (`DeductionFor`), so a fractional balance cannot go negative.
- Student login handles one number shared by two students with a chooser, and sets no unlock cookie in that case.
