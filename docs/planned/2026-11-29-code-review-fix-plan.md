# Project-wide code review — fix plan (2026-11-29)

Scope: the whole repo at `396298e` (the MySQL → Postgres move, not yet pushed) plus
the uncommitted work in progress. Four read-only reviews ran in parallel — the
Postgres migration, Go security, Go business logic, and Angular + the Python AI
service — and the serious findings were re-checked in the code before going in
here. 49 raw findings became 43 fixes and 5 decisions after merging duplicates.

Go and Python test suites pass on the current code; none of the bugs below is
caught by them (several are pinned *as correct* by a test that mocks the wrong
shape — those tests change with the fix).

**Coordination.** The running *Kubernetes deployment recommendation* session has
uncommitted edits to `compose.yml`, `core/main.go`, `core/database/migrations.go`,
`core/database/leader.go`, `core/handlers/aiproxy.go`, `core/seed/*`, the
Dockerfiles, nginx, `deploy/` and `.github/`. Items marked **[k8s]** touch those
files: hand them to that session or do them after it commits. Everything else is
in files nobody else is editing.

Sizes: **S** ≈ one file, under an hour · **M** ≈ a few files plus tests · **L** ≈ a design change.

---

## 0. Before the Postgres / Kubernetes release ships

| # | Problem | Where | Fix | Size |
|---|---|---|---|---|
| 0.1 | **The gateway cannot connect with a URL-form `DATABASE_URL`.** `withTimeZone` appends `TimeZone=Asia%2FMakassar`; the gorm postgres driver reads it with a regex without decoding, `time.LoadLocation` fails, every connection fails. The k8s manifests use exactly that form, so the migrate init container crash-loops. Compose is fine (keyword DSN). A test asserts the broken string. *Verified.* | `core/database/db.go:68`, `cov_people_db_test.go:89` | Append `TimeZone=Asia/Makassar` unescaped; test that the driver's regex capture loads as a location. | S |
| 0.2 | **Known default secrets are accepted.** Compose defaults `JWT_SECRET=super-secret-key-default`, `WAHA_HMAC_KEY`, `WAHA_API_KEY`; the gateway only refuses an *empty* secret, and the AI service falls back to the same default. Anyone can sign a manager token for user 1 (the seeded super admin), forge student unlock cookies, and forge WAHA webhooks (fake STOPs, bot replies to any number). *Verified.* | `compose.yml:74,101,130,166`, `core/main.go:146`, `backend/app/auth.py:18,28` | Refuse to start on a secret under 32 bytes or equal to a known default (Go and Python); `${VAR:?}` in compose; don't publish :8080 / :3000. **[k8s]** for compose/main.go. | S |
| 0.3 | **Imported MySQL data leaves sequences behind**, and the duplicate-key fallback then reports every PK collision as "already clocked in" / "session still active". Only matters if production data is imported without resetting sequences. | `core/seed/content.go:54`, `core/handlers/dupkey.go:44` | After migrations, `setval(pg_get_serial_sequence(t,'id'), max(id))` for every serial/identity table; make the fallback require `ConstraintName == indexName`. **[k8s]** for the migration step. | M |

## 1. Security

| # | Problem | Where | Fix | Size |
|---|---|---|---|---|
| 1.1 | **No login rate limit.** `/api/login` is outside the rate-limited group: unlimited password guessing against the fixed `admin` username (min length 6), bcrypt CPU exhaustion, username enumeration by timing. *Verified.* | `core/handlers/auth.go:27-45`, `main.go:234` | Per-IP and per-username failure limiters inside `Login` (reuse `attemptLimiter`), dummy bcrypt compare for unknown users, body cap. | S |
| 1.2 | **Payroll ignores office scope.** Any manager — including one scoped to a single office — reads every employee's NIK, NPWP, bank account and salary, and can rewrite anyone's bank account. *Verified.* | `core/handlers/payroll_employees.go`, `payroll_components.go` | `managerScopesUser` on every `:id`/`userId`, office-filtered lists, managers' and super admins' profiles super-admin-only. | M |
| 1.3 | **WhatsApp config leaks the WAHA API key and allows SSRF.** "Test connection" merges the stored key into a candidate URL the caller chooses, so the gateway sends the real key to `attacker.tld`; saving redirects all outbound messages; private/link-local hosts reachable, upstream body echoed. *Verified.* | `core/handlers/whatsappconfig.go:168-221` | Super-admin only (check in the handler); never send a stored key to a host other than the stored one; block private ranges; don't echo bodies. | M |
| 1.4 | **Any logged-in user can run and overwrite AI session analysis** (writes `raw_notes`, forces `status='completed'`, spends Gemini quota) and read every CRM session. A test asserts employees get 200. | `core/main.go:460-464`, `backend/app/routers/sessions.py:88` | Managers, plus instructors on their own sessions only; refuse cancelled sessions. Role check in Python now; route middleware **[k8s]**. | S |
| 1.5 | **Tokens are trusted until expiry.** A demoted, deleted or password-reset user keeps access up to 7 days; demotion doesn't clear `is_super_admin`. | `core/auth/jwt.go:84-101`, `admin.go:424` | Load the user in `AuthMiddleware` (short cache), use the DB role, add a token-version claim; clear `is_super_admin` when the role isn't manager. | M |
| 1.6 | **The public knowledge sync publishes instructors a manager hid** (name, office, login username as fallback); it reads the admin list with a manager service account. | `backend/app/routers/rag.py:269,299` | Read the public schedule endpoint instead; drop the username fallback (and the AI service's manager password with it). | S |
| 1.7 | **No body size limits or server timeouts** on anonymous JSON routes (login, student login, unlock, feedback); feedback comment unbounded and forwarded over WhatsApp. | `core/main.go:83-87`, `publicstudentportal.go:263` | Global ~64 KB cap (raised on uploads), `ReadTimeout`/`IdleTimeout`, comment length cap. **[k8s]** for main.go. | S |
| 1.8 | **Unlock limiter can be grown without bound**: entries are stored per token string before the token is validated. | `core/handlers/publicstudent.go:421` | Reject tokens not matching the token format before touching the limiter; hard cap on entries. | S |
| 1.9 | `TRUSTED_PROXIES=172.16.0.0/12` trusts the Docker bridge gateway, so a spoofed `X-Forwarded-For` can bypass every per-IP limit via the published port. *Possible.* | `compose.yml:95` | Trust only the web container; don't publish core. **[k8s]** | S |

## 2. Student quota and sessions (money)

| # | Problem | Where | Fix | Size |
|---|---|---|---|---|
| 2.1 | **A student can be charged twice for one lesson.** A student-opened session is filed under instructor A; a substitute B scans the QR and opens a second session (only the instructor's own open session is checked). Both get the same meeting number; both closes deduct. *Verified.* | `core/handlers/instructor.go:179-191`, `scan.go:79-90` | On start, check the student's open session: adopt a student-opened one (under the student-row lock), else refuse; add the blocker to `ScanBlockers`; partial unique index on `student_sessions(student_id) WHERE check_out_time IS NULL`. | M |
| 2.2 | **Hours students are billed from whenever the session was opened.** A student can open a session at 08:00 for a 13:00 lesson and pay 7 hours; a forgotten session closed next day takes the whole balance and archives them. The 12-hour cap only applies to custom times, which the UI never sends. | `core/handlers/publicstudentportal.go:131-163`, `instructor.go:315-344` | Students can't open a session long before today's lesson; a server-clocked close beyond the lesson length + margin (or `MaxSessionHours`) asks for the real times instead. | M |
| 2.3 | **Starting a session completes every lesson planned that day.** The 13:00 lesson is marked done at 08:00: stops reserving quota, gets no reminder, loses its material. | `instructor.go:233-236`, `publicstudentportal.go:181-184` | Complete only the plan `applyPlannedMaterial` picked, by id. | S |
| 2.4 | **Archiving leaves future lessons booked**: reminders still go out, slots stay blocked, the instructor's daily schedule lists them. | `admin_students.go` (archive), `instructor.go:384`, `notify.go:292,367` | Cancel lessons from today on when archiving (both paths); filter `students.is_active` in reminder and schedule queries. | S |
| 2.5 | **Admin force-close can wipe a real deduction** (full-row save, no "still open" condition) and a never-taught force-closed session still shifts every later meeting number. | `admin_students.go:1359-1376` | Conditional update on `check_out_time IS NULL`; leave zero-deduction force-closed sessions out of the meeting count. | S |
| 2.6 | **Top-up doesn't grow the total** (total 10 / remaining 2 topped to 12 shows 0 used), and quota adjust, token rotation and the instructor material update still save the whole student/plan row from a stale read. | `admin_students.go:421-429`, `studentqr.go:89,145`, `instructor.go:527` | Add the increase to the total; column-scoped updates. | S |

## 3. WhatsApp delivery

| # | Problem | Where | Fix | Size |
|---|---|---|---|---|
| 3.1 | **STOP isn't checked at send time.** Messages held by quiet hours, the per-contact cap or a retry still go out after the person opts out. *Verified.* | `core/handlers/wasend.go:216`, `waqueue.go:313-353` | Re-check `isOptedOut` before sending; on opt-out, mark that number's queued rows `blocked`. | S |
| 3.2 | **An outage over ~6 minutes permanently fails the whole queue** (3 attempts, 2/4-minute backoff, no requeue) — contradicting "the queue sends it once the session is back". *Verified.* | `waqueue.go:359-377` | While the client is missing or the session isn't WORKING, hold the queue without counting attempts. | S |
| 3.3 | **Two senders during a rolling deploy** can send the same row twice: the worker lock is released before the old pod's workers stop, and rows aren't claimed atomically. | `core/database/leader.go`, `main.go:101-109`, `waqueue.go:253` | Stop workers via ctx and release the lock after they exit; `UPDATE … SET status='sending' WHERE id=? AND status='queued'` before sending. **[k8s]** for leader/main. | M |
| 3.4 | Worker lock can outlive a dead node by ~2 h (server-side TCP keepalive). *Possible.* | `leader.go:75,112` (uncommitted) | `SET idle_session_timeout` on the lock connection, or cluster keepalive settings. **[k8s]** | S |
| 3.5 | Delivery receipts applied out of order: a late "delivered" overwrites "read"; a regressed row stops counting against rate limits. | `whatsapp_webhook.go:63-75` | Only move status forward. | S |
| 3.6 | Time-sensitive messages never expire: the 06:00 daily schedule sits inside the default 21:00–07:00 quiet hours; early reminders arrive after the lesson; a restart near the schedule minute skips the day. | `notify.go:361,408`, `notifications.go:149,219`, `waqueue.go:106` | `expires_at` on reminders/schedules; default the schedule after quiet hours; a "sent for date" marker instead of an exact-minute match. | M |

## 4. Attendance and staff

| # | Problem | Where | Fix | Size |
|---|---|---|---|---|
| 4.1 | **Lateness is only computed inside an office radius**: deny GPS (0,0) or clock in from elsewhere at 09:40 → `approved`, not late, counted on time. | `core/handlers/attendance.go:122-194` | Lateness from the employee's office regardless of location; off-radius / no-location clock-ins `pending`. | S |
| 4.2 | Clock-out after midnight fails ("belum clock-in hari ini"); the row stays open forever. | `attendance.go:254-272` | Close the latest open row from the last ~24 h. | S |
| 4.3 | Deleting an instructor (or employee) who only substituted, or whose students were reassigned, orphans their sessions and lessons. | `instructors.go:513-551`, `admin.go:465-538` | Also refuse when sessions or lessons reference them. | S |

## 5. Angular

| # | Problem | Where | Fix | Size |
|---|---|---|---|---|
| 5.1 | **A failed AI analysis shows a made-up one**: `analyzeSession` falls back to a mock on any error, the card flips to completed, nothing saved, notes gone on reload. *Verified.* | `core/services/api.service.ts:291-295`, `dashboard/sesi/sesi.component.ts:255` | No fallback; show `e.error.error ?? e.error.detail`. (Goes with 1.4.) | S |
| 5.2 | **Non-managers see sample CRM numbers on the Overview** (CRM is manager-only → 403 → mock fallback). *Verified.* | `dashboard/overview/overview.component.ts:31-38` | Admin read without fallback and hide CRM stats for other roles, or land non-managers elsewhere. | S |
| 5.3 | **Attendance screen never shows today's status**: it stores the `{data}` wrapper, which is always truthy. The spec mocks a flat object. *Verified.* | `dashboard/absensi/absensi.component.ts:21`, its spec | `r?.data ?? null`; fix the spec. | S |
| 5.4 | Material files open as a plain link without the auth header → 401 in the new tab. | `dashboard/materi/materi.component.html:58` | Fetch as a blob through HttpClient, open an object URL. | S |
| 5.5 | WhatsApp Stop/Logout/test-send hide errors (mock status "STOPPED" while WAHA still runs; send reason lost). | `api.service.ts:306-339`, `whatsapp.component.ts` | Raw requests, keep previous status on error, show the reason. | S |
| 5.6 | Instructor's Sesi list filtered by display name (rename hides history; same-name instructors see each other's). | `dashboard/sesi/sesi.component.ts:88` | Filter on `instructorId === user.id`. | S |
| 5.7 | Scan screen offered to managers, but every `/api/instructor/*` call is instructor-only. | `app.routes.ts:63`, `dashboard-layout.component.ts:62` | Route + menu for instructors only. | S |
| 5.8 | Retrying a failed course-image upload creates a duplicate course. | `dashboard/kursus/kursus.component.ts:158-187` | Switch to edit mode once the create succeeds. | S |
| 5.9 | Course form's category list can silently be sample data. | `kursus.component.ts:50` | `getCourseCategoriesForAdmin()`. | S |
| 5.10 | Flipping the AI on/off switch discards unsaved persona/model edits. | `notifikasi/asisten-ai/asisten-ai.component.ts` | Update only the enabled flag on toggle. | S |

## 6. Python AI service

| # | Problem | Where | Fix | Size |
|---|---|---|---|---|
| 6.1 | The offline stub (driving-specific, with a "top-up 3 sesi" upsell) is saved as a real analysis whenever Gemini is unconfigured or fails — also for sewing/computer courses. | `backend/app/ai.py:75,104`, `routers/sessions.py:94-109` | Report the fallback; save notes only (or 503) and leave `ai_*` unwritten. *Decision below.* | S |
| 6.2 | A DB connection stays open in a transaction during the Gemini call, which has no timeout; a slow model plus a burst of WhatsApp messages can exhaust workers and shared Postgres connections. *Likely.* | `routers/sessions.py:90`, `whatsapp_ai.py:118`, `wa_ai.py:82`, `ai.py:81` | Finish reads and commit before the model call; set a client timeout. | S |

## 7. Postgres — low

| # | Problem | Where | Fix | Size |
|---|---|---|---|---|
| 7.1 | `courses.updated_at` trigger fires on no-op updates (Save without edits, category re-render), so the RAG sync reports unchanged courses as changed. | `migrations/0001_baseline.sql:38` | New `0002` migration with `WHEN (OLD.* IS DISTINCT FROM NEW.*)`; never edit 0001. | S |
| 7.2 | Schedule save fails if one request repeats a (day, slot) — Postgres can't upsert the same row twice. API-only today. | `instructors.go:610` | Dedupe rows before the upsert. | S |
| 7.3 | Old pods fail one query per connection after a migration adds a column (pgx cached `SELECT *` plans). *Possible.* | `database/db.go:26` | `default_query_exec_mode=exec`, or accept as transient. | S |
| 7.4 | Category names now match case-sensitively; imported case-variant rows lose their unit (billed by the clock). Import-only. | `quotaunits.go:116`, `coursecategories.go:356`, `seed/categories.go:52` | Normalise on import, or `LOWER()` + unique index on `lower(name)`. | S |

---

## Decisions needed from you

1. **Student page login by phone number alone** skips the last-4 gate entirely; with the page open anyone can start a session that blocks the instructor and costs the student quota. Add a WhatsApp OTP? (L)
2. **Any instructor can open/close a session for any student by id** (substitute flow) without the QR. Require the QR when the student isn't theirs? (S)
3. **Stub analysis (6.1):** save the notes only, or answer 503 so the screen says the AI is unavailable?
4. **Is `http://43.163.107.154` the live site?** CORS allows it with credentials; passwords, tokens and unlock cookies would travel in cleartext. Move to HTTPS only.
5. **Curriculum `is_active default:true`** (found last round): drop the model default (changes the live column) or keep the handler workaround?

## Suggested order

1. **Now, by the k8s session or right after it commits:** 0.1, 0.2, 0.3, 1.7, 1.9, 3.3, 3.4 — they're in its files and gate its release.
2. **Now, in parallel (disjoint files):**
   - Security in handlers: 1.1, 1.2, 1.3, 1.8 + Python 1.4 (role check), 1.6, 0.2 (Python half).
   - Quota: 2.1–2.6 (needs a `0002` migration for the partial index — agree the number with the k8s session).
   - WhatsApp: 3.1, 3.2, 3.5, 3.6.
   - Attendance: 4.1–4.3.
   - Angular: 5.1–5.10.
   - Python: 6.1, 6.2.
3. **Then:** 1.5 (touches the auth middleware every route uses), section 7, and the decisions.

Every fix ships with a test that fails without it; the suites keep their coverage (Go 99%, Angular 100%/99.7%, Python 100%).
