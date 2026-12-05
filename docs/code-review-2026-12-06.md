# Code review — whole codebase, second pass (2026-12-06)

**Scope:** the whole repository at `130b653` (after the 2026-12-01 fixes). This pass looked at areas the first review did not cover: database connection setup, staff login, payroll, WhatsApp connection settings, the RAG instructor feed, account management and the SPA's token handling. There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Database | A URL-form `DATABASE_URL`, as Kubernetes uses, gets an escaped TimeZone that breaks every connection | ✅ Fixed |
| 2 | pre-existing | WhatsApp settings | The saved WAHA API key is sent to any host a manager types in | ✅ Fixed |
| 3 | pre-existing | Payroll | Every manager can read and write all employees' NIK, NPWP, bank and salary data | ✅ Fixed |
| 4 | pre-existing | Staff login | No limit on failed logins, and response time reveals which usernames exist | ✅ Fixed |
| 5 | pre-existing | RAG / chatbot | The public knowledge base lists instructors a manager has hidden | ✅ Fixed |
| 6 | pre-existing | Accounts | A demoted super admin keeps the flag and regains full power if promoted again | ✅ Fixed |
| 7 | pre-existing | Auth | A JWT stays valid after its user is deleted, demoted or has their password reset | ⏸ Not fixed (needs a design decision) |
| 8 | nit | Frontend auth | The SPA decodes JWTs with `atob()`, which cannot read base64url | ✅ Fixed |
| 9 | nit | Tests | A queue test fails every night between 00:00 and 01:00 | ✅ Fixed |

Verification after the fixes: `go build ./...`, `go vet ./...` and `go test ./...` (all packages pass); `python -m pytest backend/tests` (211 passed); the full Angular suite (1217/1217 pass).

---

## 1. A URL-form `DATABASE_URL` gets an escaped TimeZone that breaks every connection

- **File:** [core/database/db.go:73](../core/database/db.go) (`withTimeZone`)
- **Problem:** for a `postgres://` DSN the session zone was appended as `TimeZone=` + `url.QueryEscape("Asia/Makassar")`, which produces `Asia%2FMakassar`. gorm's postgres driver (v1.6.0) reads the zone from the raw DSN with a regex and does not URL-decode it. It then sets `"Asia%2FMakassar"` as the Postgres `timezone` runtime parameter and passes it to `time.LoadLocation`, and both reject it.
- **Failure scenario:** the Kubernetes manifests pass CloudNativePG's `uri` as `DATABASE_URL` to the `core` container and its migrate init container. Every connection attempt fails, so the init container crashes and the gateway never becomes ready. Compose is unaffected because it uses the keyword DSN.
- **Fix:** append the zone unescaped (`TimeZone=Asia/Makassar`); a `/` is legal in a query string and pgx parses it fine.
- **Test:** `TestPplWithTimeZoneSurvivesDriverParsing` runs the driver's own regex and `time.LoadLocation` over the output. The existing expectations are updated.

## 2. The saved WAHA API key is sent to any host a manager types in

- **File:** [core/handlers/whatsappconfig.go:251](../core/handlers/whatsappconfig.go) (`TestWhatsAppConfig`), also [line 200](../core/handlers/whatsappconfig.go) (`UpdateWhatsAppConfig`)
- **Problem:** a blank API-key box means "keep the saved key", and both the probe and the save attached that key to whatever `baseUrl` came in the request. One existing test (`TestMsgTestWhatsAppConfigProbesCandidate`) expected exactly that.
- **Failure scenario:** any manager, not just a super admin, posts `/api/admin/whatsapp/config/test {"baseUrl":"https://attacker.example"}`. The server sends `X-Api-Key: <WAHA key>` to the attacker's host. Saving a new host the same way makes the live client send the key, and every outbound message, to that host.
- **Fix:** the key is bound to its origin (scheme and host, case-insensitive; `sameWAHost`). A probe of a different host with a blank key box sends no key at all. Saving a different host while a key is set returns 400 *"Host WAHA berubah — masukkan ulang API key untuk host baru"*, so the key has to be entered again for the new host.
- **Tests:** `TestMsgTestWhatsAppConfigNeverSendsStoredKeyToAnotherHost`, `TestMsgUpdateWhatsAppConfigRequiresKeyForNewHost`. The probe test now uses a same-host setup.

## 3. Every manager can read and write all employees' payroll data

- **File:** [core/handlers/payroll_routes.go:21](../core/handlers/payroll_routes.go)
- **Problem:** `/api/payroll/*` was gated only by `ManagerMiddleware`, and none of its handlers scope by office. The employee screens restrict a branch manager to their own offices with `managerScopesUser`; payroll had no such check.
- **Failure scenario:** a branch manager calls `GET /api/payroll/employees` and receives every employee's NIK, NPWP, bank account and BPJS numbers. `POST /api/payroll/employees/:id/compensation` can rewrite anyone's salary.
- **Fix:** a new `superAdminMiddleware()` admits only a manager whose account is a super admin. It reads the flag from the database, so revoking it takes effect at once. No SPA screen calls these endpoints yet, so no UI is affected.
- **Test:** `TestEmployeeProfile_requiresSuperAdmin`. The payroll test DB now seeds a super admin (id 1) and a branch manager (id 2).

## 4. No limit on failed staff logins, and timing reveals usernames

- **File:** [core/handlers/auth.go:33](../core/handlers/auth.go) (`Login`)
- **Problem:** `POST /api/login` can mint a manager token, yet it had no attempt limit. An unknown username also returned before running bcrypt, so it answered measurably faster than a wrong password.
- **Failure scenario:** a script tries a password list against `admin` as fast as bcrypt allows. Separately, response times separate real usernames from fake ones.
- **Fix:** 20 failed attempts per client IP per 15 minutes, after which the endpoint returns 429. Only failures count, as in the student login, so an office behind one NAT address is not locked out by its own successful logins. An unknown username now runs a dummy bcrypt comparison so it takes the same time as a wrong password.
- **Test:** `TestPplLoginThrottlesFailuresPerIP`.
- **Note:** the limit is per IP, so `TRUSTED_PROXIES` must be set correctly behind the Ingress, as it already must be for the public endpoints.

## 5. The public knowledge base lists instructors a manager has hidden

- **Files:** [backend/app/routers/rag.py:188](../backend/app/routers/rag.py), `core/handlers/admin_students.go` (`AdminListInstructors`)
- **Problem:** the RAG sync reads `/api/admin/instructors` with a manager service account. That endpoint returns every instructor, including those whose profile says `is_public = false`. The landing page hides them, but the public `/api/rag/knowledge-sync` and the chatbot did not.
- **Fix:** `AdminListInstructors` now returns `is_public`, using the landing page's rule that no profile means public. `rag.py` skips rows where it is `false`; a missing flag from an older gateway still counts as public.
- **Tests:** `TestStuAdminListInstructors` (flag present and correct), `test_instructor_chunks_skip_hidden_instructors`.

## 6. A demoted super admin keeps the flag

- **File:** [core/handlers/admin.go:434](../core/handlers/admin.go) (`UpdateEmployee`)
- **Problem:** changing a super admin's role to `employee` or `instructor` left `is_super_admin = true`.
- **Failure scenario:** a super admin demotes someone, and months later a different super admin promotes them back to manager. They get full super-admin power again (all offices, role changes, payroll) without anyone granting it.
- **Fix:** any role change away from `manager` also clears `IsSuperAdmin`.
- **Test:** `TestPplUpdateEmployeeDemotionClearsSuperAdmin`.

## 7. A JWT stays valid after its user is deleted, demoted or has their password reset (not fixed)

- **File:** [core/auth/jwt.go:88](../core/auth/jwt.go) (`AuthMiddleware`)
- **Problem:** the middleware trusts the `role` claim in the token without checking the user's current state. A "remember me" token lasts 7 days.
- **Failure scenario:** a manager is dismissed and their account deleted, or demoted to employee. Their existing token keeps full manager access until it expires. A password reset after a leak does not end an attacker's session either.
- **Why not fixed:** the fix is either a per-request user lookup or a `token_version` column checked in the middleware. Both change the `auth` package's contract and its tests, add a query to every request, and need a decision about caching. Recommended approach: add `users.token_version`, increment it on delete, role change and password change, put it in the claims, and compare it in `AuthMiddleware` with a short-lived cache.

## 8. The SPA decodes JWTs with `atob()`, which cannot read base64url (nit)

- **File:** [frontend/src/app/core/services/auth.service.ts:79](../frontend/src/app/core/services/auth.service.ts) (`isTokenExpired`)
- **Problem:** JWT segments are base64url (`-` and `_`, no padding), but `atob()` reads only standard base64. A payload whose encoding contains `-` or `_` throws, and the code then treats the token as expired, logging the user out immediately. The gateway's current claims happen not to produce those characters, so nobody has hit this yet; it would start the moment a claim does.
- **Fix:** convert base64url to standard base64 and add the padding before calling `atob()`.
- **Test:** `accepts a base64url-encoded payload with - or _ and no padding`.

## 9. A queue test fails every night between 00:00 and 01:00 (nit)

- **File:** [core/handlers/cov_msg_queue_test.go:116](../core/handlers/cov_msg_queue_test.go) (`TestMsgDrainOnceDefersCappedContactOnly`)
- **Problem:** the test seeds an earlier send at "now minus 1 hour". In the first hour of the day that lands on yesterday, so it doesn't count toward today's per-contact cap and the assertion fails. It failed during this review, at 00:40.
- **Fix:** the test clock is kept at least 2 hours after midnight.

---

## Reviewed with no finding

- `isDuplicateKey`: the generic 23505 fallback is documented as safe only for single-unique-index tables, and both current callers qualify.
- Office management and settings writes are gated on `IsSuperAdmin` or office assignment.
- `UpdateEmployee` already stops a manager from editing another manager or changing roles.
