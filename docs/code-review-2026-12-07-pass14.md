# Code review — whole codebase, fourteenth pass (2026-12-07)

**Scope:** the whole repository at `571d926`. This pass covered:
- closing a student session (`EndStudentSession`): the claim path, custom times, the quota deduction and auto-archive;
- the instructor's session screen (`frontend/src/app/dashboard/sesi-murid/`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Instructor session screen | "Selesai" closes whatever session is open now, not the one on screen | ✅ Fixed |
| 2 | nit | Instructor session screen | A failed check for an open session is silent, so the screen looks idle while a lesson is open | ✅ Fixed |

Verification:
- Frontend: `ng test` (headless Chrome) passes 1225 tests.
- Run against the old component, four specs fail: the three new or changed ones, plus the load spec that had pinned the silent failure.
- Not checked in a browser: the screen needs a signed-in instructor against a running gateway and Postgres, which this machine does not have.
- No Go or Python file changed. The gateway already scopes the close to `session_id` when one is sent.

---

## 1. "Selesai" can close another student's lesson

- **File:** [frontend/src/app/dashboard/sesi-murid/sesi-murid.component.ts](../frontend/src/app/dashboard/sesi-murid/sesi-murid.component.ts) (`endSession`)
- **Problem:** the screen posted only `{ notes }`. With no id, `EndStudentSession` closes the instructor's newest open session, whatever it is.
- **Failure scenario:**
  - The instructor has the screen open on two devices, or a manager force-closed the lesson and the instructor has since opened another one elsewhere.
  - Pressing "Selesai" on the stale screen closed the other student's lesson. That student's quota was charged up to now, and this lesson's notes were written onto it.
- **Fix:**
  - The request carries the `session_id` of the session on screen.
  - If that session is no longer open, the gateway answers 404. The screen shows the error and re-reads the session that really is open, or goes idle if there is none.
- **Specs:**
  - `records the session…` now expects the id.
  - `when the session on screen is gone, says so and shows the one really open`

## 2. A failed open-session check is silent (nit)

- **File:** the same file (`ngOnInit`, now `restoreActive`).
- **Problem:** the error handler was empty.
- **Failure scenario:** a gateway hiccup on load left the screen idle while a lesson was still open. Every scan then failed with "Masih ada sesi aktif" (a session is still active), and nothing explained why.
- **Fix:** the screen shows the connection message, or the new `SESI_MURID.ACTIVE_LOAD_FAILED` text (id and en).
- **Specs:**
  - `says when the open session could not be checked on load`
  - The load spec that pinned the silence now expects the message.

---

## Reviewed with no finding

- `EndStudentSession`:
  - the deduction is recomputed under the student's row lock;
  - the close is conditional on the session still being open (a 409 on a double submit);
  - the claim path requires an explicit target and only adopts student-opened sessions;
  - a balance that reaches 0 archives the student.
- Custom check-in and check-out times are validated: the end must be after the start, the session can be at most 12 hours, and the end cannot be in the future. The dashboard never sends them, so the remaining API-only gap is noted here and not changed: custom times can overlap another session the same instructor closed.
