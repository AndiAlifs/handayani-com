# Code review — whole codebase, ninth pass (2026-12-07)

**Scope:** the whole repository at `a719459`. This pass covered:
- the WhatsApp connection settings, message log and QR scan in the gateway;
- the AI service's auth and WhatsApp reply path;
- the Angular `ApiService` and the dashboard screens that call it.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Sessions screen | A failed AI analysis is shown as a locally invented one, as if it had saved | ✅ Fixed |
| 2 | pre-existing | WhatsApp screen | A failed Start/Stop/Restart/Logout shows the bundled "STOPPED" status, as if it had worked | ✅ Fixed |
| 3 | nit | WhatsApp screen | A message log that cannot be loaded shows "Belum ada pesan" | ✅ Fixed |

Verification:
- `ng test` (headless Chrome): 1219 passed.
- The new specs could not be run against the old components, because they read the new `analyzeError`, `actionError` and `logError` fields. Each one asserts the opposite of what the old fallback returned.
- Not checked in a browser: the dashboard needs a signed-in session against a running gateway and Postgres, which this machine does not have.
- No Go or Python file changed.

---

## 1. A failed analysis looks saved

- **Files:**
  - [frontend/src/app/core/services/api.service.ts](../frontend/src/app/core/services/api.service.ts) (`analyzeSession`)
  - [frontend/src/app/dashboard/sesi/sesi.component.ts](../frontend/src/app/dashboard/sesi/sesi.component.ts) (`submitNotes`)
- **Problem:** `POST /api/sessions/{id}/analyze` writes the notes, sets the session to `completed` and stores the analysis. On any error, `analyzeSession` returned `mockAnalyze`, a canned analysis built in the browser. The screen put it in the list as if it had been saved.
- **Failure scenarios:**
  - The AI service is down (the gateway answers 502). The instructor sees "completed" with strengths and weaknesses, closes the dialog, and on reload the session is still `scheduled` with no notes.
  - With the fifth review's fix, an instructor who opens another instructor's session gets a 403. They saw an invented analysis instead of the refusal.
- **Convention:** this breaks CLAUDE.md: "**Dashboard writes do NOT echo** … an echoed payload made a failed save look successful and then vanish on reload".
- **Fix:**
  - No fallback.
  - The screen shows the gateway's `error` or the AI service's `detail`, and keeps the typed notes. `mockAnalyze` is gone.
- **Specs:**
  - `propagates a failure instead of inventing an analysis` (ApiService)
  - `submitNotes shows why a failed analysis did not save and keeps the notes` (SesiComponent)

## 2. A failed WhatsApp action looks done

- **Files:**
  - [frontend/src/app/core/services/api.service.ts](../frontend/src/app/core/services/api.service.ts) (`startWhatsApp`, `stopWhatsApp`, `restartWhatsApp`, `logoutWhatsApp`)
  - [frontend/src/app/dashboard/whatsapp/whatsapp.component.ts](../frontend/src/app/dashboard/whatsapp/whatsapp.component.ts) (`runAction`)
- **Problem:** each action caught its error and returned `MOCK_WHATSAPP_STATUS`, whose status is `STOPPED`. The badge then showed that.
- **Failure scenario:** a manager presses Logout to unlink a lost phone, and WAHA is unreachable. The badge goes to "Terputus" (disconnected), so the manager believes the phone is unlinked while the session is still paired.
- **Fix:**
  - The actions have no fallback.
  - A failure shows the error under the buttons and re-reads the real status.
  - The status read itself keeps its offline fallback.
- **Specs:**
  - `<action> propagates a failure` (ApiService)
  - `a failed action shows the error and re-reads the real status` (WhatsappComponent)

## 3. An unreadable message log looks empty (nit)

- **Files:** the same two (`getMessageLog`, `loadMessages`, `loadMore`).
- **Problem:** the fallback was an empty array, so a gateway error read as "Belum ada pesan" (no messages yet). A failed "load more" also turned paging off for good.
- **Fix:**
  - The log shows "Gagal memuat log pesan" (could not load the message log) instead.
  - A failed "load more" keeps the rows already shown and can be retried.
- **Specs:**
  - `propagates a failure rather than showing an empty log`
  - `a log that cannot be read says so instead of "Belum ada pesan"`
  - The real-ApiService contract test now expects the error.

---

## Reviewed with no finding

- WhatsApp connection settings:
  - a stored API key is never sent to a different host, on save or on the connection test;
  - secrets are never returned to the browser.
- Message log: filters outside the whitelist are dropped, lengths are capped, and the search uses the `LOWER(..) LIKE LOWER(..)` form.
- QR scan: a read-only lookup with no side effects, and it reports the substitute flag.
- AI service auth: no fallback secret, and a malformed `user_id` claim is a 401. `/api/wa/chat` is not proxied by the gateway, so only the gateway can reach it.
- The chatbot reply path: every provider or parse error falls back to the canned reply and is recorded.
