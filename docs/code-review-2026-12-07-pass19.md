# Code review — whole codebase, nineteenth pass (2026-12-07)

**Scope:** the whole repository at `641da9b`. This pass covered the database package:
- the worker lock (`core/database/leader.go`) and how `main.go` shuts down around it;
- the background workers it guards: the WhatsApp queue drainer and the notification dispatcher;
- connection setup (`db.go`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Worker lock | On shutdown the lock is released while the sender and dispatcher keep running, so during a rolling update two pods run them at once | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- The new tests do not compile against the old signatures. Instead, the old behaviour was put back into the new code for one run (release without waiting; a sender that ignores its context), and both new tests failed. The files were then restored.
- **Not verified on Postgres:** the handover test (`TestWorkerLockHandsOverOnRealPostgres`) is opt-in through `HANDAYANI_TEST_PG_DSN`, and this machine has no Postgres.

---

## 1. Two pods run the workers during every rolling update

- **Files:**
  - [core/database/leader.go](../core/database/leader.go) (`StartWorkers`, `holdWorkerLock`, new `workerStopWait`)
  - [core/handlers/waqueue.go](../core/handlers/waqueue.go) (new `StartBackgroundWorkers`, `runWhatsAppSender`, `senderStepCtx`)
  - [core/handlers/notify.go](../core/handlers/notify.go) (`runNotificationDispatcher`)
  - [core/main.go](../core/main.go)
- **Problem:**
  - The lock exists so that exactly one process runs the queue drainer and the dispatcher.
  - On SIGTERM, `holdWorkerLock` saw `ctx` end and released the lock straight away.
  - The workers had no way to stop. They ran until the process exited, which is after `srv.Shutdown` has drained requests for up to 20 s (always the full 20 s while a WhatsApp screen holds its event stream open).
- **Failure scenario:**
  1. A rolling update starts the new pod, which polls for the lock every 10 s.
  2. The new pod takes the lock while the old pod is still draining and starts its own pair.
  3. For the overlap, two drainers each keep the per-send spacing, which doubles the send rate. That is the pattern the lock comment names as the one that gets an unofficial WhatsApp account banned.
  4. ~~Two dispatchers both send any instructor's daily schedule set for that minute, so each instructor gets it twice.~~ **Corrected in pass 20:** both dispatcher sends are claimed in the database (`reminder_sent` per lesson, `last_sent_date` per day), so a second dispatcher repeats nothing. The real harm in the overlap was the doubled send rate.
- **Fix:**
  - The workers take a context:
    - the drainer checks it between passes and while waiting;
    - the dispatcher checks it while aligning to the minute and between ticks.
  - `StartBackgroundWorkers` returns a channel that closes once both have stopped.
  - `StartWorkers` passes that channel to `holdWorkerLock`, which releases the lock only after the workers have stopped.
  - The wait is capped at `workerStopWait` (15 s). A send stuck on an unreachable WAHA cannot keep every other pod from taking over.
  - If the process exits first, closing the connection releases the lock as before.
- **Tests:**
  - `TestPass19WorkerLockWaitsForTheWorkersToStop`, which includes the cap.
  - `TestPass19BackgroundWorkersStopWithTheirContext`
  - The existing leader tests were updated to the new `start` signature.

---

## Reviewed with no finding

- The lock connection is pinged every 10 s. If the ping fails, the process exits, because another pod may already be taking over.
- A URL `DATABASE_URL` gets the session `TimeZone` appended unescaped. That is deliberate (see the comment in `withTimeZone`).
- `StartWorkers` off Postgres starts at once, so the sqlite tests are unchanged.
