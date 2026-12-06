# Code review — whole codebase, thirty-first pass (2026-12-07)

**Scope:** the whole repository at `037dd53`. This pass covered the public student page, which no earlier pass had reviewed:
- `frontend/src/app/public/student-page/` (component, template, `PublicStudentService`);
- the gateway handlers behind it (`core/handlers/publicstudent.go`, `publicstudentportal.go`), read to see which status means what.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | WhatsApp gate | Every failed unlock says "Nomor tidak cocok" (number doesn't match): an outage, a server error, a retired link | ✅ Fixed |
| 2 | pre-existing | Writes after the unlock expires | Rating or starting a session after the 12-hour unlock ran out fails with no way forward | ✅ Fixed |
| 3 | pre-existing | Already rated | A 409 says "already rated" but never reloads, despite the comment, so the form keeps offering a send that will be refused | ✅ Fixed |
| 4 | pre-existing | Offline cache | A retired link's page (name, QR, quota) stays in the device's storage | ✅ Fixed |

Verification:
- Frontend: `ng test` (headless Chrome) passes 1234 tests.
- Run against the old component and template, six of the new or changed specs fail.

---

## 1. Every failed unlock blames the number

- **Files:**
  - [student-page.component.ts](../frontend/src/app/public/student-page/student-page.component.ts) (`unlock`)
  - [student-page.component.html](../frontend/src/app/public/student-page/student-page.component.html)
- **Problem:**
  - `unlock()` answered `429` with "too many attempts" and everything else with `wrong_number`.
  - The gateway refuses a wrong number with `401`. It answers `404` for a retired link, and an outage is `0` or `5xx`.
- **Failure scenario:**
  1. A student types the right four digits while the gateway is restarting.
  2. The page says "Nomor tidak cocok. Coba lagi." (number doesn't match, try again).
  3. They retype it until they doubt their own number, or until the office has retired the link. A retired link also said "wrong number" forever.
- **Fix:**
  - `400` or `401` → wrong number.
  - `429` → too many attempts.
  - `404` → the existing "this link is no longer valid, contact the office" message, with the gate removed.
  - Anything else → a new `STUDENT_PAGE.UNLOCK_FAILED` (check your connection and try again), in both languages.
- **Specs:**
  - `does not blame the number for an outage`
  - `says a retired link is no longer valid instead of asking for the number again`

## 2. Writes after the unlock expires lead nowhere

- **File:** [student-page.component.ts](../frontend/src/app/public/student-page/student-page.component.ts) (`submitRating`, `startSession`)
- **Problem:**
  - The unlock cookie lasts 12 hours (`unlockTTL`). After that, every write answers `401` ("Sesi Anda berakhir, buka ulang halaman", your session has ended, reopen the page).
  - Rating showed "Gagal mengirim penilaian" (failed to send the rating) and kept the form open, so every retry failed the same way.
  - Starting a session showed the raw message, so the student had to reload by hand.
- **Fix:** a `401` from either write reloads the page. The gateway then answers with the gate, the student enters their digits, and the page is back.
- **Specs:**
  - `reloads into the gate when the unlock has expired`
  - `reloads into the gate when the unlock expired before the rating was sent`

## 3. "Already rated" never reloads

- **Files:**
  - [student-page.component.ts](../frontend/src/app/public/student-page/student-page.component.ts) (`submitRating`)
  - [student-page.component.html](../frontend/src/app/public/student-page/student-page.component.html) (rating form)
- **Problem:**
  - The 409 branch's comment said "reload rather than leaving the form open on stale state", but the code only set the message.
  - The history still showed the session as unrated.
  - The form kept its stars and send button, so every further send was refused with another 409.
- **Fix:**
  - A 409 keeps the message and reloads the page, so the history shows the rating that exists.
  - The form shows its stars, comment box and send button only while the session can still be rated. The message and the cancel button stay.
- **Spec:** `says when the session was already rated, and reloads to show that rating`

## 4. A retired link's page stays on the device

- **File:** [student-page.component.ts](../frontend/src/app/public/student-page/student-page.component.ts) (`load`, `unlock`, new `dropCache`)
- **Problem:**
  - The page caches the last payload in `localStorage` for offline use: name, QR code, quota and history.
  - When the office retires a link (the reason to do so is usually that it leaked), the gateway answers `404`.
  - The page stopped showing the data but left the cached copy where it was.
- **Fix:**
  - A `404`, on load or on unlock, removes that token's cached page.
  - An expired unlock (the gate coming back) does **not**. The gate returns every 12 hours, and dropping the cache then would defeat the offline QR the page tells students to rely on.
- **Specs:**
  - `says not found for a 404 even with a cached page` (now also checks the cache is gone)
  - `keeps the cached page when the unlock has merely expired (the gate is back)`

Also: a successful load now clears any gate left on screen. Before, after a 401 reload and an unlock, both the gate and the page could have shown.

---

## Reviewed with no finding

- `PublicStudentService` never substitutes data. Every error reaches the component, as CLAUDE.md requires for this page.
- File links are gated by the server: by the unlock cookie and by the file's material belonging to this student's course.
- The unlock cookie is path-scoped to the token, `HttpOnly`, `SameSite=Lax`, and HMAC-signed with an expiry.
- The gateway throttles unlocks before any lookup.
- Feedback is scoped to the student's own session. Submit-once is enforced by the unique index, not by a pre-check.
- `startSession` has an in-flight guard.
