# Code review — whole codebase, twenty-sixth pass (2026-12-07)

**Scope:** the whole repository at `241160d`. This pass covered three files no earlier pass had reviewed:
- the QR scan lookup (`core/handlers/scan.go`);
- the booking clash rules (`core/handlers/lessonclash.go`, and `lessonsOverlap` in `quotarules.go`);
- the instructor's own lesson edit (`UpdateLearningPlan` in `core/handlers/instructor.go`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Instructor lesson edit | Any `material_id` is stored, even another course's, a retired one, or one that does not exist. `material_note` has no length check. | ✅ Fixed |

Pass 21 noted the first half of this ("accepts any `material_id`") without changing it. This pass fixes it.

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old handler, the new test fails: the three foreign materials are each accepted and stored.

---

## 1. A lesson's planned material is not checked

- **File:** [core/handlers/instructor.go](../core/handlers/instructor.go) (`UpdateLearningPlan`)
- **Problem:**
  - `material_id` was written as sent.
  - The material decides what the student is told and what the lesson records:
    - `notify.go` puts its title in the student's lesson reminder;
    - `StartStudentSession` copies it onto the session the lesson opens.
  - `scan.go` and the student page look it up in the student's own curriculum. A foreign id therefore showed one material to the student in WhatsApp and none on their page.
  - `material_note` is `varchar(500)`. A longer note failed on Postgres as a bare 500.
  - There was no way to clear a material once set.
- **Failure scenario:**
  1. An instructor's client sends a material id from the wrong course, for example a sewing course's "Pola" (pattern) for a driving student.
  2. The student's reminder says the lesson covers "Pola".
  3. The session the lesson opens records it.
- **Fix:**
  - The id must be one of the student's own course's active materials, otherwise the request is refused with 400 "Materi tidak termasuk kurikulum kursus murid ini" (the material is not part of this student's course curriculum).
  - `0` clears the material.
  - The note is trimmed and limited to 500 characters.
- **Tests:**
  - `TestPass26LessonMaterialMustBeTheStudentsOwn` covers another course's material, a retired material, a missing one, the student's own, clearing, and the note limit.
  - The existing `TestStuInstructorUpdateLearningPlan` now plans a material from the student's real curriculum.

---

## Reviewed with no finding

- `ResolveScan`:
  - creates nothing;
  - its blockers match the rules for opening a session;
  - it picks the material as `StartStudentSession` will (the plan's choice, then the curriculum position, then the note).
- Clash rules:
  - the student's own lessons are reported before the instructor's;
  - cancelled lessons free their slot;
  - a moved student's lessons are checked against the new instructor's calendar under both instructors' locks, taken in id order.
- Every admin booking path parses lesson times as `15:04` before they reach `lessonsOverlap`, which treats an unparseable time as no overlap.

## Noted, not changed

- `AttendanceService.insUpdateLearningPlan` sends `scheduled_date`, `start_time` and `end_time`, which the gateway ignores, and nothing calls it. It is dead code, like the three methods pass 21 listed.
- No screen sets a lesson's material yet. This handler is the only way in, so the fix matters to API clients and to the screen that will use it.
