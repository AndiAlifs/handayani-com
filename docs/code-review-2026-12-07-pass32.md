# Code review — whole codebase, thirty-second pass (2026-12-07)

**Scope:** the whole repository at `ca0b450`. This pass covered screens no earlier pass had reviewed, and the gateway code behind them:
- the manager approvals screen (`frontend/src/app/dashboard/persetujuan/`);
- the employee leave screens (`cuti/`, `riwayat-cuti/`) and `core/handlers/leave.go`;
- the student login (`frontend/src/app/public/student-login/`);
- the token lookup shared by every public student endpoint (`core/handlers/publicstudent.go`, `publicstudentportal.go`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Public student endpoints | A failed database read is answered 404 "page not found", which the student page treats as a retired link: it says to ask for a new link and deletes the offline QR | ✅ Fixed |
| 2 | pre-existing | Student login | A failed read is answered "number not found" and charged to the caller's IP, so an outage locks a whole NAT out | ✅ Fixed |
| 3 | pre-existing | Student login screen | Every error says "number not found"; Enter sends a second request while one is in flight | ✅ Fixed |
| 4 | pre-existing | Leave request | A reason of only spaces is accepted, and the reason has no length limit | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1236 tests.
- Run against the old code:
  - all three new Go tests fail, as does the changed `TestStuPublicStudentLogin`;
  - the two new login specs fail.

---

## 1. A failed read looks like a retired link

- **Files:**
  - [core/handlers/publicstudent.go](../core/handlers/publicstudent.go) (new `studentForToken`, `lookupStudentByToken`)
  - [core/handlers/publicstudentportal.go](../core/handlers/publicstudentportal.go) (`unlockedStudent`)
- **Problem:**
  - `findStudentByToken` returned `false` for any error. Every caller answered 404 "Halaman tidak ditemukan" (page not found). The callers are the page, the unlock, the QR image, and, through `unlockedStudent`, every write and file download.
  - The student page reads a 404 as a retired link. It says "this link is no longer valid, contact the office", and since pass 31 it also deletes the copy kept for offline use.
- **Failure scenario:**
  1. The database restarts for a minute.
  2. Every student who opens their page in that minute is told their link is dead.
  3. Their phone discards the saved page with its QR. Students who were told to rely on it offline lose it.
- **Fix:**
  - `studentForToken` answers 404 only for `gorm.ErrRecordNotFound`.
  - A failed read gets 503 "Halaman sedang tidak dapat dimuat" (the page cannot be loaded right now).
  - The page then shows its cached copy, and the unlock says to check the connection.
  - `findStudentByToken` keeps its signature for its tests.
- **Test:** `TestPass32AFailedTokenLookupIsNotAMissingPage` (page, unlock, QR and session start, with failed reads injected).

## 2. A login during an outage locks out the whole NAT

- **File:** [core/handlers/publicstudent.go](../core/handlers/publicstudent.go) (`PublicStudentLogin`)
- **Problem:**
  - `err != nil || len(students) == 0` gave one answer to both cases: 401 "Nomor WhatsApp tidak ditemukan" (WhatsApp number not found), plus `loginLimiter.fail(ip)`.
  - The limiter charges only failures so that a school's or a carrier's NAT, with many students behind one address, is not locked out. An outage turned every login into a charged failure.
- **Failure scenario:**
  1. The database is down for two minutes during the morning rush at a school.
  2. Every student there is told their number is unknown.
  3. The school's shared IP spends its budget, and stays locked out after the database is back.
- **Fix:** a failed read answers 503 and is not charged. Only a lookup that ran and found nobody counts as a failed guess.
- **Tests:**
  - `TestPass32LoginOutageIsNotChargedToTheIP`
  - `TestStuPublicStudentLogin` now expects 503 for its injected failure.

## 3. The login screen blames the number for everything

- **Files:**
  - [student-login.component.ts](../frontend/src/app/public/student-login/student-login.component.ts)
  - [student-login.component.html](../frontend/src/app/public/student-login/student-login.component.html)
- **Problem:**
  - Every error except 429 showed "Nomor WhatsApp tidak ditemukan" (WhatsApp number not found), so a registered student went to ask the office why.
  - `(keyup.enter)` calls `submit()` directly, and the disabled button does not stop it. A second Enter sent a second login.
- **Fix:**
  - 400 or 401 → not found.
  - 429 → too many attempts.
  - Anything else → a new `STUDENT_LOGIN.FAILED` (check your connection and try again), in both languages.
  - `submit()` ignores calls while a request is in flight.
- **Specs:**
  - `does not call the number unknown when the server is down`
  - `sends one request while one is in flight (Enter bypasses the disabled button)`

## 4. Leave reason: blank allowed, no limit

- **Files:**
  - [core/handlers/leave.go](../core/handlers/leave.go) (`CreateLeaveRequest`)
  - [cuti.component.html](../frontend/src/app/dashboard/cuti/cuti.component.html)
- **Problem:**
  - `binding:"required"` accepts `"   "`, which reached the approving manager as an empty cell.
  - The `text` column took a reason of any length.
- **Fix:**
  - The reason is trimmed and must not be blank.
  - It is limited to 1000 characters, and the textarea has the same `maxlength`.
- **Test:** `TestPass32LeaveReasonIsTrimmedRequiredAndBounded`

---

## Reviewed with no finding

- **Approvals screen:**
  - one decision at a time (`busyKey`);
  - rejecting asks for confirmation;
  - a failed decision re-reads the list, since someone else may have decided first;
  - leave dates are read from the calendar date the gateway sent, not shifted by the browser's zone.
- **Gateway leave decisions** are conditional on the request still being pending, are office-scoped, and refuse a manager's own request (pass 25).
- **Leave dates** are `date` columns. `GetTodayLeave` compares a local-midnight parameter that Postgres reads as a date, so the WITA day is the one used.
- **The history screen's** `date` pipe shows the right day in every Indonesian zone: Postgres dates arrive as UTC midnight.

## Noted, not changed

- The leave overlap check is check-then-insert. Two simultaneous submissions from two tabs can both pass. Nothing downstream counts leave days, so a duplicate only shows twice in the approvals queue.
- The unlock limiter charges a request before the lookup, so a failed read during an unlock attempt still uses one of that token's hourly attempts.
