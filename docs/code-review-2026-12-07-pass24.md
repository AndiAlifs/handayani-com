# Code review — whole codebase, twenty-fourth pass (2026-12-07)

**Scope:** the whole repository at `5ac6d7f`. This pass covered the catalogue content handlers:
- courses (`core/handlers/courses.go`: create, update, validation);
- SIM mechanisms (`core/handlers/mechanisms.go`);
- their screens (`frontend/src/app/dashboard/kursus/`, `mekanisme/`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Courses, mechanisms | Text longer than its column fails on Postgres as a bare 500 that names no field | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- The course and mechanism screen specs pass (43).
- Run against the old handlers, the new test fails in every case it checks (15 failures).
- Not run on Postgres. The limits are copied from `0001_baseline.sql`. Postgres counts `varchar(n)` in characters, and so do the checks (`utf8.RuneCountInString`).

---

## 1. Overlong text is an unexplained save failure

- **Files:**
  - [core/handlers/courses.go](../core/handlers/courses.go) (`validateCourseInput`)
  - [core/handlers/mechanisms.go](../core/handlers/mechanisms.go) (`validateMechanismInput`)
  - [kursus.component.html](../frontend/src/app/dashboard/kursus/kursus.component.html)
  - [mekanisme.component.html](../frontend/src/app/dashboard/mekanisme/mekanisme.component.html)
- **Problem:**
  - Course columns have fixed sizes:
    - `category` 64;
    - `program_type` 32;
    - `specifics` 255;
    - `remarks` 255;
    - `duration` 64.
  - Mechanism columns have fixed sizes:
    - `requirement_name` 128;
    - `issuing_body` 128;
    - `notes` 255.
  - Neither handler checked lengths, and the form inputs had no `maxlength`.
  - Postgres rejects an overlong value, and the handler answered 500 "Failed to update course" (or "…mechanism").
  - The other content handlers already check lengths: instructors, CRM, sessions and categories.
- **Failure scenario:**
  1. A manager pastes a long description into a course's "Keterangan Tambahan" (extra notes), or into a mechanism's notes.
  2. They save.
  3. The screen shows a generic failure, with nothing to say which field is too long or by how much.
  4. The sqlite test suite cannot show this, because sqlite does not enforce `varchar` lengths.
- **Fix:**
  - Both validators refuse each overlong field with a 400 naming the field and its limit, counted in characters.
  - A free-text duration is checked only when no duration number is sent. With a number, the handler replaces it with a short rendered text.
  - The text inputs now carry matching `maxlength` attributes.
- **Test:** `TestPass24CourseAndMechanismFieldLengths`. It covers each field on create and update, exactly at the limit, and with multi-byte characters.

---

## Reviewed with no finding

- `UpdateCourse`:
  - keeps `image_name`, which the upload endpoint owns, out of the write;
  - refuses a category move to the other quota unit while active students are enrolled.
- `UpdateMechanism` writes only its four wire columns, never `sort_order`.

## Noted, not changed

- `DeleteMechanism` answers 204 for an id that does not exist, unlike the other delete handlers (404). This is harmless: the screen removes the row either way.
- `UpdateMechanism` echoes the request body, so the response has none of the stored fields the body left out. The mechanism screen reloads the list after a save, so nothing shows it.
