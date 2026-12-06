# Code review — whole codebase, thirteenth pass (2026-12-07)

**Scope:** the whole repository at `8b90bae`. This pass covered the student's public page and its write surface:
- `core/handlers/publicstudent.go`: the page, unlock, login, QR, and the attempt limiters;
- `core/handlers/publicstudentportal.go`: student-opened sessions, feedback, and pre-read files;
- the instructor-side session open (`StartStudentSession`) the student path mirrors.

There was no branch diff, so the finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Student sessions | Two open sessions for one student, and decisions made on a stale student read | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old handlers, all three new tests fail.
- The double-open race itself needs two Postgres connections, so no test reproduces it here. On sqlite, the new tests cover the part that is visible: a change committed after the handler's first read is now honoured.
- No frontend or Python file changed.

---

## 1. One student, two open sessions

- **Files:**
  - [core/handlers/publicstudentportal.go](../core/handlers/publicstudentportal.go) (`PublicStudentStartSession`, new `withStudentLock`, `applyPlannedMaterial`)
  - [core/handlers/instructor.go](../core/handlers/instructor.go) (`StartStudentSession`)
- **Problem:**
  - Both paths checked for an open session with a plain read, then inserted.
  - The only unique index on `student_sessions` is per instructor: `uniq_open_session_per_instructor`.
  - `moveStudentTx`'s comment says a session open "must lock the same row" as its `FOR UPDATE` read. Neither open path did.
- **Failure scenarios:**
  - A student taps "Mulai sesi" while a substitute scans their QR. Both requests find nothing open, and both insert, one under each instructor. Both sessions are later closed, so the lesson is deducted twice. This is the double deduction the earlier student-open check was added to stop.
  - The student-opened session used the student as read when the page request arrived. An archive committed meanwhile was ignored, so a session opened for an archived student. A reassignment committed meanwhile was also ignored, so the session went to the old instructor.
  - On the instructor side, a student moved to another instructor after the scan was opened without the substitute confirmation.
- **Fix:**
  - New `withStudentLock`: a transaction that takes `FOR UPDATE` on the student row (on Postgres) and re-reads the student under the lock.
  - Both open paths make every decision inside it, on that fresh read:
    - the substitute confirmation;
    - active and quota;
    - the instructor's and the student's open sessions;
    - the meeting number;
    - the planned material;
    - the insert.
  - Adopting a student-opened session still runs after the lock, because it is its own conditional update.
  - `applyPlannedMaterial` and the curriculum read now take the transaction.
- **Tests:**
  - `TestPass13StudentOpenedSessionHonoursAnArchiveMadeMeanwhile`
  - `TestPass13StudentOpenedSessionGoesToTheCurrentInstructor`
  - `TestPass13InstructorStartAsksForConfirmationAfterAMoveMeanwhile`

A partial unique index on open sessions per student would make the rule absolute, but it is not added here, for two reasons:
- `handlers/dupkey.go` assumes `student_sessions` has a single unique index.
- A production database that already holds such a duplicate would fail the migration at startup.

---

## Reviewed with no finding

- Every miss returns the same 404, so a bad token cannot be told apart from an archived student.
- Unlock:
  - limited to 5 attempts per token per hour, before any lookup;
  - the HMAC cookie is scoped to one token's path and compared in constant time.
- Login:
  - only failures count toward the 20 per 15 minutes per IP limit;
  - a number shared by several students gets a chooser and no cookie.
- Feedback:
  - the session is scoped to the token's student;
  - a rating can be submitted only once, enforced by the unique index plus `RowsAffected`;
  - the body size is limited.
- Pre-read files must belong to the student's own course and be active, and every miss returns the same 404.
