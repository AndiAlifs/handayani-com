# Code review — whole codebase, forty-fifth pass (2026-12-07)

**Scope:** the whole repository at `82f1446`. This pass followed the WhatsApp opt-out ("berhenti berlangganan") path end to end, finishing what pass 44 noted:
- the opt-out check at enqueue (`enqueueCtx`) and again at send time (`drainOnce`);
- the manager endpoints `ListOptOuts`, `CreateOptOut` and `DeleteOptOut`;
- the opt-out list on the Batas Kirim (send limits) screen.

The Asisten AI screen, planned for this pass, was not reached.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | WhatsApp queue | When the opt-out check's read fails, it answers "not opted out", so the worker sends to someone who replied STOP | ✅ Fixed |
| 2 | pre-existing | Opt-out list | A failed read is shown as "nobody has unsubscribed" | ✅ Fixed |
| 3 | pre-existing | Opt-out list | Re-enabling a number takes one click, with no confirmation | ✅ Fixed |
| 4 | pre-existing | Opt-out list | A typed number or note longer than its column fails as a bare "Gagal menyimpan" (could not save) | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1247 tests.
- Run against the old code, the new tests fail:
  - the worker sent to an opted-out number (`wait = 1s`, its after-send pause);
  - the list answered 200 `{"data":null}`;
  - a 25-digit number was stored;
  - the specs need `optOutsError`, and on the old component the removal went through without asking.

---

## 1. A failed read is taken for consent

- **Files:**
  - [core/handlers/wasend.go](../core/handlers/wasend.go) (`readOptOut`, `enqueueCtx`)
  - [core/handlers/waqueue.go](../core/handlers/waqueue.go) (`drainOnce`)
- **Problem:**
  - `isOptedOut` discarded `Count`'s error, and a failed read left the count at 0, which reads as "not opted out".
  - The worker's check just before sending exists so that someone who replies STOP while a message is queued never gets it. With a failed read, that check let the message out.
- **Failure scenario:**
  1. A student replies STOP at 20:55.
  2. Their reminder sits in the queue through quiet hours.
  3. At 07:00 the database stutters on the opt-out read, and the reminder is sent anyway.
  4. That is a message to someone who asked not to be contacted, which is exactly the kind of report that gets the WhatsApp number banned.
- **Fix:**
  - `readOptOut` returns the error.
  - **At send time**, a failed read holds the pass: nothing is sent, and the message stays queued.
  - **At enqueue**, a failed read queues the message as usual, and the worker's check decides before anything is sent. It is not marked "blocked", which would lose a message to someone who never opted out.
- **Tests:**
  - `TestPass45UnreadableOptOutHoldsTheSend`, which also checks that the opt-out is honoured once the list reads again;
  - `TestPass45UnreadableOptOutStillQueues`.

## 2. A failed list read reads as "nobody"

- **Files:**
  - [core/handlers/wapolicy.go](../core/handlers/wapolicy.go) (`ListOptOuts`)
  - [batas-kirim.component.ts](../frontend/src/app/dashboard/notifikasi/batas-kirim/batas-kirim.component.ts) and [its template](../frontend/src/app/dashboard/notifikasi/batas-kirim/batas-kirim.component.html)
- **Problem:**
  - `ListOptOuts` ignored its read error and answered `{"data": null}`.
  - The screen also swallowed any failure, so either way it said "Belum ada nomor yang berhenti berlangganan" (nobody has unsubscribed yet).
- **Fix:**
  - The endpoint answers 500.
  - The screen shows "Gagal memuat daftar berhenti berlangganan." (could not load the unsubscribe list) in its own signal. It keeps any rows it already had, and it does not show the empty-state text.
- **Tests:**
  - `TestPass45OptOutListReportsAFailedRead`
  - spec `a failed first load does not claim that nobody has unsubscribed`

## 3. One click re-subscribes a number

- **File:** [batas-kirim.component.ts](../frontend/src/app/dashboard/notifikasi/batas-kirim/batas-kirim.component.ts) (`removeOptOut`)
- **Problem:** "Aktifkan lagi" (re-enable) deleted the opt-out at once. A misclick put someone who had asked to stop back on every automated send. Every other delete on the dashboard asks first.
- **Fix:** a confirmation names the contact and number, and says that this number asked to stop receiving messages.
- **Spec:** `"Aktifkan lagi" asks first: the number asked not to be messaged`

## 4. Unbounded number and note

- **File:** [core/handlers/wapolicy.go](../core/handlers/wapolicy.go) (`CreateOptOut`)
- **Problem:** `phone_number` is 24 wide and `note` is 255, and neither was checked. Postgres refused a longer value, and the manager read only "Gagal menyimpan".
- **Fix:**
  - A number longer than E.164's 15 digits (after normalising) is "Nomor WhatsApp tidak valid" (not a valid WhatsApp number). No real WhatsApp number is longer, and 15 fits the column.
  - A note over 255 characters is refused with a reason.
- **Test:** `TestPass45OptOutInputFitsItsColumns`

---

## Reviewed with no finding

- **`recordOptOut`** is an upsert keyed on the normalised number. Replying STOP twice does not fail, and the contact's name is refreshed.
- **`clearOptOut`** (the opt-back-in keyword) matches every stored variant of the number.
- **Manual and chatbot messages** are exempt from the opt-out on purpose: they are a person replying to a person.

## Noted, not changed

- A repeated STOP replaces the note a manager wrote on a manual opt-out with an empty one, because the upsert assigns `note`.
- `cov_msg_webhook_test.go` has a pre-existing `gofmt` alignment difference around line 203.
