# Code review — whole codebase, twenty-seventh pass (2026-12-07)

**Scope:** the whole repository at `6f1673b`. This pass covered two WhatsApp files no earlier pass had reviewed:
- the message log read (`core/handlers/whatsappmessages.go`);
- the live event stream (`core/handlers/whatsappevents.go`), with its client (`frontend/src/app/core/services/whatsapp-events.service.ts`) and the auth middleware in front of it (`core/auth/jwt.go`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | WhatsApp event stream | The stream outlives the token that opened it, so every message's text and number keep arriving after the session has expired | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Both new tests fail on the old `jwt.go` and `whatsappevents.go`:
  - the middleware exposed no expiry;
  - the stream was still open 4 s after a 300 ms token expired.

---

## 1. The WhatsApp event stream ignores token expiry

- **Files:**
  - [core/handlers/whatsappevents.go](../core/handlers/whatsappevents.go) (`WhatsAppEvents`)
  - [core/auth/jwt.go](../core/auth/jwt.go) (`AuthMiddleware`, new `TokenExpiresAtKey`)
- **Problem:**
  - `AuthMiddleware` checks the token once, when a request arrives. For an ordinary request that is the whole request.
  - `/api/admin/whatsapp/events` is a server-sent event stream. It stays open, with a ping every 25 s, for as long as the WhatsApp screen is open.
  - Every new or updated message-log row goes out on that stream: inbound and outbound text, phone number, contact name.
  - A role change or a removed account takes effect when the token expires, because the middleware trusts the token's claims until then. The stream escaped even that limit.
- **Failure scenario:**
  1. A manager leaves the organisation, and their account is removed or demoted.
  2. A WhatsApp screen they left open in a browser keeps its stream connected, long after their token expired.
  3. It goes on receiving every student's and lead's messages, and anyone at that browser can read them.
- **Fix:**
  - `AuthMiddleware` stores the token's expiry in the request context (`auth.TokenExpiresAtKey`).
  - `WhatsAppEvents` ends the stream at that moment.
  - The screen does not reconnect by itself. It marks the stream "not live", and its next request with the expired token signs the user out, as on every other screen.
- **Tests:**
  - `TestPass27WhatsAppEventsEndWhenTheTokenExpires`: a frame sent before expiry arrives, and the stream closes at expiry and unsubscribes.
  - `TestPass27AuthMiddlewareExposesTheTokenExpiry`

---

## Reviewed with no finding

- Message log filters:
  - direction and status are whitelisted;
  - context and contact type are length-capped;
  - the page size is clamped to 200;
  - the cursor is a numeric id;
  - the `phone_number … OR contact_name …` condition is parenthesised when combined: GORM wraps a raw OR expression once there is more than one condition.
- Event fan-out:
  - each subscriber has a buffer of 8;
  - a full buffer drops the frame rather than blocking the webhook;
  - unsubscribing happens on the handler's exit.

## Noted, not changed

- Message search does not escape `%` and `_` in what the manager types, so searching for `50%` also matches `500` and `5012…`. The extra rows are visible and harmless.
- `GetMessageLog` ignores a failed read and answers `[]`, which looks like "no messages". The screen's Refresh is the remedy either way.
- Because the stream stays busy, `srv.Shutdown` still waits its full 20 s for it on every rolling update (pass 19 noted this). The pod's grace period covers it.
