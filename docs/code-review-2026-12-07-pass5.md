# Code review — whole codebase, fifth pass (2026-12-07)

**Scope:** the whole repository at `eaea531`, after the fourth review's fixes. This pass covered areas the earlier passes had not read closely:
- material uploads and the curriculum;
- the course catalogue and course images;
- payroll profiles and pay components;
- the WhatsApp send queue;
- the public student page and its login;
- the session close and claim path;
- the AI service's session analysis.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | AI sessions | Any instructor can analyze and overwrite another instructor's CRM session | ✅ Fixed |
| 2 | pre-existing | Courses | Saving the course form writes back an old image name, undoing an image uploaded meanwhile | ✅ Fixed |
| 3 | pre-existing | Courses | Deleting a course with archived students changes how their balance is read | ➖ No change (by design) |
| 4 | pre-existing | Payroll | An employee profile created inactive comes out active | ✅ Fixed |
| 5 | pre-existing | Payroll | A pay component can be deleted while employees still have it, and assigned when it doesn't exist | ✅ Fixed |
| 6 | nit | Payroll | A profile update can blank the PPh 21 category | ✅ Fixed |
| 7 | nit | Courses | Disk errors on a course image upload come back as 400 with the raw OS error | ✅ Fixed |
| 8 | nit | Materials | A long or Windows-path filename breaks the material upload | ✅ Fixed |
| 9 | nit | Materials | A curriculum item can be created for a course that doesn't exist | ✅ Fixed |

Verification after the fixes:
- `go build ./...`, `go vet ./...` and `go test ./...` in `core/`: all packages pass.
- `python -m pytest backend/tests`: 215 passed.
- Run against the old code, the new Python test fails.
- The new Go tests were not run against the old code: they call the new `displayFilename` helper, so the test package does not compile without it.
- No frontend file changed, so the Angular suite was not re-run.

---

## 1. Any instructor can overwrite another instructor's CRM session

- **File:** [backend/app/routers/sessions.py](../backend/app/routers/sessions.py) (`analyze_session`)
- **Problem:** `POST /api/sessions/{id}/analyze` accepted any manager or instructor token. It never compared the session's `instructor_id` with the caller. The analysis replaces `raw_notes`, sets the status to `completed` and rewrites the AI fields. Every other session write in the gateway is manager-only.
- **Failure scenario:** instructor B opens `/dashboard/sesi`, which lists every session. B runs the analysis on instructor A's session with a few words of notes, and A's notes are replaced.
- **Fix:** an instructor gets 403 ("Not your session") unless `sessions.instructor_id` is their user id. Managers can still analyze any session.
- **Tests:**
  - `test_analyze_rejects_another_instructors_session_before_writing`
  - `test_analyze_accepts_manager_and_the_sessions_instructor`. The old test used an instructor who did not own the session.

## 2. A course save undoes an image uploaded at the same time

- **File:** [core/handlers/courses.go](../core/handlers/courses.go) (`UpdateCourse`)
- **Problem:** the save copied `image_name` from the row it had read, then wrote the whole row with `Save`. `UploadCourseImage` deletes the previous file as soon as it stores the new name.
- **Failure scenario:**
  1. Manager 1 has the course form open.
  2. Manager 2 uploads a new photo, which deletes the old file.
  3. Manager 1 saves, which writes the old name back.
  4. The landing page now asks for a file that no longer exists, and the new upload is left orphaned on disk.
- **Fix:** the save leaves out `image_name` (`Omit("image_name")`). Only the upload handler writes it.
- **Test:** `TestStuUpdateCourseKeepsAConcurrentImageUpload`

## 3. Deleting a course with archived students (no change)

- **File:** [core/handlers/courses.go](../core/handlers/courses.go) (`DeleteCourse`)
- **Finding:** when a course is gone, `QuotaUnitIn` falls back to `jam`. So an archived student of a deleted course has their remaining balance read in hours, even if the course counted meetings.
- **Why no change:** allowing the delete once every student is archived is a deliberate rule, and `TestCourseWithActiveStudentsKeepsItsUnit` pins it. The only way to reactivate a student is a quota adjustment (`AdminAdjustStudentQuota`), which re-enters the balance. `AdminUpdateStudent` lets an archived student move course for the same reason. An archived balance is therefore treated as stale anyway.

## 4. An employee profile created inactive comes out active

- **File:** [core/handlers/payroll_employees.go](../core/handlers/payroll_employees.go) (`CreateEmployeeProfile`)
- **Problem:** `EmployeeProfile.IsActive` carries `default:true`, and GORM inserts that default in place of a false. `AdminCreateMaterial` already works around the same bug.
- **Fix:**
  - The body is read a second time for `isActive` as a pointer. An omitted field still means active; only an explicit `false` means inactive.
  - When it is `false`, the flag is cleared after the insert, in the same transaction.
- **Test:** a new case in `TestPplEmployeeProfiles`.

## 5. Pay components and their assignments

- **File:** [core/handlers/payroll_components.go](../core/handlers/payroll_components.go) (`DeletePayComponent`, `AssignEmployeeComponent`)
- **Problem:** there is no foreign key between assignments and components.
  - A component could be deleted while employees still had it.
  - An assignment could name a component id that does not exist.
- **Fix:**
  - The delete is refused with 409 while any assignment uses the component.
  - Assigning an unknown `componentId` gets 400.
- **Tests:**
  - `TestPplDeletePayComponentRefusedWhileAssigned`
  - new cases in `TestPplEmployeeComponents`
  - `TestAssignEmployeeComponent_managerOK` now creates the component first.

## 6. The PPh 21 category can be blanked (nit)

- **File:** [core/handlers/payroll_employees.go](../core/handlers/payroll_employees.go) (`UpdateEmployeeProfile`)
- **Fix:** `pph21Category` must be one of the three valid values when it is sent. An empty `employmentType` is still allowed, as on create.
- **Test:** a new case in `TestPplEmployeeProfiles`.

## 7. Course image disk errors are reported as the uploader's fault (nit)

- **File:** [core/handlers/courses.go](../core/handlers/courses.go) (`UploadCourseImage`)
- **Fix:**
  - Only an unsupported format gets 400.
  - Any other storage error gets 500 with "Gagal menyimpan gambar", without the OS error text or server path.
- **Test:** `TestStuUploadCourseImageStorageFailure`

## 8. Long or Windows-path filenames break material uploads (nit)

- **File:** [core/handlers/materialfiles.go](../core/handlers/materialfiles.go) (`AdminUploadMaterialFile`, new `displayFilename`)
- **Problem:** `OriginalName` is `varchar(255)`.
  - A longer name failed the insert after the file had already been written.
  - On the Linux container `filepath.Base` does not split on `\`, so a Windows path from an old browser was stored and shown whole.
- **Fix:** `displayFilename` keeps only the part after the last `/` or `\`, and caps the name at 255 characters while keeping the extension.
- **Test:** `TestDisplayFilename`

## 9. A curriculum item for a course that doesn't exist (nit)

- **File:** [core/handlers/materialfiles.go](../core/handlers/materialfiles.go) (`AdminCreateMaterial`)
- **Fix:** an unknown `course_id` gets 400 "Kursus tidak ditemukan".
- **Test:** new cases in `TestStuMaterialCRUD`. That test now creates its two courses first.

---

## Reviewed with no finding

- Material files: the gated student download (checks course, active and soft-deleted rows), content sniffing, and the write-to-temp-then-rename upload.
- Session close: the conditional close, the row lock on the balance, and the claim path's requirement for an explicit target.
- The WhatsApp send queue:
  - send attempts are spaced even when they fail;
  - opt-outs are checked again at send time;
  - each message is retried a limited number of times.
- The public student page:
  - the unlock cookie is signed and scoped to the token's path;
  - the per-token unlock limit and the per-IP login limit.
- Course categories: the unit-change guard and the rename cascade.
