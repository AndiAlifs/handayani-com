# Code review — whole codebase, twenty-eighth pass (2026-12-07)

**Scope:** the whole repository at `23df782`. This pass covered two WhatsApp files no earlier pass had reviewed, and the screen that drives them:
- session control and the test send (`core/handlers/whatsapp.go`);
- the send module and its contact lookup (`core/handlers/wasend.go`);
- the WhatsApp screen (`frontend/src/app/dashboard/whatsapp/`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Test send | A failed send wipes the typed message and blames WAHA, a queued one is reported as "sent", and any number is accepted | ✅ Fixed |
| 2 | pre-existing | Message log filter | The screen cannot filter for `queued` or `blocked`, the two states of a message that has not gone out | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1229 tests.
- Run against the old code:
  - the new Go test fails, because all four invalid numbers were queued;
  - the three changed test-send specs fail. That run then aborted, because the old screen had no error handler and the injected error escaped it.

---

## 1. The test send misreports and loses work

- **Files:**
  - [core/handlers/whatsapp.go](../core/handlers/whatsapp.go) (`SendTestMessage`)
  - [api.service.ts](../frontend/src/app/core/services/api.service.ts) (`sendTestMessage`)
  - [whatsapp.component.ts](../frontend/src/app/dashboard/whatsapp/whatsapp.component.ts) (`sendTest`)
- **Problem:**
  - `sendTestMessage` swallowed every error into `null`, so the screen could only say "Gagal mengirim — periksa koneksi WAHA" (failed to send, check the WAHA connection).
  - The screen cleared the typed text on failure as well as on success.
  - On success it said "Pesan terkirim." (message sent). The gateway only queues the message. The worker sends it later under the send policy, which may hold it through quiet hours or a pause.
  - The gateway accepted any phone input. A long number overflowed `phone_number` (`varchar(24)`) and came back as "send failed". A short one, or letters, was queued for a chat that cannot exist (`62@c.us`).
- **Failure scenario:**
  1. A manager pastes a long message and a mistyped number.
  2. The send fails, the message is gone from the box, and the screen blames WAHA, which is fine.
  3. Or the number is right but it is 21:00, in quiet hours. The screen says "sent", and the manager tells the customer it is on its way.
- **Fix:**
  - **Gateway:**
    - refuses a number outside 10–15 digits (with the country code) with a 400 that says so;
    - reports a queueing failure as such (500, "Pesan gagal dimasukkan ke antrean", the message could not be queued).
  - **Screen:**
    - shows the gateway's reason and keeps the typed text on failure;
    - on success says the message is in the send queue and its status is in the log.
  - **API:** `sendTestMessage` no longer hides errors. Dashboard writes do not fall back, per CLAUDE.md.
- **Tests:**
  - `TestPass28SendTestMessageChecksTheNumber`
  - Specs: `sends, says it is queued…`, `a failure keeps the typed message and shows the gateway's reason`, `a failure with no reason from the gateway says so plainly`, `propagates a failed test message…`
  - `TestMsgSendTestMessageReportsQueueFailure` and `TestSendTestMessageQueuesWithoutCallingWAHA` now use real-length numbers.

## 2. No way to find messages that have not gone out

- **Files:**
  - [whatsapp.component.html](../frontend/src/app/dashboard/whatsapp/whatsapp.component.html) (status filter)
  - [whatsapp.component.css](../frontend/src/app/dashboard/whatsapp/whatsapp.component.css)
  - [whatsapp.model.ts](../frontend/src/app/core/models/whatsapp.model.ts)
- **Problem:**
  - The gateway accepts `queued` and `blocked` as status filters. Its comment says both must be filterable, because "a message that has not gone out yet is exactly what a manager comes to this screen to find".
  - The screen's filter offered neither.
  - The TypeScript status type left both out.
  - The status pill had no style for them.
- **Fix:**
  - Both are in the filter, the type and the pill styles.
- **Spec:** `the status filter offers queued and blocked…`

---

## Reviewed with no finding

- `ResolveContact`:
  - students first, then staff (whose role becomes the contact type), then leads;
  - an `@lid` sender resolves to nobody rather than to a stranger's name.
- `truncateErrorDetail` cuts on a character boundary to the column's 512.
- Opt-outs suppress automated messages but not a manual send or a chatbot reply, deliberately, and a suppressed message is still logged as `blocked`.
- Session actions (start, stop, restart, logout) answer 502 when WAHA is down, and the screen shows it.

## Noted, not changed

- `syncSession` updates the cache through GORM's `Assign` with a struct, which skips empty fields. After a logout, WAHA reports no phone, but the cached number stays on the screen until a phone is paired again. The status shown is correct.
