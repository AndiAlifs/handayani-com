# Code review — whole codebase, thirty-third pass (2026-12-07)

**Scope:** the whole repository at `42a51d3`. This pass covered the Kantor (offices) screen, which no earlier pass had reviewed (`frontend/src/app/dashboard/kantor/`), and its gateway handlers (`core/handlers/office_management.go`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Office save | A name over 100 or an address over 255 characters overflows its column and fails as a bare "Gagal membuat kantor" | ✅ Fixed |
| 2 | pre-existing | "Gunakan lokasi saya" | A location fix that arrives after the modal was closed or reopened on another office lands in that office's form | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1237 tests.
- Run against the old `office_management.go`, `kantor.component.ts` and `.html`, the new Go test and the new spec both fail.

---

## 1. Name and address are not checked against their columns

- **Files:**
  - [core/handlers/office_management.go](../core/handlers/office_management.go) (`validateOffice`, `CreateOffice`, `UpdateOffice`)
  - [kantor.component.ts](../frontend/src/app/dashboard/kantor/kantor.component.ts) and [.html](../frontend/src/app/dashboard/kantor/kantor.component.html)
- **Problem:**
  - `office_locations.name` is `varchar(100)` and `address` is `varchar(255)`.
  - `validateOffice` checked neither length.
  - Postgres refuses the insert, and the manager reads "Gagal membuat kantor" (failed to create office) or "Gagal mengupdate kantor" (failed to update office) with no reason.
  - The handler tests run on sqlite, which stores the long value, so nothing caught it. This is the same class of bug as pass 24.
  - Neither field had a `maxlength`.
  - Create stored the name untrimmed: the screen trims it, but a direct API call did not.
- **Fix:**
  - `validateOffice` limits the name to 100 and the address to 255 characters (counted as runes), on create and on edit.
  - Both handlers trim the two fields before validating and saving.
  - The form checks the same limits and has `maxlength` on both inputs.
- **Test:** `TestPass33OfficeNameAndAddressFitTheirColumns`

## 2. A late location fix lands in the wrong office

- **File:** [kantor.component.ts](../frontend/src/app/dashboard/kantor/kantor.component.ts) (`useMyLocation`)
- **Problem:**
  - `getCurrentPosition` can take up to its 10 s timeout. Its callback wrote into `this.form`, whatever form that was by then.
- **Failure scenario:**
  1. A manager clicks "Gunakan lokasi saya" (use my location) on a new office, gives up, and closes the modal.
  2. They open "Edit" on the Kendari office.
  3. The fix arrives, and Kendari's coordinates become the manager's current position.
  4. A save moves every Kendari clock-in check to wherever the manager was sitting.
- **Fix:**
  - The request remembers the form it was made for.
  - A result or error for a form that is gone, or for a closed modal, only clears the "locating" state.
- **Spec:** `drops a fix that arrives after the form was closed or reopened on another office`

---

## Reviewed with no finding

- **Edits** write only the editable columns, and only while the office is still active, so an edit cannot revive a deleted office.
- **Delete** is refused while the office has attendance history or assigned staff. It flips only `is_active`.
- **Assign and unassign** are super-admin only. Assigning refuses a deleted office, a duplicate, and a fifth office. Unassigning keeps at least one office per manager.
- **The map preview** builds its embed URL from two validated numbers and caches it by coordinate, so the iframe does not reload on every keystroke.

## Noted, not changed

- The four-office limit is checked before the insert, in both `CreateOffice` and `AssignOfficeToManager`. Two simultaneous requests could reach five. Both are rare manager actions, and the screen sends one at a time.
- `GetAllOffices` and `GetManagerOffices` ignore a failed read and answer an empty list.
