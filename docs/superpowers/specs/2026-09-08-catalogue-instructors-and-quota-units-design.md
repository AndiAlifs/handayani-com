# Course catalogue, one instructor list, and quota units

**Date:** 2026-09-08
**Status:** implemented

## 1. Problem

Ten reported items. Six are bounded fixes; four need new tables. Three of them
(instructor→course mapping, filtering instructors by course, the weekly
schedule not persisting) turned out to be one problem wearing three hats.

| # | Reported | Actual cause |
|---|---|---|
| 1 | No kategori master | `courses.category` is a free VARCHAR; the form hardcodes five options and the landing page's icon, tagline and image are hardcoded maps keyed by the category name |
| 2 | No instructor→course mapping | Does not exist, and there are two disconnected instructor lists |
| 3 | Course image not wired | No image column; `getCourseImage()` is an if-chain on category + specifics |
| 4 | "Follow Up" not clickable | The button has no `(click)` at all. So do "Detail Sesi" and "Tambah Siswa Baru" |
| 5 | Dual language does not work | Only five templates use the translate pipe, and `AppComponent` calls `use('id')` on every boot |
| 6 | Instructor should follow the course | Blocked on #2 |
| 7 | kuota vs pertemuan | `courses.duration` is free text; no per-category unit anywhere |
| 8 | No student edit | `AdminUpdateStudent` and `updateStudent()` both already exist — the screen never calls them |
| 9 | Weekly schedule changes ignored | **No `/api/instructors/*` route exists.** The save 404s and `catchError` echoes the payload back, so the modal looks saved. Nothing was ever persisted |
| 10 | No PDF upload for pre-read | It exists, but only on a saved material's row, never in the "Tambah Materi" modal |

### 1.1 The two instructor lists

`/dashboard/instruktur` edits `MOCK_INSTRUCTORS` (name, gender, age, vehicle,
transmission, schedule) against routes that do not exist. `/dashboard/murid`
uses `models.User` with `role='instructor'`, which is real and drives sessions,
quota, payroll and notifications. Two lists, different people, no connection.

Course mapping and the weekly schedule have to land on one of them. They land
on `User`: it is the one that already works, and an instructor who cannot open
a session is not an instructor.

## 2. Foundation: `course_categories`

Go-owned and in `AutoMigrate`. A brand-new table with exactly one owner, so the
`knowledge.go` rule (content tables whose DDL belongs to `backend/schema.sql`
stay out of AutoMigrate) does not apply — same reasoning as `materials.go`.

| Field | Purpose |
|---|---|
| `Name` | matches `courses.category`; the join key |
| `NameEn` | blank falls back to `Name` |
| `Icon` | an `IconName` key — replaces `getCategoryIcon()` |
| `Tagline` / `TaglineEn` | replaces `getCategoryHighlight()` |
| `ImageName` | category-level fallback image |
| `QuotaUnit` | `jam` or `pertemuan` — see §4 |
| `SortOrder`, `IsActive` | tab order on the landing page; retire without deleting |

This table is what makes item 1 mean something. Today a sixth category gets a
book icon, a generic tagline and a photograph of a car, because all three maps
are hardcoded in `course-pricing.component.ts`. All three now read this table,
so "wired to the landing page" is real rather than nominal.

`courses.category` stays a VARCHAR name rather than becoming an FK. The
existing rows already hold names, the AI service's knowledge-base query
projects the name directly, and a rename is a single cascading UPDATE inside
the same transaction. An FK would buy referential integrity that a name-keyed
lookup with a shipped fallback does not need.

Seeded with the five current categories, so day one looks identical.

## 3. Foundation: one instructor list

Three Go-owned tables hanging off `users`:

- **`InstructorProfile`** — `UserID` primary key (1:1), gender, age, vehicle,
  transmission, `IsPublic`. Exactly the fields the landing page shows that a
  staff account does not carry. A separate table rather than columns on `User`
  because they describe a driving instructor, not a system user, and `User` is
  already shared by employees, managers and instructors.
- **`InstructorScheduleSlot`** — instructor, day, time slot, status. Unique on
  `(instructor_id, day, time_slot)`, which is what makes the save idempotent.
- **`InstructorCourse`** — instructor × course, unique pair. Item 2.

Routes follow the shape the `courses` and `mechanisms` groups already use, so
`ApiService`'s URLs do not move:

```
GET  /api/instructors/schedule/public    public; statuses masked server-side
GET  /api/instructors                    manager
GET  /api/instructors/schedule           manager
POST /api/instructors                    manager
PUT  /api/instructors/:id                manager
PUT  /api/instructors/:id/schedule       manager
DEL  /api/instructors/:id                manager
```

### 3.1 An instructor is now a login

Creating one creates a `User`, so the form gains Username and Password. This is
a real consequence of the merge and was accepted deliberately: an instructor
without an account cannot open a session, scan a QR, or receive the daily
schedule notification, which is most of what the system does for them.

Deletion refuses while the instructor still has active students, rather than
orphaning them. Reassign first — the endpoint for that already exists.

### 3.2 Masking stays server-side, and also client-side

A booked slot's status holds the student's name. `/schedule/public` masks it to
"Terisi" before it leaves the gateway. `ApiService.maskBookedSlots` stays as
well: it covers the mock-data fallback, which is a different code path and
would otherwise leak names when the gateway is down.

### 3.3 The landing page stops hardcoding the grid

Both components hardcode `timeSlots = ['09.00 - 12.00', …]`. They will render
the distinct day and slot values **from the response** instead. That is the
second half of item 9: even once saving works, a slot the dashboard added would
not appear on a landing page that only knows three of them.

## 4. Quota units

`course_categories.QuotaUnit` decides what the two existing student columns
*mean*. No new student columns, no data migration.

```go
// 'pertemuan' → exactly 1 per session; 'jam' → elapsed time, as today.
func DeductionFor(unit string, checkIn, checkOut time.Time, remaining float64) float64
```

Pure, beside `ComputeDeduction`, because `AutoMigrate(&models.Student{})`
cannot run on sqlite (GORM follows the `Instructor` association and
`users.role` is a MySQL enum) — the established reason this codebase keeps
decision logic out of handlers. The scheduling reservation in `quotarules.go`
gets the same treatment: under `pertemuan` a planned lesson commits 1 unit
rather than its clock length.

A student with no course resolves to `jam`, which is exactly today's behaviour.

### 4.1 Changing a unit is refused, not warned

Flipping a category from `jam` to `pertemuan` would silently reinterpret every
enrolled student's balance: 24 hours becomes 24 meetings. So the update is
**rejected while any active student is enrolled in a course of that category**.
Set at creation, effectively immutable afterwards.

A warning was considered and rejected. The damage is invisible — no error, no
log, just wrong numbers on every student page in that category — and it is
unrecoverable without knowing what the balances were beforehand.

### 4.2 The column keeps its name

`remaining_quota_hours` is not renamed. It is read by the roster export,
payroll, the public student page, the notification placeholders and the RAG
knowledge sync; renaming it would touch all of them for no behavioural gain.
The unit travels as a separate field on reads, and display formatting follows
it.

## 5. The remaining items

| # | Change |
|---|---|
| 3 | `courses.image_name` plus an upload reusing `storeUpload()` — MIME sniffing, generated stored name, 10 MB cap, already proven for material files. Falls back to the category image, then the bundled asset |
| 4 | A follow-up modal: status, note, progress. Wires the four CRM routes that already exist and adds the missing `ApiService` methods, plus the two other dead buttons in that file |
| 6 | The murid form reorders to Kursus → Instruktur, filtered to instructors mapped to that course; `AdminListInstructors` gains `course_ids` |
| 8 | An edit modal calling the `updateStudent()` that already exists |
| 10 | The file input moves into the "Tambah Materi" modal, queued client-side and uploaded once the material has an id. The row-level upload stays |
| 5 | Every hardcoded string in the eight landing-page components extracted to `id.json`/`en.json`; the choice persisted in `localStorage` and honoured on boot |

### 5.1 Scope of the language work

The landing page and public student pages are fully bilingual. The dashboard
**defaults to Indonesian** but carries the switcher too, with its chrome —
sidebar navigation, page titles, and the shared button vocabulary —
translated. Deep per-screen copy stays Indonesian for now: it is roughly
fifteen staff-facing screens, and the switcher exists for visitors.

Category names and taglines come from the database, so they cannot live in the
i18n files. `NameEn`/`TaglineEn` cover them, falling back to Indonesian when
blank.

## 6. Schema ownership and migration

New `courses` columns go into `backend/schema.sql` for fresh installs, plus a
guarded step in `core/database/migrations.go` for the populated database. The
runner is already there, already idempotent, and already has `hasColumn`.

`courses` stays out of Go's `AutoMigrate`, per CLAUDE.md.

**Verified safe for the AI service:** `rag.py:77` projects explicit column
names from `courses` rather than `SELECT *`, so columns it does not know about
are ignored rather than breaking Pydantic validation.

## 7. Testing

`course_categories`, `InstructorProfile`, `InstructorScheduleSlot` and
`InstructorCourse` are Go-owned with no association back to `User`'s enum
column, so they take real sqlite-backed handler tests — unusually for this
codebase.

The unit arithmetic goes in table-driven tests against the pure functions. The
unit-change guard gets its own test, because it protects data that cannot be
reconstructed once wrong.

Then `go build ./...`, `go vet ./...`, `go test ./...`, an Angular build,
`npm run audit:css`, and a live pass through Docker over the flows the browser
can actually exercise.

## 8. Order of work

Categories → course columns and form → quota units → the instructor merge →
murid (6, 8) → CRM (4) → materi (10) → i18n (5).

The first three unblock items 1, 3 and 7. The instructor merge is the largest
single piece and carries 2, 6 and 9 between them.

## 8.1 What the live run found

Three bugs, all in code that unit tests passed.

**The duration backfill failed on the real data.** Under strict mode MySQL
rejects `CAST('10 Pertemuan' AS UNSIGNED)` rather than taking the leading
digits. Worse, the step chained the two column additions, so the failure took
`image_name` down with it *and* could never retry — `duration_value` existed by
then, so the next boot skipped the whole guarded block. Each column is now
added independently, the backfill is guarded on rows remaining rather than on
the column being new, and `REGEXP_SUBSTR` extracts the digits first. Recovered
50 courses.

**Hiding an instructor did nothing.** GORM omits a zero-value field carrying a
`gorm:"default:..."` tag from both the INSERT and the `ON DUPLICATE KEY
UPDATE`, so `false` never reached the database and `is_public` kept its default
of true. The flag could be set but never cleared. `CourseCategory.IsActive` had
the same trap on create — its update path uses a column-scoped map, which is
why only create was affected. Both tags are gone; the defaults live in code,
where the handlers already applied them. `catalogflags_test.go` was confirmed
to fail with the tag restored.

**Deleting an instructor returned a bare 500.** `students.instructor_id` carries
a real foreign key (`fk_students_instructor`), so the delete cannot succeed for
anyone who has ever taught — but the guard only checked *active* students, so an
instructor with archived students passed it and hit MySQL error 1451. It now
refuses with an explanation and points at hiding them instead, which is the
better answer regardless: their students' sessions are a taught-hours ledger
that payroll and the student's own history both read.

## 8.2 Verified live

Against the running compose stack, through the gateway:

- **Categories:** seeded five, and **adopted five more already in use**
  (Tata Boga, Kecantikan, Otomotif, Las, Bahasa Jepang) — the case §2's
  adoption pass exists for. Duplicate names refused, unknown icons refused,
  unknown units refused, delete refused while courses reference the name.
- **Rename cascade:** renaming a category moved its course and left an
  unrelated category's courses alone.
- **Quota units, end to end:** a `pertemuan` student's closed session deducted
  **exactly 1** and the balance went 10 → 9; an `jam` student's instant session
  deducted ~0. The course's `duration` string rendered from the unit
  ("10 Pertemuan" vs "24 Jam").
- **The unit guard** refused a change against a live enrolled student and left
  the stored unit untouched. Note it is scoped to *active enrolled* students, so
  a category whose students all have `course_id = NULL` — which is every
  current student, the personalized-programme case — is not protected by it.
  Those students resolve to hours anyway, so nothing is misread.
- **Schedule:** the save persisted, returned the full 21-cell matrix, dropped an
  off-grid slot, and a repeated save left 21 cells rather than accumulating —
  the unique index doing its job.
- **Masking:** a booked slot read "Terisi" publicly with the student's name and
  the instructor's username absent from the payload.
- **Instructor accounts:** duplicate username 409, missing password 400, short
  password 400, username with a space 400; the created instructor could log in;
  a blank password on update left the old one working.
- **Course images:** upload stored under a generated name, served publicly,
  bytes matched; a PDF was refused even though the pre-read pipeline accepts
  one; a course with no image 404s rather than serving a placeholder.
- Go: 8/8 packages, vet clean. Angular: builds, 38/38 specs,
  `npm run audit:css` 23 unreachable (down from 24 pre-existing).

All test state removed afterwards: two students, one instructor and its
profile/slots/mapping, two sessions, two test categories and courses, and the
two queued welcome messages addressed to the fake numbers those students
carried — the drainer would otherwise have kept retrying them. Nine real
instructors and 36 real students confirmed untouched.

**Not verified:** the UI itself. The in-app browser in this environment cannot
reach the host's published ports, so the screens were checked by build, unit
tests and the CSS audit rather than by driving them.

## 8.3 Noticed, not changed

`angular.json` configures no `fileReplacements`, so `environment.prod.ts`
(`apiBaseUrl: ''`) is never used and every build — including the Docker one —
ships `http://localhost:8080`. That works on the dev machine because the port
is published, and it is outside this work order, but it means the container
image only functions from that machine.

The five adopted categories default to the `book` icon and the `jam` unit,
because guessing the unit is the one mistake here that corrupts balances. They
need their real icons, taglines and units set on the kategori screen; the unit
is still changeable while nobody is enrolled in them.

## 9. Deliberately not built

**Time slots as data.** The 7×3 grid stays a constant. Making slots
configurable is a different feature, and rendering the grid from the response
(§3.3) already fixes the reported symptom.

**Per-instructor availability beyond the grid.** No date exceptions, no
holidays beyond marking a slot "Libur". The landing page's job is to show a
prospective student that lessons are available, not to be a booking system.

**Categories as an FK on `courses`.** See §2.
