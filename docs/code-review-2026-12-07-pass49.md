# Code review — whole codebase, forty-ninth pass (2026-12-07)

**Scope:** the whole repository at `1f34bac`. This pass covered the WhatsApp send-policy rules in `core/handlers/wasendrules.go`, which no review doc had named:
- `evaluateSendPolicy`;
- quiet hours;
- the opt-out keywords;
- `validateSendPolicy`.

It also covered the counts those rules are fed in `waqueue.go`: `globalSendWindow` and `contactSendCountToday`.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | WhatsApp queue | When a count of recent sends fails, it reads as "nothing sent", so every rate cap stops applying | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `waqueue.go`, the new test fails: with the daily cap of 1 already spent and the counts failing, the worker sent (`wait = 1s`, its after-send pause).

---

## 1. The rate caps fail open

- **Files:**
  - [core/handlers/waqueue.go](../core/handlers/waqueue.go) (`globalSendWindow`, `contactSendCountToday`, `drainOnce`)
  - [core/handlers/wapolicy.go](../core/handlers/wapolicy.go) (`GetSendPolicy`)
- **Problem:**
  - The per-minute, per-hour, per-day and per-contact caps are the account's protection against a WhatsApp ban.
  - They are judged against counts of what was sent, and each count discarded its error. A failed `COUNT` left 0, which `evaluateSendPolicy` reads as "nothing sent yet".
  - A failed read of the last send time likewise left it zero, which skips the pacing gap.
- **Failure scenario:**
  1. The daily cap of 300 is spent by 15:00, and the rest of the day's messages wait for tomorrow.
  2. A database stutter fails the counts on one worker pass, while the queue read still works.
  3. That pass sends the next message as if the day had just begun.
  4. Every pass the stutter lasts does the same, about one a second, from an account that has already used its day.
- **Fix:**
  - The counts and the last-send read return their errors.
  - The worker logs the error and holds the pass, which sends nothing. It does the same for the per-contact count.
  - `GetSendPolicy` answers 500 rather than showing zeros.
  - This matches passes 44 and 45, which made the pause and the opt-out list fail closed.
- **Test:** `TestPass49UnreadableSendCountsHoldTheQueue`

---

## Reviewed with no finding

- **`evaluateSendPolicy`'s order:**
  - pause and quiet hours come first;
  - then the global caps and the pacing gap;
  - the per-contact cap comes last, so a capped contact is deferred individually only once the shared budget would allow a send.
- **Day boundaries:** the daily and per-contact counts start at local midnight, the same boundary the hold releases at.
- **Quiet hours:**
  - windows that wrap midnight are handled;
  - equal bounds mean "no window", not "all day";
  - `quietHoursEnd` rolls to tomorrow once today's end has passed.
- **Opt-out keywords** match the whole normalised message, never a substring, so "jam berapa saya berhenti latihan?" (what time do I stop practice?) does not unsubscribe anyone.
- **`validateSendPolicy`** refuses 0 for the caps rather than reading it as unlimited, and bounds every field.

## Noted, not changed

- An opt-out reply with anything besides the keyword, such as "Stop 🙏", is not recognised, because it is not the whole message. That is deliberate: the manager can add the number by hand.
