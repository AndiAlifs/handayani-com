# Code review — whole codebase, forty-fourth pass (2026-12-07)

**Scope:** the whole repository at `50cc7db`. This pass covered:
- the frontend's `WhatsAppEventsService` (the dashboard's SSE reader), `RevealDirective` and `IconComponent`, which no earlier pass had reviewed;
- the Batas Kirim (send limits) screen (`frontend/src/app/dashboard/notifikasi/batas-kirim/`), which had not had a review of its own;
- the gateway code behind it: `GetSendPolicy`, `UpdateSendPolicy` and the opt-out list in `core/handlers/wapolicy.go`, and the queue worker's policy read in `waqueue.go`.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | WhatsApp queue | When the send-policy read fails, the worker uses the defaults, which are unpaused, so a manager's pause lets messages out | ✅ Fixed |
| 2 | pre-existing | Send limits | When the policy read fails, the screen shows the defaults as the settings, and the pause switch then writes them over every tuned limit | ✅ Fixed |
| 3 | pre-existing | Send limits | A failed pause leaves the switch flipped; a successful one discards limits typed but not yet saved | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1245 tests.
- Run against the old code, all four new tests fail:
  - `UpdateSendPolicy` answered 200 and saved the defaults;
  - the paused worker did not hold;
  - the switch stayed flipped after a failed save;
  - an unsaved `maxPerDay` of 25 went back to 50.

---

## 1. A failed read releases a paused queue

- **File:** [core/handlers/waqueue.go](../core/handlers/waqueue.go) (`readSendPolicy`, `drainOnce`)
- **Problem:**
  - `loadSendPolicy` answered every failed read with `defaultSendPolicy()`, which has `Paused: false`.
  - The worker reads the policy on every pass. A pass whose policy read failed, but whose queue read worked, sent the next due message.
  - The quiet hours come from the same row, so a pass like that also used the default window in place of the one the manager configured.
- **Failure scenario:**
  1. During a ban scare the manager pauses all sending, which is what the switch is for.
  2. A brief database stutter fails one policy read.
  3. A message goes out anyway, to a number WhatsApp may already be watching.
- **Fix:**
  - New `readSendPolicy` tells "no row" (the defaults) apart from a failed read (an error).
  - On a failed read the worker logs it and idles; it sends nothing that pass.
  - `loadSendPolicy` keeps the old fallback, but only the send-paused gauge uses it now.
- **Test:** `TestPass44PausedQueueStaysHeldWhenThePolicyIsUnreadable`

## 2. A failed read resets the tuned limits

- **File:** [core/handlers/wapolicy.go](../core/handlers/wapolicy.go) (`GetSendPolicy`, `UpdateSendPolicy`)
- **Problem:** this is the same pattern as pass 41's WhatsApp settings. `UpdateSendPolicy` applies the request to the stored row it read. The pause switch sends `{paused}` alone, so when the read failed, the defaults stood in for the other nine fields and were saved.
- **Failure scenario:**
  1. A manager has lowered the daily cap to 40 and moved the quiet hours.
  2. They press pause while the database stutters.
  3. The row is saved with the defaults: a cap of 300 and quiet hours of 21:00–07:00. Nothing on the screen says the limits changed.
- **Fix:** both endpoints answer 500 "Gagal memuat batas pengiriman" (could not load the send limits) and write nothing.
- **Test:** `TestPass44FailedPolicyReadDoesNotResetTheLimits`

## 3. The pause switch misreports, and pausing discards edits

- **Files:**
  - [batas-kirim.component.ts](../frontend/src/app/dashboard/notifikasi/batas-kirim/batas-kirim.component.ts) (`togglePause`, `persist`, `applyPause`)
  - [batas-kirim.component.html](../frontend/src/app/dashboard/notifikasi/batas-kirim/batas-kirim.component.html)
- **Problem:**
  - **The switch after a failure:** the browser flips the checkbox on click. When the save failed, nothing Angular binds to had changed, so Angular never set it back, and the switch showed "paused" while sending went on.
  - **Unsaved edits:** after a successful pause, the re-read replaced the whole draft, so numbers the manager had typed but not saved were silently discarded. The status refresh deliberately leaves the draft alone; the pause path did not.
- **Fix:**
  - A failed pause puts the switch back to match the policy.
  - A pause-only save updates the status and the draft's pause flag, and leaves the rest of the draft as the manager has it.
- **Specs:**
  - `a failed pause puts the switch back where the policy is`
  - `pausing keeps the numbers being edited`

---

## Reviewed with no finding

- **`WhatsAppEventsService`:**
  - it reads the SSE stream with `fetch`, so the JWT stays in a header and out of access logs;
  - frames are split on blank lines, with the trailing partial kept;
  - multi-byte UTF-8 split across chunks is decoded correctly;
  - keep-alive comments and unknown event types are skipped;
  - unsubscribing aborts the request without reporting an error.
- **`RevealDirective`:** an element tall enough never to reach the 12% threshold still reveals, because the observer also fires when the element starts intersecting at all. Reduced motion and a missing `IntersectionObserver` show the content at once.
- **`IconComponent`:** the gateway refuses category icons outside `allowedCategoryIcons`, which mirrors `IconName`, so the landing page cannot get an icon it renders as nothing.

## Noted, not changed

- **The opt-out list:**
  - `ListOptOuts` ignores its read error and returns at most 500 rows, newest first. A failed read shows "no opt-outs", although the screen's `optOutCount` comes from a separate count.
  - Removing an opt-out lets the system message that number again. It has no confirmation prompt.
- **Clearing a field:** a number field left blank is sent as `null`, which the gateway reads as "unchanged". The save reports success, and the old value comes back on the re-read.
