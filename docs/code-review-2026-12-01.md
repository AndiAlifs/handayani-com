# Code review — whole codebase (2026-12-01)

**Scope:** the whole repository at `a00dcd8` (Go gateway `core/`, FastAPI AI service `backend/`, Angular SPA `frontend/`). There was no branch diff, so every finding is **pre-existing**: none was added by a recent change.
**Effort:** high (recall-oriented). The review focused on public and unauthenticated surfaces, auth, the WhatsApp queue, quota-moving session code and the AI proxy.

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | WhatsApp queue | A message already in the queue is still sent after the recipient opts out | ✅ Fixed |
| 2 | pre-existing | AI service auth | FastAPI falls back to a public, hardcoded JWT secret | ✅ Fixed |
| 3 | pre-existing | Authorization | `POST /api/sessions/:id/analyze` is open to the `employee` role | ✅ Fixed |
| 4 | pre-existing | Config | `AI_SERVICE_URL` set in `.env` is ignored by the AI proxy | ✅ Fixed |
| 5 | pre-existing | Public API | The student feedback comment has no length limit | ✅ Fixed |
| 6 | pre-existing | RAG / chatbot | The knowledge base hardcodes office phone numbers, overriding the configured contact | ✅ Fixed |
| 7 | pre-existing | Quota | A forgotten check-out can use up a student's whole quota and archive them | ⏸ Not fixed (product decision) |
| 8 | pre-existing | Sessions | Any instructor can claim and close another instructor's student-opened session | ⏸ Not fixed (product decision) |
| 9 | nit | Frontend auth | A 401 clears the token but leaves the cached user profile | ✅ Fixed |

Verification after the fixes: `go build ./...`, `go vet ./...` and `go test ./...` (all packages pass); `python -m pytest backend/tests` (210 passed); Angular specs for the interceptor and the student page (33/33 pass).

---

## 1. A queued message is still sent after the recipient opts out

- **File:** [core/handlers/waqueue.go:273](../core/handlers/waqueue.go) (`drainOnce`)
- **Problem:** the opt-out check ran only in `enqueueCtx`, when a message was written to the queue. A message can stay queued for hours: quiet hours, the per-contact daily cap, or a retry backoff. If the recipient replied **STOP** during that time, the worker still delivered the message the next morning. The webhook's comment calls honouring STOP "the strongest ban mitigation available".
- **Failure scenario:** a session reminder is queued at 21:30 and held by quiet hours (21:00–07:00). The student replies STOP at 22:00, and the opt-out is recorded. At 07:00 the worker sends the reminder anyway.
- **Fix:** `drainOnce` checks `honoursOptOut(ctx) && isOptedOut(chatID)` again for each row before sending. A matching row is marked `blocked` (new `markBlocked`, which also drops any image payload), and the worker moves on to the next row. Chatbot and manual sends stay exempt, as they are at enqueue.
- **Test:** `TestMsgDrainOnceBlocksMessageQueuedBeforeOptOut`.

## 2. The FastAPI service falls back to a public, hardcoded JWT secret

- **File:** [backend/app/auth.py:25](../backend/app/auth.py) (`_secret`)
- **Problem:** `os.getenv("JWT_SECRET", "super-secret-key-default")`. The Go gateway refuses to start without `JWT_SECRET` precisely because a compiled-in key is public knowledge. The AI service silently accepted tokens signed with that key.
- **Failure scenario:** the AI deployment is missing the secret, for example through a typo in a Secret key. Anything that can reach `:8081` (another pod, or a port-forward) mints `{"role":"manager"}` with the default key. It can then call `/api/sessions/{id}/analyze`, which overwrites notes and spends LLM budget, or `/api/wa/chat`.
- **Fix:** the fallback is removed. When the secret is unset, `_secret()` raises 503 `JWT_SECRET is not configured`, so the service fails closed. The tests' `conftest.py` now sets the secret explicitly. `compose.yml` and `backend/.env.example` already set it, so local development is unchanged.
- **Test:** `test_decode_token_without_a_configured_secret_fails_closed`.
- **Note:** `compose.yml` still defaults `JWT_SECRET` to `super-secret-key-default` for local runs. That is acceptable for a laptop, but make sure staging and prod never use it (k8s reads it from `handayani-secrets`).

## 3. `POST /api/sessions/:id/analyze` is open to the `employee` role

- **Files:** [core/main.go:491](../core/main.go), [backend/app/routers/sessions.py](../backend/app/routers/sessions.py)
- **Problem:** the route used only `AuthMiddleware`, and the Python side used `require_auth`. Analyze writes `raw_notes` and sets `status='completed'` on the session, and it calls the paid LLM. CLAUDE.md says session writes are manager-only, and the SPA's `/dashboard/sesi` route admits only `manager` and `instructor`. Yet an attendance-only `employee` token could call the endpoint directly, and a test (`test_analyze_accepts_any_role`) locked that behaviour in.
- **Failure scenario:** an employee replays `POST /api/sessions/12/analyze {"rawNotes":"..."}`. The instructor's notes are overwritten, the session is marked completed, and an LLM call is billed.
- **Fix:** a new `auth.RolesMiddleware("manager", "instructor")` gates the route in Go. FastAPI gets a matching `require_roles(...)` dependency as defence in depth. The internal chatbot token, which carries the manager role, is unaffected.
- **Tests:** `TestPplRolesMiddlewareAdmitsListedRolesOnly`, `test_analyze_rejects_employee_before_writing`.

## 4. `AI_SERVICE_URL` set in `.env` is ignored by the AI proxy

- **File:** [core/handlers/aiproxy.go:63](../core/handlers/aiproxy.go)
- **Problem:** `var aiProxy = newAIProxy()` read `AI_SERVICE_URL` during package initialisation. That happens before `main()` calls `godotenv.Load()`. `core/auth/jwt.go` documents this exact trap and resolves its secret lazily, but the proxy did not.
- **Failure scenario:** a developer sets `AI_SERVICE_URL=http://ai-host:8081` only in `core/.env`. Every analyze and RAG request still goes to `http://localhost:8081` and returns 502 `AI service unavailable`.
- **Fix:** the proxy is now built on first use (`currentAIProxy()`, guarded by a mutex). Tests that swap `aiProxy` still work.

## 5. The student feedback comment has no length limit

- **File:** [core/handlers/publicstudentportal.go:253](../core/handlers/publicstudentportal.go) (`PublicStudentSubmitFeedback`)
- **Problem:** this endpoint is reachable by anyone who has unlocked a student page, which needs only the last 4 digits or the full number. The comment was stored as `text` with no size cap, and the whole comment was then sent to the instructor over WhatsApp.
- **Failure scenario:** a script posts a 5 MB comment. The row grows to 5 MB. The `feedback_received` message is larger than WhatsApp accepts, so WAHA rejects it and the queue retries it 3 times.
- **Fix:** `ValidateFeedbackComment` caps comments at 1000 runes, and an over-length comment gets a 400 with an Indonesian message. The request body is capped at 16 KB with `MaxBytesReader`, the comment is trimmed, and the student page's textarea has `maxlength="1000"`.
- **Tests:** `TestValidateFeedbackComment`, plus two new cases in `TestStuPublicStudentSubmitFeedback`.

## 6. The knowledge base hardcodes office phone numbers

- **File:** [backend/app/routers/rag.py:250](../backend/app/routers/rag.py) (`_build_kb`)
- **Problem:** the knowledge-base header said *"Kontak pendaftaran resmi (WhatsApp): 082191927620 dan 082193234971."* as a literal. The contact moved into the Asisten AI settings because "offices change numbers" (`chatbot.go`, `wa_ai.py`). After a manager changes it, the model's grounding document and its system prompt give two different numbers, and the public `/api/rag/knowledge-sync` keeps publishing the old one.
- **Fix:** `_build_kb` reads the configured contact with `load_ai_config(db).contact`. Without stored settings this falls back to the default.
- **Test:** `test_build_kb_uses_the_configured_contact`.

## 7. A forgotten check-out can use up a student's whole quota (not fixed)

- **File:** [core/handlers/instructor.go:318](../core/handlers/instructor.go) (`EndStudentSession`)
- **Problem:** `ValidateSessionTimes`, which enforces the 12-hour cap, runs only when the instructor supplies custom times. A server-clocked session that stays open, for example one a student opened from their page when the instructor never came, is closed with `elapsed = now − check_in`. That figure is capped only by the remaining quota. `MaxSessionHours` exists to prevent exactly this ("wiping the student's paid balance and auto-archiving them"), but the default path skips it.
- **Failure scenario:** a student opens a session on Friday. The instructor taps *Selesai* on Monday. Under the `jam` unit, all 12 remaining hours are deducted and `is_active=false` is set.
- **Why not fixed:** the code's comment says it deliberately keeps over-long sessions closable. Changing this, for example by refusing to close a session longer than 12 hours unless custom times are given, or by capping the deduction at the planned lesson length, changes staff workflow and needs a product decision.

## 8. Any instructor can claim another instructor's student-opened session (not fixed)

- **File:** [core/handlers/instructor.go:276](../core/handlers/instructor.go) (claim path in `EndStudentSession`)
- **Problem:** the claim path adopts any open session with `source='student'` that matches the given `session_id` or `student_id`. It does not require `confirm_substitute`, even though the start path does for a student assigned to someone else. The comment says the claim is "exactly the exception confirm_substitute already covers", but the flag is never checked.
- **Failure scenario:** instructor B posts `/session/end {"student_id": 42, "notes": "..."}` for instructor A's student while that student's self-opened lesson with A is still running. The lesson is closed early, the quota is deducted, and B is recorded as the teacher.
- **Why not fixed:** requiring confirmation means adding a field to the API and a confirm step to the `sesi-murid` UI. That is a product and UX choice, so it is left for you to decide.

## 9. A 401 leaves the cached user profile in place (nit)

- **File:** [frontend/src/app/core/interceptors/auth.interceptor.ts:23](../frontend/src/app/core/interceptors/auth.interceptor.ts)
- **Problem:** on a 401 the interceptor removed `token` but not `handayani_auth_user`. `AuthService` restores that profile into `currentUser` on the next load, so the signed-out user's name and role were still held in memory and storage.
- **Fix:** the interceptor now removes `handayani_auth_user` too, and the spec asserts it.

---

## Reviewed with no finding

- Unlock cookie signing and path scoping, the per-token and per-IP limiters, and the generic 404s (`publicstudent.go`).
- Upload sniffing, the extension allowlist, temp-file-then-rename, and the gated streaming of material files (`materialfiles.go`).
- The webhook's fail-closed HMAC and its insert-as-dedup on `waha_message_id`.
- The quota deduction transaction (`FOR UPDATE`, update only if the session is still open, double-submit returns 409).
- The lead sign-up honeypot, the name/number validation and the serialised open-lead check (`core` runs 1 replica).
- No string-built SQL anywhere in `core/` (only the fixed table-name count in the seeder).
