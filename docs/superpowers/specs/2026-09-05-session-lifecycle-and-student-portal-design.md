# Session lifecycle & student portal — design

**Date:** 2026-09-05
**Status:** Approved, ready to implement
**Scope:** Release notes 1–8 (see §1)

---

## 1. What this covers

Eight notes from the release review, in one spec because the requester asked for
a single combined effort:

| # | Note (as given) | Reading |
|---|---|---|
| 1 | Improve UI/UX, make it table-like if possible | Dashboard list screens must share one real table treatment |
| 2 | Report absen by instruktur / mandiri dari siswa sendiri | Student can open their own session; instructor still closes it |
| 3 | Ada informasi kuota dari sisi siswa | Already shipped — remaining/total hours on `/s/:token` |
| 4 | Apa materi sebelum mulai sesi, bukan setelah selesai | Material is planned and visible *before* the session, not written after |
| 5 | Pertemuan keberapa dimasukkan di sisi siswa | Persisted meeting number, shown to the student |
| 6 | Preread sisa — optional | Student can read ahead through the **remaining** materials, as real uploaded files |
| 7 | Feedback/penilaian dari siswa tiap selesai sesi, rating 1–5 + komentar/kritik/saran | New per-session student feedback |
| 8 | Siswa dapat melihat feedback dari instruktur | Already shipped in `33281ea` — `sessions.notes` on `/s/:token` |

Notes 3 and 8 are already built; they are listed so the spec accounts for the
whole list rather than appearing to drop them.

## 2. Decisions locked

| Question | Decision |
|---|---|
| Scope | One combined spec, notes 1–8 |
| Student self-attendance | Student **opens**, instructor **closes**. Quota only ever moves at check-out. |
| Material source | Ordered curriculum per course, **optional** — courses without one (driving, children's class) use a per-lesson free-text note |
| Pre-read format | **Uploaded files** (PDF/PNG/JPEG/WebP) served by the Go gateway through gated endpoints |
| Feedback visibility | Instructor **and** manager both see ratings and comments, attributed |
| Student→course link | New nullable `students.course_id`, a soft FK |
| New-student welcome | Auto-sent over WAHA on creation, from a **manager-editable template** |

## 3. Data model

### 3.1 New tables (Go-AutoMigrated)

Both are brand new, so they have exactly one owner and the CLAUDE.md rule
against AutoMigrating the `backend/schema.sql` content tables does not apply.

```
course_materials
  id           uint   PK
  course_id    uint   index          -- soft FK → courses.id, no DB constraint
  sort_order   int                   -- 1-based; meeting N maps to sort_order N
  title        varchar(160)
  description  text
  is_active    bool   default true
  created_at / updated_at / deleted_at

material_files
  id            uint   PK
  material_id   uint   index
  stored_name   varchar(64) unique    -- random hex + mapped extension
  original_name varchar(255)          -- for the download header ONLY
  mime_type     varchar(100)
  size_bytes    int64
  created_at / deleted_at

session_feedback
  id                 uint   PK
  student_session_id uint   uniqueIndex   -- one feedback per session
  student_id         uint   index
  rating             int                  -- 1..5, validated in a pure function
  comment            text
  created_at
```

`courses.id` gets **no** database-level foreign key. Its DDL is owned by
`backend/schema.sql`, and the codebase already establishes this idiom —
`models/whatsapp.go:44` carries `StudentCrmID *uint // soft FK → students_crm
(cross-DB-owned; no hard constraint)`. `students_crm.course_id` is likewise a
bare column.

### 3.2 Columns added to existing tables

```
students
  course_id      *uint                -- nullable soft FK → courses.id

learning_plans
  material_id    *uint                -- planned curriculum item
  material_note  varchar(500)         -- personalized plan, courses with no curriculum

student_sessions
  meeting_number int    default 0     -- 1-based, assigned at check-in
  material_id    *uint                -- copied from the plan at check-in
  material_note  varchar(500)         -- copied from the plan at check-in
  source         enum('instructor','student') default 'instructor'
```

All new columns are nullable or defaulted so AutoMigrate can add them to
populated tables.

### 3.3 Why material lives on `learning_plans`, not only on `student_sessions`

Note 4 is specifically "**sebelum** mulai sesi". A session row does not exist
until check-in, so a material attached only to the session cannot be read in
advance. The plan is the only entity that exists before the lesson and is
already surfaced to the student as `next_lesson`. The session copies the
material at check-in, so history records what was actually taught even if the
plan is edited afterwards.

### 3.4 One course per student — accepted limitation

`students` holds a single quota pair and auto-archives at zero, so the model
already assumes one student row = one package. A normalized `enrollments` table
would let one person hold several packages over time, but that is a large
refactor of quota handling, session start and the public page for a case the
current model does not support anyway. Re-enrollment means a new student row.

History stays truthful regardless, because `student_sessions` snapshots
`material_id` / `material_note` per session.

### 3.5 Known wart, not fixed here

`students` (operational: quota, QR, public token) and `students_crm` (CRM leads:
status, progress score) are two unlinked tables with no join key in either
direction. After this change both carry a `course_id`. Consolidating them is out
of scope; this note exists so the next person is not surprised.

## 4. Meeting number

Assigned at check-in as `count(closed sessions for this student) + 1` and
**persisted**, computed inside the same `FOR UPDATE` transaction that already
guards the student row.

Persisted rather than derived at read time: a derived count silently renumbers a
student's entire history the moment a manager corrects or force-closes one old
session, so the "Pertemuan ke-3" the student screenshotted stops matching what
the page shows.

## 5. Material selection

Pure function `SelectMaterialForMeeting(materials, meetingNumber)`:

- Course **has** a curriculum → the item with `sort_order == meetingNumber`, or
  none once the curriculum is exhausted.
- Course **has no** curriculum → returns nothing; the instructor's
  `material_note` on the plan is what the student sees.

Kept database-free for the reason `sessionrules.go` documents:
`AutoMigrate(&Student{})` cannot run on sqlite because GORM follows the
`Instructor User` association and `users.role` is a MySQL enum, so decision
logic is only testable when it is pure.

## 6. Student-opened sessions (note 2)

`POST /api/public/students/:token/session/start`, gated by the existing signed
unlock cookie. Creates the row with `source='student'`, `instructor_id` = the
student's assigned instructor, and **no quota movement** — check-out stays
instructor-only.

Two constraints the existing schema forces:

- `uniq_open_session_per_instructor` rejects the insert when that instructor is
  already teaching. Correct behaviour, but it must surface as a clear message
  ("Instruktur Anda sedang mengajar murid lain"), not a 500.
- A substitute cannot close a student-opened session, because `EndStudentSession`
  scopes on `instructor_id = caller`. Check-out therefore gains a **claim** path:
  an instructor closing a `source='student'` session assigned to someone else
  rewrites `instructor_id` to themselves, mirroring the existing
  `confirm_substitute` flow. `assigned_instructor_id` keeps the substitution
  reviewable.

No per-student unique index is added: `models/instructor.go` is explicit that a
substitute may legitimately hold a parallel open session for the same student.
The one-open-session rule for the student path is a handler guard only.

## 7. Feedback (note 7)

Student submits `rating` (1–5) + optional `comment` from `/s/:token` on any
closed session that has no feedback yet. Submit-once; a repeat returns 409.
Instructor and manager both see rating and comment, attributed.

`ValidateRating` is a pure function so it is testable without a database.

## 8. Pre-read files (note 6)

### 8.1 Storage

`UPLOAD_DIR` env, default `./uploads`, `/data/uploads` in compose. `compose.yml`
gains a named volume `core-uploads` — the `core` service currently mounts
nothing, so without it `docker compose up --build` destroys every uploaded
handout.

### 8.2 Upload — `POST /api/admin/materials/:id/files` (manager-only)

- `http.MaxBytesReader` applied **before** reading the body, 10 MB cap.
- Type by content sniffing (`http.DetectContentType` on the first 512 bytes),
  allowlisting PDF / PNG / JPEG / WebP. Extension alone is not a check.
- On-disk name is fresh random hex plus a **mapped** extension. The
  client-supplied filename is never a path component — that is the path-traversal
  guard — and is stored only for the download header.
- Written to a temp file then renamed, so an aborted upload cannot leave a
  half-written file that looks complete.

### 8.3 Serving — two gated readers, one shared streamer

| Endpoint | Gate |
|---|---|
| `GET /api/materials/files/:id` | `AuthMiddleware` only — any authenticated staff |
| `GET /api/public/students/:token/materials/files/:id` | unlock cookie **plus** the file's material must belong to *this student's* course |

The staff read sits on the plain `protected` group rather than under
`/api/admin` or `/api/instructor`, because `ManagerMiddleware` and
`InstructorMiddleware` each admit exactly one role — a manager gets 403 from the
instructor group and vice versa, so neither group can serve both audiences.
Writes stay manager-only under `/api/admin`.

That second check is load-bearing: the cookie proves who the student is, not
what they may read. Without it a student could walk file IDs into another
course's material.

Responses use `Content-Disposition: inline` so a PDF opens in the phone browser
instead of downloading, and `Cache-Control: private, max-age=86400`.

### 8.4 Known limitation

The student page's `localStorage` cache holds JSON only. Pre-read files rely on
the browser's HTTP cache, so a file opened once will *usually* still open
offline — that is browser behaviour, not a guarantee this app provides.

## 9. API surface

**Public (unlock-cookie gated)**
- `GET  /api/public/students/:token` — payload extended with `meeting_number`
  per session, `next_lesson.material`, `upcoming_materials[]`, `active_session`,
  and each session's `feedback`
- `POST /api/public/students/:token/session/start`
- `POST /api/public/students/:token/sessions/:id/feedback`
- `GET  /api/public/students/:token/materials/files/:id`

**Any authenticated staff (`/api` + `AuthMiddleware`)**
- `GET /api/materials?course_id=` — curriculum read, for planning screens
- `GET /api/materials/files/:id` — pre-read file stream

**Manager (`/api/admin`, `ManagerMiddleware`)**
- `POST /materials`, `PUT|DELETE /materials/:id`
- `POST /materials/:id/files`, `DELETE /materials/files/:id`
- `course_id` accepted in `AdminCreateStudentInput` / `AdminUpdateStudentInput`

**Instructor (`/api/instructor`, `InstructorMiddleware`)**
- `PUT /schedule/:id` — extended to accept `material_id` / `material_note`
  (currently only accepts `status: cancelled`)

## 10. Frontend

### 10.1 Shared table treatment (note 1)

The screenshot that prompted this note showed `Manajemen Murid` rendering as a
raw unstyled table. Root cause: `.data-table`, `.data-table-container`,
`.table-responsive` and `.glass-card` are defined **only** in
`kursus.component.css` and `mekanisme.component.css`, copy-pasted between the
two. `murid.component.html` uses the identical class names, and Angular's
per-component style encapsulation means they resolve to nothing.

1. Move those rules into global `styles.css`, delete both duplicates. That single
   move fixes `murid`, `instruktur`, `riwayat-absensi` and `whatsapp`, whose
   markup is already table-ready.
2. Harden the shared style: cell padding, column min-widths (the screenshot's
   name/instructor collision), right-aligned numerics, zebra rows, sticky header,
   status pills, horizontal scroll on mobile, dark-mode tokens.
3. Convert the card-based screens — `crm`, `sesi`, `absensi`, `cuti`,
   `riwayat-cuti` — onto the same treatment.

### 10.2 Screens

- `/s/:token` — meeting-number badge per session, next lesson's material,
  collapsible read-ahead list of remaining materials with file links, a 1–5
  rating + comment form on closed sessions, and a "Mulai sesi" action.
- `/dashboard/materi` (new, manager) — curriculum CRUD per course with file
  upload.
- `/dashboard/sesi-murid` — material shown at **start**; notes stay at end.

## 11. New-student WhatsApp welcome

### 11.1 What exists already

`AdminCreateStudent` already calls `SendStudentLink` (`admin_students.go:107`),
which sends a two-line message carrying the `/s/:token` link, and treats failure
as non-fatal — logged, never blocking registration, because the student row is
the source of truth and the link is re-sendable.

This replaces that message's content at creation time with a proper welcome. It
does **not** add a second message: two WhatsApps back to back on signup reads as
spam, so the welcome carries the link itself.

### 11.2 Editable template, not hardcoded copy

Stored in `SystemSettings` under a new key `whatsapp_welcome_template`, managed
on the existing settings surface. The requested wording names a person ("saya
adalah …"), varies by course, and was supplied with a placeholder in it — copy
that is certain to be reworded. Hardcoding it would mean a redeploy for every
edit.

Placeholders, substituted at send time:

| Token | Source |
|---|---|
| `{nama}` | `student.Name` |
| `{kursus}` | course name via `students.course_id`; empty string when unset |
| `{instruktur}` | assigned instructor's `full_name`, falling back to `username` |
| `{link}` | `StudentPageURL(*student.PublicToken)` |

Unknown tokens are left as-is rather than erroring — a typo in the template must
not silence the welcome entirely.

Shipped default (Indonesian, the product's default language). **Revised
2026-09-06** — see the note below on who the message says it is from:

```
Selamat datang di YPA Handayani Kendari, {nama}!
Anda terdaftar pada kursus {kursus}.

Saya Yani, asisten AI dari YPA Handayani. Lewat akun ini saya akan:
• mengingatkan jadwal kelas Anda sebelum sesi dimulai
• mengirim materi dan catatan dari instruktur
• mengabarkan sisa kuota belajar Anda
• menyampaikan hasil penilaian setiap sesi

Instruktur pendamping Anda: {instruktur}.

Simpan QR di atas — tunjukkan ke instruktur setiap kali sesi dimulai.
Halaman belajar Anda:
{link}

Ada yang ingin ditanyakan soal jadwal, materi, atau kuota? Kirim pesan saja di
chat ini kapan saja, nanti saya dan tim YPA Handayani bantu jawab.

Semoga lancar dan sukses belajarnya!
```

**Who the message is from.** The original wording opened with `Saya
{instruktur}` — presenting an automated message as a personal note from a named
member of staff who had not written it and would not see the reply. It now
introduces the automation by name instead. That is more honest, and it is also
clearer for the student: knowing they are talking to an assistant, they ask
about schedules and quota here and save the personal questions for their actual
instructor, who is still named in the message.

`{instruktur}` therefore stays in the placeholder set and stays in the default
wording — as *"Instruktur pendamping Anda"*, a fact about their course rather
than a claim about the sender.

**The invitation to reply is answered by people, not by the bot.** The inbound
webhook logs student replies (visible on the WhatsApp message screen), but
`chatbotDispatch` is defined and never invoked — auto-reply is built and not
wired up. So enabling this notification commits someone to watching inbound
messages. Wording it as *"saya dan tim YPA Handayani bantu jawab"* rather than
promising an instant answer keeps that true either way.

**Length.** The welcome is a `SendsQR` kind, so the template travels as a
WhatsApp *image caption*, which is more tightly limited than a text body. The
shipped default renders to ~730 characters with realistic values; a much longer
one risks being rejected by WAHA (which surfaces as a `failed` row in the
message log, not a silent drop).

### 11.3 Behaviour

- Sent **once**, from `AdminCreateStudent` only.
- `AdminResendStudentLink` and `AdminRotateStudentToken` keep sending the
  existing terse link text. A resend means "I lost the link", not "welcome me
  again", and re-greeting a student mid-course reads as a mistake.
- Failure stays non-fatal and logged, matching the current contract.
- No message is sent when WAHA is unconfigured (`WA() == nil`) or the student
  has no `public_token` / `whatsapp` — the existing guards.
- **The seeder is unaffected**: it inserts students directly via GORM without
  going through `AdminCreateStudent` (see the comment in `main.go`), so seeding
  a demo database never messages anyone.

`RenderWelcomeTemplate(tmpl, vars)` is a pure function, unit-tested — including
the missing-course and unknown-token cases.

## 12. Testing

DB-backed handler tests are impossible for the student tables on sqlite
(CLAUDE.md), so decision logic goes in pure functions in the `sessionrules.go`
style, each unit-tested:

- `NextMeetingNumber(priorClosedCount)`
- `SelectMaterialForMeeting(materials, meetingNumber)`
- `ValidateRating(rating)`
- `CanStudentOpenSession(isActive, remainingQuota, hasOpenForStudent)`
- `AllowedUploadExt(sniffedMime)`
- `RenderWelcomeTemplate(tmpl, vars)`

Frontend: specs for the feedback form and the extended `PublicStudentService`.
Existing suites (32 Angular specs, `go test ./...`) must stay green.
