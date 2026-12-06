# Code review — whole codebase, sixteenth pass (2026-12-07)

**Scope:** the whole repository at `45ac683`. This pass covered:
- the course catalogue: `core/handlers/courses.go` and `coursecategories.go`;
- system settings: `core/handlers/settings.go`;
- the dashboard switches that change one flag on a row: categories (`kategori`) and curriculum materials (`materi`);
- a second look at the material-file, WhatsApp queue and webhook handlers.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Course categories | The active switch writes back the whole row as the list loaded it, which can undo a rename and take every course in the category back with it | ✅ Fixed |
| 2 | pre-existing | Curriculum materials | The active switch writes back the title and description as the list loaded them | ✅ Fixed |
| 3 | nit | Curriculum materials | An edit accepted a title of only spaces | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1225 tests.
- Run against the old code, the new tests fail:
  - two new gateway tests, plus the changed blank-title case in `TestStuMaterialCRUD`;
  - the two changed toggle specs.
- Not checked in a browser: the screens need a signed-in manager against a running gateway and Postgres, which this machine does not have.

---

## 1. The category switch can undo a rename

- **Files:**
  - [core/handlers/coursecategories.go](../core/handlers/coursecategories.go) (`UpdateCourseCategory`, new `keepUnsentCategoryFields`)
  - [frontend/src/app/dashboard/kategori/kategori.component.ts](../frontend/src/app/dashboard/kategori/kategori.component.ts) (`toggleActive`)
- **Problem:**
  - The "Aktif/Nonaktif" switch sent `{ ...cat, isActive: !cat.isActive }`, which is every field as the list had loaded it.
  - The gateway wrote every field. Any field left out of the body was written as its zero value.
- **Failure scenario:**
  1. Manager A has the category screen open.
  2. Manager B renames "Mengemudi" to "Mengemudi Mobil". The rename cascades into `courses.category`.
  3. A switches the category off. The switch sends the old name, so the category is renamed back and every course in it is moved back to "Mengemudi".
  4. B's tagline, sort order and English name are reverted the same way.
- **Fix:**
  - A field the body leaves out keeps its stored value.
  - The switch sends `{ id, isActive }` and nothing else.
  - The edit form still sends every field, so it still edits every field.
- **Tests:**
  - `TestPass16CategoryWriteKeepsFieldsItLeavesOut`
  - The `toggleActive` spec now expects the flag alone.

## 2. The material switch puts back old wording

- **Files:**
  - [core/handlers/materialfiles.go](../core/handlers/materialfiles.go) (`AdminUpdateMaterial`)
  - [frontend/src/app/dashboard/materi/materi.component.ts](../frontend/src/app/dashboard/materi/materi.component.ts) (`toggleActive`)
- **Problem:**
  - The switch sent `title` and `description` from the loaded list along with `is_active`.
  - The gateway always wrote both.
- **Failure scenario:** a manager corrects a material's description. Another manager, with the screen already open, retires the material. The correction is lost, and instructors plan the next lesson from the old text.
- **Fix:**
  - `title` and `description` are written only when sent.
  - The switch sends `{ is_active }` alone.
- **Tests:**
  - `TestPass16MaterialSwitchKeepsTheWording`
  - The material `toggleActive` spec now expects the flag alone.

## 3. A blank material title (nit)

- **File:** [core/handlers/materialfiles.go](../core/handlers/materialfiles.go) (`AdminUpdateMaterial`)
- **Problem:** `binding:"required"` passes a string of spaces, so a title of only spaces was saved. The curriculum then showed an empty meeting.
- **Fix:** a title that is sent must not be blank.
- **Test:** `TestStuMaterialCRUD` now sends `"  "`. Before this change, that test checked that an empty body was refused. An empty body is now a no-op, because a left-out field is kept.

---

## Reviewed with no finding

- `UpdateCourse`:
  - leaves `image_name` to the upload endpoint;
  - refuses a move to a category with a different quota unit while students are enrolled.
- `DeleteCourse` and `DeleteCourseCategory` refuse while active students or courses depend on the row.
- The settings writes are limited to super admins, and a failed save answers 500. `UpdateMinimumWorkHours` writes only its own column.
- The webhook verifies HMAC and fails closed. Delivery acks only move a message's status forward, and duplicate events are dropped by a unique index. The group-chat guard is in `replyToChatbotMessage`.
- Material files:
  - the MIME type is sniffed and checked against an allowlist;
  - uploads are written to a temporary file and then renamed into place;
  - `Content-Disposition` is sanitized.
