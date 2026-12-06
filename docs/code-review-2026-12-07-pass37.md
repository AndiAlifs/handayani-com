# Code review — whole codebase, thirty-seventh pass (2026-12-07)

**Scope:** the whole repository at `9ed1465`. This pass covered the landing page's sign-up path, which no earlier pass had reviewed screen by screen:
- the pricing tabs (`frontend/src/app/landing-page/course-pricing/`);
- the shared catalogue (`landing-catalog.service.ts`);
- the sign-up form and its rules (`signup-form/`, `lead-signup.ts`);
- the gateway behind them (`core/handlers/publicleads.go`).

It also covered the other two writers of the course label that a sign-up stores: the CRM and session handlers.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Course label storage | A course with a long description can be saved, but never attached to a lead or a session: its label overflows `course_name varchar(128)` | ✅ Fixed |
| 2 | pre-existing | Website sign-up | A failed read of the chosen course is answered "Kursus tidak ditemukan" (course not found), which the form shows the visitor | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `crm.go`, `sessions.go` and `publicleads.go`, both new tests fail. The CRM refused the widest course's label, and the failed read came back 400.

---

## 1. A long course cannot be attached to anything

- **Files:**
  - [core/database/migrations/0003_course_name_width.sql](../core/database/migrations/0003_course_name_width.sql) (new)
  - [core/handlers/crm.go](../core/handlers/crm.go) (`maxCourseNameRunes`, `cleanCrmInput`)
  - [core/handlers/sessions.go](../core/handlers/sessions.go) (`validateSessionInput`)
- **Problem:**
  - `students_crm.course_name` and `sessions.course_name` hold a course's label, "Category — Specifics". The CRM screen and the website sign-up write it, and a session copies it.
  - The course screen accepts a category of 64 and specifics of 255 characters, so a label runs to 322 characters. Both columns were `varchar(128)`.
  - A course whose label passed 128 characters could be created, priced and shown on the landing page, but:
    - the CRM screen refused it with "Nama kursus terlalu panjang" (course name too long), so staff could not attach it to a card;
    - every website sign-up for it failed on Postgres's insert, and the visitor read "Gagal menyimpan pendaftaran" (could not save the sign-up);
    - a session for it was refused.
  - The handler tests run on sqlite, which does not enforce `varchar` widths. Only the CRM's own check showed the limit.
- **Failure scenario:**
  1. A manager adds "Mengemudi — Paket Lengkap Manual & Matic, termasuk latihan jalan raya, parkir paralel, tanjakan, dan pendampingan ujian SIM A di Samsat Kendari" (about 140 characters).
  2. The card appears on the landing page.
  3. Every visitor who clicks its "Daftar Sekarang" and sends the form gets an error, and no lead is created.
- **Fix:**
  - A new migration widens both columns to `varchar(330)`. Widening a `varchar` in Postgres changes only the catalogue, so it rewrites no rows.
  - `maxCourseNameRunes` (330) is the one limit the CRM and session checks use. Student and instructor names stay at 128.
- **Test:** `TestPass37LongCourseLabelFitsCourseName`. It checks:
  - the widest course's label;
  - the CRM and session checks;
  - that the migration widens both tables to the constant.
- **Also:** `TestPass7CrmInputIsCleaned` now tests one character over the new limit.

## 2. An outage reads as a withdrawn course

- **File:** [core/handlers/publicleads.go](../core/handlers/publicleads.go) (`PublicCreateLead`)
- **Problem:**
  - Any error from the course lookup was answered 400 "Kursus tidak ditemukan." (course not found).
  - For any status but 429 and 0, the form shows the gateway's own message.
- **Failure scenario:**
  1. The database stutters while a visitor sends the form with a course chosen from the live catalogue.
  2. They are told the course does not exist, so they pick another or leave. "Gagal menyimpan pendaftaran. Coba lagi…" (could not save, try again) would have been right.
- **Fix:**
  - Only `gorm.ErrRecordNotFound` is "not found".
  - A failed read is logged and answered 500 with the save-failed text.
  - Nothing is written.
- **Test:** `TestPass37FailedCourseLookupIsNotAMissingCourse` (a failed read, then a course that really does not exist).

---

## Reviewed with no finding

- **The sample catalogue never reaches a write:**
  - with the gateway down, the course picker offers only "belum yakin" (not sure yet);
  - the submit sends course 0;
  - a pricing card's button opens WhatsApp instead of the form.
- **The form and the gateway apply the same name and number rules.** The gateway is the one that enforces them, and it looks up the course name rather than taking it from the client.
- **Sign-ups are serialised by `leadSignupMu`:**
  - the IP budget, the open-lead lookup and the write happen as one step;
  - a repeat sign-up appends its note in SQL, so a staff edit in between is not overwritten;
  - a failed lookup writes nothing.
- **The pricing tab** is derived from the catalogue, so it is right whichever of the two reads lands first.

## Noted, not changed

- The name input's `maxlength="60"` counts UTF-16 units while the rule counts characters. A name in a script outside the Basic Multilingual Plane is cut short by the browser before the rule would refuse it.
- A number that belongs to a current or past student (a CRM card not in `lead` status) gets a new lead card and the welcome greeting. This may be intended: an alumnus asking about a second course is a new prospect.
