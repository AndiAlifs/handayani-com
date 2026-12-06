# Code review — whole codebase, fourth pass (2026-12-07)

**Scope:** the whole repository at `6f3c7e4`, after the third review's fixes. This pass focused on lesson sessions (instructor and student-page starts), learning-plan edits, settings, payroll components and student administration. There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Sessions | A substitute can open a second session for a student already in one, and the lesson is deducted twice | ✅ Fixed |
| 2 | pre-existing | Sessions | Starting a session marks every lesson planned for that day as taught | ✅ Fixed |
| 3 | pre-existing | Lessons, settings | An instructor's material edit and a manager's minimum-hours save write the whole row back, which undoes changes made at the same time | ✅ Fixed |
| 4 | pre-existing | Payroll | A partial pay-component update blanks the code, name and type | ✅ Fixed |
| 5 | nit | Lessons | An instructor can cancel a lesson that was already taught | ✅ Fixed |
| 6 | nit | Settings | Quota presets are saved without checking that they are numbers | ✅ Fixed |
| 7 | nit | Students | A student edit that leaves out `meeting_point` erases it | ✅ Fixed |
| 8 | nit | Lessons | Bulk booking accepts a start date in the past | ✅ Fixed |

Verification after the fixes:
- `go build ./...`, `go vet ./...` and `go test ./...` in `core/`: all packages pass.
- `python -m pytest backend/tests`: 214 passed.
- Every new or changed test was also run against the pre-fix handlers, and each one failed there.
- No frontend file changed, so the Angular suite was not re-run.

---

## 1. A second session for a student who is already in one

- **File:** [core/handlers/instructor.go](../core/handlers/instructor.go) (`StartStudentSession`, new `adoptStudentOpenedSession`)
- **Problem:** the start was refused only when the *calling instructor* had an open session. The unique index `uniq_open_session_per_instructor` is per instructor too, so nothing stopped a second open session for the same *student*.
- **Failure scenario:** at 09:00 the student taps *Mulai sesi* on their own page, which files the session under instructor A. Substitute B arrives, scans the QR code and confirms, and gets a second open session with the same meeting number. B closes it at 11:00 and 2 hours are deducted. The student's own session is still open, and whoever closes it later deducts again from 09:00.
- **Fix:** before opening anything, the start looks for an open session for the student.
  - If the student opened it from their page, the scanning instructor takes it over. Its `instructor_id` changes through a conditional update (`WHERE id = ? AND check_out_time IS NULL AND source = 'student'`), and the response is 200 with that session. The SPA already treats `data` as the active session, so no frontend change was needed.
  - If an instructor opened it, the start is refused with 409.
  - The review suggested refusing in both cases. Taking over the student-opened session was chosen instead, because the SPA has no separate claim button a substitute could be sent to.
- **Tests:**
  - `TestStuStartStudentSessionAdoptsAStudentOpenedSession`
  - `TestStuStartStudentSessionRefusesAColleaguesOpenSession`

## 2. Starting a session completes every lesson planned that day

- **Files:**
  - [core/handlers/instructor.go](../core/handlers/instructor.go) (`StartStudentSession`, new `completeTodaysLesson`)
  - [core/handlers/publicstudentportal.go](../core/handlers/publicstudentportal.go) (`PublicStudentStartSession`)
- **Problem:** both starts set `status = 'completed'` on *every* planned lesson dated today. `applyPlannedMaterial` uses only the earliest one.
- **Failure scenario:** a student has lessons at 08:00 and 15:00. When the 08:00 session starts, the 15:00 lesson is marked completed too. As a result:
  - its reminder never goes out;
  - its quota reservation is released;
  - the 15:00 session finds no planned material.
- **Fix:** `completeTodaysLesson` completes only the earliest planned lesson of the day, with a `status = 'planned'` guard. Both starts call it.
- **Test:** `TestStuStartStudentSessionCompletesOnlyTheEarliestLesson`

## 3. Full-row saves undo concurrent changes

- **Files:**
  - [core/handlers/instructor.go](../core/handlers/instructor.go) (`UpdateLearningPlan`)
  - [core/handlers/settings.go](../core/handlers/settings.go) (`UpdateMinimumWorkHours`)
- **Problem:** both handlers read a row and wrote all of it back with `Save`. This is the same kind of bug the earlier passes fixed in other handlers.
- **Failure scenario:**
  - A manager reassigns a student to instructor C, which moves next week's lesson to C. Instructor A's material edit was read before the move and saves after it, writing `instructor_id = A` back.
  - A manager saves their minimum hours right after a super admin reset their password, and the old hash is written back.
- **Fix:**
  - `UpdateLearningPlan` writes only `status`, `material_id` and `material_note`, each only when sent, filtered by `id` and `instructor_id`. If no row is updated, it returns 409.
  - `UpdateMinimumWorkHours` writes only `minimum_work_hours`.
- **Tests:**
  - `TestStuInstructorUpdateLearningPlanKeepsAConcurrentReschedule`
  - `TestStuInstructorUpdateLearningPlanCancelRace`
  - a new concurrent-change case in `TestPplMinimumWorkHours`

## 4. A partial pay-component update blanks the other fields

- **File:** [core/handlers/payroll_components.go](../core/handlers/payroll_components.go) (`UpdatePayComponent`)
- **Problem:** the handler always included all six editable columns in the update (`Select`), so every field the body left out was written as an empty or zero value. An empty `componentType` or `defaultCalc` also skipped validation, and an unknown id got 200.
- **Failure scenario:** `PUT /api/payroll/components/3 {"taxable":false}` saves the component with an empty code, name and type, so payroll can no longer tell whether it is an earning or a deduction.
- **Fix:**
  - The body is now a struct of pointers, so a `false` that was sent can be told apart from a field that was left out.
  - The handler loads the current row and returns 404 if it is missing.
  - It merges in only the fields that were sent and checks the merged row with the same rules as a create.
  - It writes only the columns that were sent.
- **Test:** new cases in `TestPplPayComponents` (partial update, empty code, unknown id).

## 5. A taught lesson can be cancelled (nit)

- **File:** [core/handlers/instructor.go](../core/handlers/instructor.go) (`UpdateLearningPlan`)
- **Fix:** only a lesson that is still `planned` can be cancelled. Any other status gets 409. The write also checks the status (`status = 'planned'`), so a lesson completed between the read and the write is not cancelled either.
- **Tests:**
  - `TestStuInstructorUpdateLearningPlanRefusesCancellingATaughtLesson`
  - `TestStuInstructorUpdateLearningPlanCancelRace`

## 6. Quota presets are not validated (nit)

- **File:** [core/handlers/settings.go](../core/handlers/settings.go) (`UpdateQuotaPresets`, new `normalizeQuotaPresets`)
- **Fix:**
  - The list must be comma-separated numbers greater than 0 and at most 1000.
  - It is stored in a canonical form, so `" 12, 16 ,20.0"` is saved as `12,16,20`.
  - `8;10`, `abc`, an empty item, `0`, negative numbers and `NaN` get 400.
- **Test:** new cases in `TestPplQuotaPresetsAndSystemSettings`.

## 7. A student edit erases the meeting point (nit)

- **File:** [core/handlers/admin_students.go](../core/handlers/admin_students.go) (`AdminUpdateStudent`)
- **Fix:** `meeting_point` is now a pointer and is written only when sent. An empty string still clears it. The dashboard form always sends the field, so its behaviour is unchanged.
- **Test:** `TestStuAdminUpdateStudentProfile`. Its old "meeting_point is always replaced" check now asserts the field is kept, plus a new check that an empty string clears it.

## 8. Bulk booking accepts past dates (nit)

- **File:** [core/handlers/admin_students.go](../core/handlers/admin_students.go) (`AdminBulkCreateLearningPlan`)
- **Fix:** a `from_date` before today gets 400. Today is still allowed.
- **Test:** a new case in `TestStuAdminBulkCreateLearningPlanValidation`.
