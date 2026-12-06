# Code review — whole codebase, twenty-second pass (2026-12-07)

**Scope:** the whole repository at `d12c51c`. This pass covered the CRM board:
- the gateway's CRM handlers (`core/handlers/crm.go`);
- how they meet the landing-page sign-up (`core/handlers/publicleads.go`);
- the CRM screen (`frontend/src/app/dashboard/crm/`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | CRM follow-up | Saving a follow-up writes back the whole card as the board loaded it. This erases what a repeat website sign-up added since: the note line, and the course it filled in. | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1227 tests.
- Run against the old `crm.go`, the new Go test fails: a status-only update is refused with "Nama wajib diisi" (name is required), because every field the request leaves out is treated as blank.
- Run against the old component, the changed spec and the new spec both fail.
- Not checked in a browser: the screen needs a signed-in manager, a running gateway and Postgres, and this machine has no Postgres.

---

## 1. A follow-up erases a repeat sign-up's note

- **Files:**
  - [core/handlers/crm.go](../core/handlers/crm.go) (`UpdateStudentCrm`)
  - [frontend/src/app/dashboard/crm/crm.component.ts](../frontend/src/app/dashboard/crm/crm.component.ts) (`openFollowUp`, `save`)
  - [frontend/src/app/core/services/api.service.ts](../frontend/src/app/core/services/api.service.ts) (`updateStudentCrm` now takes a partial card)
- **Problem:**
  - The Follow Up modal copies the card from the board and sends all of it back.
  - `UpdateStudentCrm` wrote all seven columns from the body.
  - A repeat sign-up from the landing page writes to the same card in two ways:
    - `saveLeadSignup` appends a dated "Mendaftar lagi…" (signed up again) line to the notes in SQL;
    - it fills in the course when the card had none.
- **Failure scenario:**
  1. A manager opens the CRM board.
  2. The lead signs up again on the website and picks a course. The card's notes and course change in the database.
  3. The manager, still on the old board, opens the card's Follow Up, moves it to "Aktif" and saves.
  4. The note line and the course are gone, so nobody sees that the lead came back or what they asked for.
- **Fix:**
  - **Gateway:** writes only the fields the request names. Every other field keeps its stored value, and the answer is the whole merged card. A blank status still leaves the card in its column. The name and phone rules apply to the merged card.
  - **Screen:** sends the card's id and only the fields changed in the modal. If nothing changed, it closes without a request.
- **Tests:**
  - `TestPass22CrmUpdateWritesOnlyTheSentFields`
  - Spec `a follow-up updates the student by its id` now expects `{ id, status }` alone.
  - New spec: `a follow-up with no changes sends nothing and closes`.
  - The failed-save spec now edits a field first.

---

## Reviewed with no finding

- `cleanCrmInput` normalises the phone and refuses a blank name on create and on update.
- One open lead per number: the sign-up reuses a staff-made card rather than opening a second one (`TestPass7…`).
- The note append is done in SQL against the row as it stands, so a staff note written at the same moment is kept (`TestPass7RepeatSignupKeepsAConcurrentStaffNote`).
- CRM routes are manager-only.
