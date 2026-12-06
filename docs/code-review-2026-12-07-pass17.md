# Code review — whole codebase, seventeenth pass (2026-12-07)

**Scope:** the whole repository at `3162665`. This pass covered:
- the WhatsApp send policy and opt-out list (`core/handlers/wapolicy.go`);
- the opt-out keywords on the webhook (`whatsapp_webhook.go`) and the assistant's chat filter (`chatbot.go`);
- student page links (`studentqr.go`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | WhatsApp keywords | A "stop" typed in a group is acted on: the group's id goes on the opt-out list and the confirmation is posted to the whole group. Status posts and channels reach the assistant. | ✅ Fixed |
| 2 | pre-existing | WhatsApp keywords | A STOP from an `@lid` sender stores a blank number and tells the sender they are unsubscribed | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old webhook code, with a stub for the two new names, all three new tests fail.
- No frontend or Python file changed.

---

## 1. Keywords and the assistant act on groups and broadcasts

- **Files:**
  - [core/handlers/whatsapp_webhook.go](../core/handlers/whatsapp_webhook.go) (`WAWebhook`)
  - [core/handlers/chatbot.go](../core/handlers/chatbot.go) (new `isDirectChat`, `replyToChatbotMessage`)
- **Problem:**
  - The STOP/MULAI check ran on every inbound message, before any check of the chat type.
  - The assistant's own guard excluded only `@g.us`. That let `status@broadcast` (contacts' status posts) and `@newsletter` (channels) through.
- **Failure scenarios:**
  - The business number is in a parents' group, and someone types "stop" there. The group's id was stored as an opt-out. The confirmation "Baik, kami sudah menghentikan notifikasi otomatis ke nomor ini…" (we have stopped automatic notifications to this number) was then posted to every member. This is the kind of unsolicited group message that gets a number reported.
  - With the assistant switched on, a contact's status post or a channel update was handed to the model, and its answer was addressed back to the broadcast id.
- **Fix:**
  - Only one-to-one chats get keyword handling or an assistant reply.
  - Group, status and channel messages are still logged, so the inbox shows them.
- **Tests:**
  - `TestPass17KeywordsAndAssistantOnlyAnswerDirectChats`
  - `TestPass17IsDirectChat`

## 2. A STOP that could not be applied is confirmed

- **Files:**
  - [core/handlers/whatsapp_webhook.go](../core/handlers/whatsapp_webhook.go)
  - [core/handlers/wapolicy.go](../core/handlers/wapolicy.go) (`recordOptOut`)
- **Problem:**
  - `digitsOnly` returns "" for an `@lid` chat id on purpose, because that id is not a phone number.
  - `recordOptOut` still stored the row, under phone number "", and the webhook then sent the "you are unsubscribed" text.
  - Outbound messages are checked against the recipient's real number, so nothing was suppressed.
- **Failure scenario:**
  1. A student whose WhatsApp reaches the webhook as an `@lid` id replies STOP.
  2. They are told notifications have stopped.
  3. The next morning's reminder still arrives. Being told "stopped" and then messaged again is the case most likely to end in a block or spam report.
  4. Every such sender also shared the single blank row.
- **Fix:**
  - `recordOptOut` refuses a sender with no number.
  - The webhook replies with a new fixed text, `keywordUnresolvedText`. It says the request could not be processed automatically and asks the sender to contact the admin.
  - The inbound STOP stays in the message log, so a manager can add the number by hand in Batas Kirim.
- **Test:** `TestPass17StopFromASenderWithNoNumberIsNotFakedAsDone`

---

## Reviewed with no finding

- `UpdateSendPolicy` applies only the fields that were sent, then validates the merged policy. Its `Save` is a whole-row write of a single-row table, but the read and the write happen within one request, so the window for a lost update is milliseconds.
- Student page links:
  - The gate cookie is HMAC-signed for the page token, so rotating the token signs out every unlocked browser.
  - Rotation writes only the two token columns.
  - The QR code is never rotated.
