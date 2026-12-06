# Code review — whole codebase, twenty-first pass (2026-12-07)

**Scope:** the whole repository at `3f59332`. This pass covered:
- the instructor's own schedule API (`GetLearningPlans`, `UpdateLearningPlan`);
- the instructor admin handlers (`core/handlers/instructors.go`) and their screen (`frontend/src/app/dashboard/instruktur/`);
- the knowledge-sync document's instructor section (`backend/app/routers/rag.py`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Instructor schedule screen | Saving the weekly grid writes back every slot as the list loaded it, wiping a booking another manager made meanwhile | ✅ Fixed |

Verification:
- Frontend: `ng test` (headless Chrome) passes 1226 tests.
- Run against the old component, the two new or changed specs fail.
- Not checked in a browser: the screen needs a signed-in manager against a running gateway and Postgres, which this machine does not have.
- No Go or Python file changed. `UpdateInstructorSchedule` already writes only the slots it is sent.

---

## 1. Saving the grid undoes other managers' bookings

- **File:** [frontend/src/app/dashboard/instruktur/instruktur.component.ts](../frontend/src/app/dashboard/instruktur/instruktur.component.ts) (`openScheduleModal`, `saveSchedule`)
- **Problem:**
  - A slot's status is "Tersedia" (free), "Libur" (day off), or the name of the student booked into it.
  - `saveSchedule` sent the whole 7 × N grid copied from the list when the modal opened.
  - The gateway upserts every slot it receives.
- **Failure scenario:**
  1. Two managers have the Instruktur screen open.
  2. Manager A books Budi into Senin 08:00.
  3. Manager B, still showing that slot as free, changes Selasa 10:00 and saves.
  4. Senin 08:00 goes back to "Tersedia". Budi's booking is gone, and the public schedule offers the slot to someone else.
- **Fix:**
  - The grid remembers each slot's status when it opens, and only slots whose status changed are sent.
  - Saving with no edits sends nothing and closes the grid.
  - The server's answer still replaces the local copy afterwards.
- **Specs:**
  - `saveSchedule sends only the edited slots…`
  - `saving a grid with no edits sends nothing and closes it`
  - The failed-save spec now edits a cell first.

---

## Reviewed with no finding

- `UpdateLearningPlan` (instructor):
  - only the columns sent are written;
  - the update is conditional on the lesson still being this instructor's;
  - a cancel applies only while the lesson is still planned.
- `GetStudents` and `GetStudentSessions` are scoped to the calling instructor.
- The public knowledge-sync document's instructor section carries only names and offices, and leaves out instructors a manager has hidden.

## Noted, not changed

- `UpdateLearningPlan` accepts any `material_id`, including one from another course. No screen sends it, so this is reachable only through the API. Material files stay protected, because `PublicStudentMaterialFile` checks the course, but the plan and its reminder would show another course's title.
- `AttendanceService` has `insCreateLearningPlan`, `insDeleteLearningPlan` and `insBulkCreateLearningPlans`. The gateway has no matching routes and nothing calls them, so they are dead code.
