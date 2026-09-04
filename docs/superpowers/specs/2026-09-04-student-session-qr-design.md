# Student Session Capture via QR — Design

Date: 2026-09-04
Status: Implemented (bugs 4 and 6 deferred)

## Problem

Instructors need to open a student's learning session by scanning a QR code the
student presents, instead of identifying the student by hand.

The backend for student sessions already exists and works:

- `student_sessions` table (`core/models/instructor.go`) — `check_in_time`,
  `check_out_time`, `deducted_hours`, lat/long, notes.
- `POST /api/instructor/session/start`, `POST /session/end`,
  `GET /session/active` (`core/main.go:155`).
- Starting a session auto-completes the matching `learning_plans` row; ending it
  deducts hours from `students.remaining_quota_hours` and archives the student at
  zero (`core/handlers/instructor.go:107`).

What does **not** exist is any UI for it. `insStartSession`, `insEndSession`,
`insActiveSession`, `insGetStudents` and `insGetSchedule` are defined in
`frontend/src/app/core/services/attendance.service.ts:105` with **zero callers**.
`/dashboard/sesi` is the unrelated CRM/AI `sessions` screen.

So this work is not "replace a student picker with a scan". It is: build the
instructor session UI for the first time, with scan as its primary entry point,
plus a student-facing page that carries the QR.

## Decisions

| Decision | Choice | Rationale |
|---|---|---|
| What the scan proves | Fast, error-free identification — not anti-fraud | No rotating tokens, no student-device-online requirement. A static code is sufficient and far simpler. |
| How the student carries the QR | A web page, link delivered over WhatsApp | Always current; no printing; extends naturally to quota and history. |
| Scans per lesson | Check-in only | The instructor ends the session with the existing flow, which already supports notes and time correction. |
| Page content | QR + name + remaining quota + session history + next lesson | Full self-service; cuts inbound "how many hours do I have left" traffic to the office. |
| Payload design | Separate page token + short scan code (approach B) | The short code is human-typable, giving a fallback when the camera fails; a leaked page link can be rotated without reissuing QRs. |
| Cross-instructor scan | Allow, warn, and flag the record | A substitute covering illness must not be blocked at the roadside, but the exception has to be reviewable. |
| Admin UI | API only for v1 | Consistent with how students are already created (API only). An admin students screen is separate work. |

## Non-goals

- Anti-fraud guarantees. A forwarded screenshot of a student's QR would let an
  instructor open that student's session without them present. Accepted: the
  chosen purpose is identification, not verification.
- Scan on check-out.
- An admin students screen, or routing the five orphaned dashboard components
  (`absensi`, `cuti`, `kehadiran-tim`, `riwayat-absensi`, `riwayat-cuti`).
- Changes to `/api/sessions` (the CRM/AI `sessions` table). Untouched.

## Prerequisites

1. **A public HTTPS domain.** Non-negotiable, for two independent reasons:
   `getUserMedia` (camera) requires a secure context, so the scanner cannot work
   over plain HTTP on a LAN address; and the WhatsApp link must resolve on the
   student's phone. Today everything is HTTP: nginx listens on `:80`, the SPA is
   published on host `:4200`, and `apiBaseUrl` is `http://localhost:8080`.
2. **`/s/:token` (SPA) and `/api/public/*` (gateway) must resolve on that same
   hostname** — it is what goes into the WhatsApp message. Today the SPA and API
   are separate origins; TLS termination should front both.
3. **New env var `PUBLIC_BASE_URL=https://<domain>`** — the gateway composes the
   link from it. Fail fast at boot when unset, matching `JWT_SECRET`
   (`core/main.go:26`).

## Migration runner

Three of the fixes below, plus the token backfill, need DDL that GORM's
`AutoMigrate` cannot express: stored generated columns, unique indexes over
expressions, and data backfills.

Add `core/database/migrations.go` — an ordered list of named, idempotent steps,
each guarded by an `information_schema` check so restarts are safe. Run it
immediately after the `AutoMigrate` block in `core/main.go:33` and before
`seed.RunAll()`.

Without this, constraints can only be expressed as advisory Go checks — which is
the direct cause of bugs 3 and 6 below.

## Data model

### `students` (Go-owned, AutoMigrated)

```go
PublicToken *string `gorm:"type:varchar(32);uniqueIndex" json:"-"`
QRCode      *string `gorm:"type:varchar(16);uniqueIndex" json:"-"`
```

Pointers, not plain strings: AutoMigrate adds the column to existing rows as
empty, and a `uniqueIndex` over many empty-string values fails to build. MySQL
permits multiple NULLs in a unique index, so nullable columns migrate cleanly and
are filled by backfill.

`json:"-"` on both — tokens never appear in `GET /api/admin/students` or
`/api/instructor/students`, so no list response can leak every student's page in
one request.

- `public_token` — 22 chars base62 from `crypto/rand` (~131 bits). Unguessable;
  this plus the gate is the page's entire protection.
- `qr_code` — 8 chars from a Crockford-style base32 alphabet with `I L O U 0 1`
  removed, so nothing is ambiguous when read off a screen and typed. ~10^12
  combinations; collisions retried on the unique-index violation. It is not a
  public secret and needn't be: resolving it requires an authenticated
  instructor.
- `qr_code` is **permanent by design**. Only `public_token` rotates. That is what
  makes screenshots and printouts valid forever, and is the offline story.

**Backfill**: idempotent migration step filling any student whose token is NULL.
Covers existing rows and any inserted outside the API.

### `student_sessions`

```go
AssignedInstructorID *uint `json:"assigned_instructor_id"`
```

Who the student was *assigned* to at scan time, alongside the existing
`instructor_id` (who actually taught). The substitute case is then
`assigned_instructor_id != instructor_id` — no boolean to keep in sync, and it
stays accurate after the student is later reassigned.

**Known report change**: `AdminGetInstructorLoad` counts `sessions_this_month` by
`instructor_id` (`core/handlers/admin_students.go:704`), so substitutes are now
credited for lessons they actually taught. Judged correct; recorded because it
changes an existing report.

## API surface

JSON naming: CLAUDE.md mandates camelCase, but that rule covers the *content*
structs in `models/knowledge.go` that mirror the Angular models. The instructor
module (`models.Student`, `models.StudentSession`) is snake_case throughout.
These endpoints belong to that module and follow it.

### Public — new `/api/public/*` group, outside `AuthMiddleware`

**`GET /api/public/students/:token`** — looked up by `public_token`.

```json
{ "name": "...", "qr_code": "K7M4RQP2", "instructor_name": "...",
  "remaining_quota_hours": 6.5, "total_quota_hours": 10, "is_active": true,
  "next_lesson": { "scheduled_date": "2026-09-06", "start_time": "08:00", "end_time": "10:00" },
  "sessions": [ { "check_in_time": "...", "check_out_time": "...", "deducted_hours": 2 } ] }
```

- Completed sessions only (`check_out_time IS NOT NULL`), newest first, capped at
  50 — an unauthenticated endpoint must not return unbounded rows.
- Generic 404 on any miss, so it cannot distinguish a bad token from an archived
  student.
- Deliberately omitted: `whatsapp`, and `meeting_point`. The student knows their
  own pickup spot, and it is the one field where a forwarded link becomes "named
  person, this place, this time."

**`GET /api/public/students/:token/qr.png`** — server-rendered via
`github.com/skip2/go-qrcode`. No frontend dependency, and reusable if the QR is
later sent as a WhatsApp image. PNG rather than SVG: `go-qrcode` emits PNG, and
a raster QR is what a camera reads anyway — SVG would mean a second dependency
for no gain. Encodes the bare 8-char code, not a URL: low module density scans
faster off a phone screen at an awkward angle.

**Gate** — last 4 digits of the student's own WhatsApp number.

- Pre-unlock the endpoint returns only
  `{"name_masked": "Bud* S*******", "gate": "whatsapp_last4"}`.
- `POST /api/public/students/:token/unlock` with `{"last4":"1234"}` returns the
  full payload plus an HMAC-signed cookie over the token so reloads don't
  re-prompt: 12-hour TTL, `HttpOnly`, `Secure`, `SameSite=Lax`, path-scoped to
  that student's endpoint so one unlocked link never unlocks another.
- Attempts limited to 5 per token per hour. Four digits is 10^4, so the limiter
  is what makes this meaningful, not the secret.
- Chosen over a password because students never picked a credential, the office
  already holds the number, and it adds no support burden.

**Rate limiting** on all of `/api/public/*`: in-process per-IP token bucket
(~30/min). Less about the token, which isn't brute-forcible, than about not
leaving an unauthenticated MySQL-hitting endpoint unthrottled. Requires Gin's
`SetTrustedProxies` to be set once TLS terminates in front, or every request
appears to originate from the proxy.

### Instructor — existing `/api/instructor` group

**`GET /api/instructor/scan/:code`** — resolves a scanned or typed code to a
confirmation payload, **creating nothing**.

```json
{ "student": { "id": 12, "name": "...", "remaining_quota_hours": 6.5, "is_active": true },
  "assigned_instructor": { "id": 4, "full_name": "..." },
  "is_substitute": true,
  "today_plan": { "start_time": "08:00", "end_time": "10:00" },
  "blockers": ["quota_exhausted"],
  "active_session": null }
```

The scan is a **lookup, not a write**. A scan that immediately opened a session
would turn every misfire — wrong QR in frame, double tap, a card accidentally in
view — into a real quota-affecting record needing admin cleanup.

`blockers` previews the three conditions the start endpoint already enforces
(`core/handlers/instructor.go:122`): `student_inactive`, `quota_exhausted`,
`instructor_has_active_session`. The confirm screen explains the problem before
the instructor commits, rather than surfacing a 400 after. 404 on unknown code.

**`POST /api/instructor/session/start`** — extended, not replaced.

- Accepts either `student_id` (existing path) or `qr_code`; exactly one.
- Cross-instructor: look the student up regardless of assignment, set
  `instructor_id` = scanner, `assigned_instructor_id` = the assigned instructor.
  Still rejects inactive students and exhausted quota.
- Requires explicit `confirm_substitute: true` on a cross-instructor start, so a
  substitute session cannot exist without the instructor having seen the warning.
  This applies to both entry paths, `qr_code` and `student_id` — the picker must
  not become a way around the confirmation.

**Admin**: `GET /api/admin/students/:id/link` (URL + code, to copy or read out),
`POST /api/admin/students/:id/resend-link`,
`POST /api/admin/students/:id/rotate-token` (regenerates `public_token` only —
the QR survives, so a leaked link costs nothing to fix).

`AdminCreateStudent` generates both values and sends the link to
`student.whatsapp` via `WAClient.SendText` (`core/waha/client.go:112`). A send
failure logs and continues: the student row is the source of truth and the link
is re-sendable; failing creation over a WhatsApp hiccup would be worse.

## Frontend

### Public student page — `/s/:token`

Registered outside `authGuard` and outside `DashboardLayoutComponent` — no
navbar, no sidebar. Lazy-loaded, matching the convention where only `/` is eager.

**It must not use `ApiService`.** That is where the mock-data fallback lives, and
a student seeing fabricated quota numbers because the gateway was down is worse
than seeing an error. Use a dedicated `PublicStudentService` with no
`catchError` fallback; failures render an explicit retry state.

`authInterceptor` must skip `/api/public/*`, so a staff member opening a student
link does not send their JWT to a public endpoint.

Layout, ordered for a phone held one-handed:

1. QR, near-full viewport width, **always on white with padding** regardless of
   theme. A dark-mode-inverted QR does not scan, and a missing quiet zone often
   doesn't either.
2. Name, and the 8-char code in large monospace — what the instructor types when
   the camera fails.
3. Remaining quota as the headline number (`6,5 dari 10 jam`).
4. Next lesson, date and time.
5. Session history, collapsed.

**Offline**: prompt the student to screenshot the QR — valid forever, since
`qr_code` never rotates. Additionally cache the last successful payload in
`localStorage` and render it with a "data from your last visit" notice on network
failure. This is the answer to the roadside-signal risk inherent in a web page.

All strings via ngx-translate into `frontend/public/i18n/{id,en}.json`.

### Instructor session screen — `/dashboard/sesi-murid`

Indonesian path per convention, and deliberately not `sesi` — that is the CRM/AI
screen. Two unrelated concepts are both called "sessions" in this codebase
(`/api/sessions` for CRM/AI, `/api/instructor/session/*` for quota); the route
name must not deepen that.

States:

1. **Idle** — primary "Scan QR Murid", plus "Masukkan kode" and a student picker
   as second and third fallbacks (the picker uses the already-written, currently
   uncalled `insStudents`).
2. **Scanning** — viewfinder.
3. **Confirm** — the `scan/:code` payload: name, remaining quota, today's plan,
   substitute warning when `is_substitute`, and `blockers` rendered as the reason
   the start button is disabled.
4. **Active** — elapsed time ticking, "Selesaikan Sesi" then notes and optional
   time correction. On load, `GET /session/active` restores this state, so
   closing the browser mid-lesson does not orphan the session.

**Scanner**:

- Primary: native `BarcodeDetector({formats:['qr_code']})` — zero bundle cost,
  present on Chrome/Android.
- Fallback: absent on iOS Safari and desktop Firefox. Bundle `jsQR` (~15KB, no
  deps; `@zxing/browser` is overkill for one format), loaded via dynamic
  `import()` so Android instructors never download it.
- `getUserMedia({video:{facingMode:'environment'}})`, with distinct messages for
  permission denied, no camera, and insecure context. The manual-code path stays
  reachable behind all three.
- Stop the media track on destroy and on leaving the scanning state, or the
  camera indicator stays lit and drains battery.

**Service**: extend `attendance.service.ts` with `insScan(code)` and loosen
`insStartSession`'s signature, which currently mandates `student_id`,
`latitude`, and `longitude` — all three change.

## Bug fixes folded into this work

Found while reading the existing code. These four are included because the scan
flow touches all of them directly. Numbering follows discovery order, so the
folded-in set is 1, 2, 3, 5 and the deferred set is 4, 6.

### 1. Session start rejects phones without GPS

`core/handlers/instructor.go:29` — `binding:"required"` on a `float64` rejects the
zero value, so `0/0` returns 400. Latent today (nothing calls the endpoint);
**blocking the moment there is a UI** — any instructor with location denied could
never start a session.

Fix: drop `required` on the coordinates and treat `0/0` as "no GPS", matching
`ClockIn` (`core/handlers/attendance.go:113`). Keep the sentinel rather than
switching to `*float64`: pointers are more honest, but attendance already uses
the sentinel and one convention beats two.

### 2. Unbounded custom times, and a ledger that does not reconcile

Two defects in `EndStudentSession`:

- `custom_check_in_time` / `custom_check_out_time` are unbounded and unordered.
  A mistyped date burns the student's entire remaining balance and archives them
  (`core/handlers/instructor.go:227`). A reversed pair records a silent 0-hour
  session that still marks the learning plan completed.
- `deducted_hours` is stored as computed while the quota deduction is clamped at
  zero (`core/handlers/instructor.go:220`). A 20-hour session against a 6-hour
  balance stores 20 and takes 6, and `AdminGetStudentSessions` sums
  `deducted_hours` into `total_hours` (`core/handlers/admin_students.go:319`),
  which can then exceed `total_quota_hours`.

Fix: load the student first, then validate `checkOut.After(checkIn)`, a 12-hour
maximum duration, and no future check-out beyond a 5-minute skew. Cap `deducted`
at `student.RemainingQuotaHours` so `sum(deducted_hours) == total - remaining`
always holds. If true elapsed time is wanted for disputes, add an `elapsed_hours`
column rather than overloading `deducted_hours`.

### 3. Duplicate open sessions can lock an instructor out

`core/handlers/instructor.go:132` — the active-session guard is `Count` then
`Create`, with no transaction or unique index. Two rapid requests both count zero
and both insert. `EndStudentSession` then closes only the newest (`First`,
ordered `check_in_time DESC`), leaving the older open forever — and
`StartStudentSession` refuses while any session is open, so the instructor is
stuck. Scanning invites exactly the rapid repeat taps that trigger this.

Fix — make the constraint authoritative. MySQL 8 has no partial indexes, but a
stored generated column gives the same result. `deleted_at` must be in the
expression, since `StudentSession` soft-deletes via `InstructorBase`:

```sql
ALTER TABLE student_sessions
  ADD COLUMN open_instructor_id BIGINT UNSIGNED
    GENERATED ALWAYS AS (IF(check_out_time IS NULL AND deleted_at IS NULL, instructor_id, NULL)) STORED,
  ADD UNIQUE KEY uniq_open_session_per_instructor (open_instructor_id);
```

Then drop the `Count` pre-check as the decider and translate the duplicate-key
error into the existing message. Keep a cheap read for the friendly path.

Also add `POST /api/admin/sessions/:id/force-close`. Recovery currently depends
on a UI happening to pass `session_id`, which is too fragile for a state that
blocks an instructor's whole day.

### 5. `normalizeWhatsApp` mangles `00`-prefixed numbers

`core/handlers/instructor.go:369` — `00628123...` becomes `620628123...`: the
leading zero is read as a local prefix. It matters more now, because a mangled
number means the student never receives their page link.

Fix: strip to digits (which also handles `(0812) 3456-7890`), then
`TrimPrefix("00")` before applying the local-zero rule. Add length validation at
the API boundary (`62` plus 9 to 12 digits) so a bad number fails at registration
rather than silently at send time.

## Bug fixes deferred to separate work

### 4. Bulk scheduling over-plans past quota

`core/handlers/admin_students.go:611` — `maxByQuota` counts only the dates the
current call would create, ignoring existing future `planned` rows, so repeated
calls schedule more hours than the student paid for. `AdminCreateLearningPlan`
has no quota check at all.

Fix: extract `availableQuotaHours(studentID) = remaining - sum(future planned
hours)` and call it from both handlers. `start_time`/`end_time` are varchar, so
sum durations in Go rather than SQL. Widest blast radius of the six; unrelated to
scanning.

### 6. Clock-in duplicate guard is racy

`core/handlers/attendance.go:43` — same count-then-insert pattern, no unique
index. `Attendance` has no soft-delete, so it is simpler:

```sql
ALTER TABLE attendances
  ADD COLUMN clock_in_date DATE GENERATED ALWAYS AS (DATE(clock_in_time)) STORED,
  ADD UNIQUE KEY uniq_attendance_per_day (user_id, clock_in_date);
```

Translate the duplicate-key error into the existing 409
(`core/handlers/attendance.go:52`). Separately add `Order("clock_in_time DESC")`
to the `First` calls in `ClockOut` and `GetTodayAttendance`, which currently rely
on incidental primary-key order.

## Sequencing

This spec is larger than one sitting; the implementation plan should phase it.

| Step | Contents | Why here |
|---|---|---|
| 1 | Migration runner | Bug 3 needs it, and so does the token backfill |
| 2 | Data model, token generation, backfill, bug fixes 1, 2, 3, 5 | Backend correctness before anything depends on it |
| 3 | Public endpoints, QR rendering, gate, rate limiting | The student page's whole backend |
| 4 | `GET /instructor/scan/:code`, extended `session/start` | The scan path's backend |
| 5 | Public student page `/s/:token` | First user-visible surface; testable on its own |
| 6 | Instructor screen `/dashboard/sesi-murid` | Depends on steps 4 and 5 existing to test against |
| 7 | WhatsApp link on create, resend, rotate | Needs `PUBLIC_BASE_URL` and a working page |

Deployment prerequisites (HTTPS domain, `PUBLIC_BASE_URL`) must land before step 5
can be field-tested, though steps 1 to 4 are testable without them.

Bugs 4 and 6 are a separate follow-up branch.

## Testing

CLAUDE.md states the Go service has no test suite, but `aiclient_test.go`,
`chatbot_test.go`, `whatsapp_test.go` and four `payroll_*_test.go` exist. Follow
those patterns, and correct CLAUDE.md as part of this work.

**Go**

- Token generation: alphabet excludes `I L O U 0 1`, correct lengths, retry on
  collision.
- `normalizeWhatsApp` table test: `62`-prefixed, `0`-prefixed, `00`-prefixed,
  bare `8`, and punctuated inputs.
- Custom-time validation bounds, and `sum(deducted_hours) == total - remaining`.
- `scan/:code` blockers and the substitute path.
- Migration idempotency: running the runner twice is a no-op.

**Frontend** (Karma + Jasmine, specs beside source)

- `PublicStudentService`: an error **propagates** rather than resolving to mock
  data. This test guards the invariant most likely to be broken later by someone
  making the service "consistent" with `ApiService`.
- Scanner: feature-detection branches, camera-denied state, manual-code path.

**Field check, once, before rollout**

Whether a QR on a phone screen actually scans through a car window in daylight.
Glare and screen brightness are the realistic failure mode, and no unit test will
reveal it.

## Risks

- **A forwarded WhatsApp link exposes a named student's balance, history and next
  lesson time.** Mitigated by the last-4 gate and the attempt limiter, not
  eliminated. Accepted given the chosen page scope.
- **A screenshot of a student's QR is a bearer token for opening their session.**
  Inherent to the "identification, not verification" decision. If this ever
  matters, the upgrade path is a rotating code on the page, which is why the scan
  code is a separate column from the page token.
- **The page needs signal.** Mitigated by the screenshot story and the
  `localStorage` cache, both of which rely on `qr_code` being permanent.
- **The SPA is well behind the Go gateway** — no admin students UI, and five
  dashboard components unreachable. This feature adds two surfaces to a dashboard
  with several already missing, which may surface expectations about the others.
