# WhatsApp outbound throttle — design

**Date:** 2026-09-06
**Status:** implemented
**Follows:** `2026-09-05-session-lifecycle-and-student-portal-design.md` §11, and the
notification catalogue shipped in `ae8be4f`.

## 1. Problem

WAHA is not Meta's WhatsApp Business Platform. It drives an unofficial client
(whatsapp-web.js / Baileys), so from WhatsApp's side the account is
indistinguishable from any other automation and is subject to being banned for
looking like one. The triggers reported consistently across the WAHA,
whatsapp-web.js and Baileys communities are:

1. bursts — many messages in a short window
2. a brand-new number used immediately at volume, with no warm-up
3. blocks and spam reports from recipients (weighted far above volume)
4. metronome-even spacing between sends
5. messaging people who never opted in
6. messaging at hours no human would

The notification system made this materially worse, not better. Before it,
sending was a manual act. After it, nine notification types fire from code
paths and a clock — closing one lesson emits three messages in a single
function call, and the dispatcher can wake up with a backlog.

None of that is preventable at the call sites. There are five of them, they are
spread across handlers, and a lesson cannot be made to wait 30 seconds to close
so that its notifications can be spaced out.

## 2. What is enforced in code vs. left as policy

Only mechanisms that cannot be achieved by being careful are built:

| Risk | Mechanism |
|---|---|
| Bursts | per-minute / per-hour / per-day sliding caps |
| Even spacing | minimum gap + randomised jitter |
| Out-of-hours | quiet-hours window, deferring rather than dropping |
| Runaway loop hitting one person | per-contact daily cap |
| Blocks and reports | opt-out list, honoured for automated traffic |
| Incident response | pause switch that holds rather than discards |

Warm-up is deliberately **not** a separate mechanism. "Start low and raise it
weekly" is fully expressed by the existing per-day cap, so it ships as a hint
under that field instead of as code that would need its own state, its own
edge cases and its own UI.

Cold outreach is likewise out of scope: the audiences are enrolled students and
employed instructors, both of whom gave the school their number.

## 3. The queue is the message log

`whats_app_message_logs` gains `scheduled_at`, `sent_at`, `attempts` and the
media columns, plus two statuses: `queued` and `blocked`.

One table rather than a queue *and* a log, because:

- the log row has to exist either way — it was already created before the send
  so that a crash mid-flight left a trace;
- the existing WhatsApp message screen then shows the backlog for free, with no
  new UI and no second thing to keep consistent;
- "why has this not arrived yet" and "did this ever arrive" become the same
  query.

`sent_at` is new and load-bearing. Every rate window counts on it, **not** on
`created_at`: with a queue those diverge, and counting enqueue times would
measure how fast messages were *written* — letting a backlog written in one
second leave at that same rate, which is the exact failure the queue exists to
prevent.

Queued images carry their bytes on the row as base64, cleared on send. A queued
QR has to survive a restart without regenerating anything.

## 4. Decision logic

`evaluateSendPolicy` (in `handlers/wasendrules.go`) is pure — no DB — for the
reason CLAUDE.md gives: the student/session tables cannot be AutoMigrated on
sqlite, so handler tests cannot reach a real database. `waqueue.go` does the
counting and the sending.

Checks run in this order, and the order is asserted by test:

1. paused
2. quiet hours
3. per-day, per-hour, per-minute caps
4. minimum gap since the last send
5. per-contact daily cap

The per-contact cap is **last** so a message is only ever deferred
individually once the shared budget has been shown to allow it. Otherwise a
capped contact's message would be pushed to tomorrow during a pause that was
going to lift in a minute.

### 4.1 Two deferral scopes

A **global** hold stops the pass: the shared budget is spent, so nothing behind
it can go either. A **per-message** hold defers only that row and the worker
moves to the next candidate. Without that distinction one over-messaged student
at their daily cap would sit at the head of the queue and stall every other
message behind them — one annoyed student becoming a total outage.

### 4.2 Attempts are paced, not just successes

The worker keeps an in-memory `lastAttemptAt` alongside the DB's `sent_at`.

The DB column cannot serve alone: a failed send stamps nothing, so pacing on
`sent_at` left the failure path completely unthrottled. Enqueueing five
messages while WAHA was unreachable fired five HTTP calls inside one second,
because each enqueue signals the worker and short-circuits the wait it was
serving. A failed call still reaches WhatsApp's infrastructure through WAHA.
`sent_at` still covers pacing across a restart, which memory cannot.

### 4.3 Retries

Bounded at three attempts with growing backoff. Retrying at all is deliberate —
WAHA gets restarted, and a session-close notification caught mid-restart used
to be lost outright. Bounding it is equally deliberate: to WhatsApp, indefinite
retries against a bad recipient look like probing.

## 5. Opt-out

`whats_app_opt_outs`, keyed on the normalised number.

Populated automatically when an inbound message is **exactly** an opt-out
keyword (`stop`, `berhenti`, `unsubscribe`, …), and cleared by an opt-in
keyword (`mulai`, `start`, …). Handled in the webhook rather than the chatbot,
so STOP means stop whether or not anything is answering.

Whole-message matching is the entire difficulty. As a substring, "berhenti"
would unsubscribe a student who wrote *"jam berapa saya berhenti latihan?"*,
and an opt-out nobody asked for is indistinguishable from the system being
broken.

**Scope of the suppression:** automated notifications only. A manual send by
staff and a chatbot reply still go out. Someone who texted STOP and then asks a
question wants an answer, and a human choosing to message one person is not the
automation the opt-out was about.

A suppressed message is still written to the log, as `blocked`, with the reason.
A message deliberately not sent has to be as visible as one that was.

## 6. Timezone

The gateway container ran UTC. Every wall-clock rule here — quiet hours, the
daily counters — plus the pre-existing instructors' daily-schedule notification
was therefore running eight hours off: quiet hours configured as 21:00–07:00
would have held messages from 04:00 to 14:00 local and released them overnight,
and the 06:00 schedule would have arrived at 13:00.

Fixed by embedding the IANA database in the binary (`_ "time/tzdata"`) and
setting `TZ` in compose, defaulting to `Asia/Makassar` (Kendari, WITA, UTC+8).
Embedding rather than installing tzdata keeps the image build hermetic — the
same reason the CA certs are copied from the build stage.

The UI renders `holdUntil` in the offset the server sends rather than the
browser's, because a Kendari office laptop is often set to WIB (UTC+7) and a
quiet window configured as 07:00 was being reported as ending at 06:00 — the
one number on the panel that has to match what the manager typed.

## 7. Defaults

4/min, 60/hour, 300/day, an 8–15s gap, 6 per contact per day, quiet hours
21:00–07:00, not paused.

Timid on purpose, and asserted by `TestDefaultPolicyIsConservative`: being too
slow costs a late message, being too fast costs the number. 300/day is far more
than a driving school in Kendari actually sends.

Unlike the notification catalogue, this does **not** ship disabled — a throttle
that is off by default is a throttle that does not exist. The pause switch is
the off position, and it holds messages rather than discarding them.

Zero is rejected on every cap rather than read as "unlimited". A manager typing
0 into "max per day" means *stop*, and they have a Pause switch for that;
reading it as unlimited would do the opposite of what they asked, on the one
setting where being wrong costs the account.

## 8. API

Manager-only, under the existing `/api/admin/whatsapp` group:

| Method | Path | Purpose |
|---|---|---|
| GET | `/send-policy` | policy + defaults + live queue state |
| PUT | `/send-policy` | patch semantics, validated |
| GET | `/opt-outs` | the unsubscribed list |
| POST | `/opt-outs` | add by hand |
| DELETE | `/opt-outs/:id` | opt back in |

`GET` returns the live picture (queue depth, sends per window, current hold and
when it lifts) as well as the configuration. The limits are useless if nobody
can see what they are doing: a manager who cannot tell whether messages are
merely held will assume the system is broken and raise every number, which is
the one change that actually costs the account.

`PUT` takes every field as a pointer so the pause switch can be flipped alone,
without the client round-tripping limits it may not know about, and saving
signals the worker so un-pausing takes effect immediately.

## 9. UI

A panel at the top of `/dashboard/notifikasi` (`app-batas-kirim`), above the
notification cards it governs. Not a new route: a manager deciding which
notifications to switch on needs the sending limits in the same view.

Shows the live counters and the current hold in plain Indonesian ("Jam senyap
sampai 07:00 besok"), the effective rate implied by the current numbers, the
editable limits behind a disclosure, and the opt-out list with a per-row
"Aktifkan lagi".

## 10. Verified

Against a stub WAHA on the compose network, so no real WhatsApp traffic:

- 5 messages enqueued within one second left over 61s with gaps of 10s, 7s, 8s
  and then **+36s** as the 4/minute ceiling took over from the gap pacing —
  both layers observable in one run, confirmed independently by the stub's own
  request timestamps.
- Quiet hours held a message with `holdUntil` at 07:00 **+08:00**.
- Pause held 3 messages for 25s with zero WAHA calls, then released them the
  same second it was lifted, still paced 10s apart.
- An automated send (`student_link`) to an opted-out number was recorded
  `blocked` with the reason; a manual send to the same number went through.
- Inbound "STOP" opted out; *"jam berapa saya berhenti latihan besok?"* did
  not; "MULAI" opted back in.
- Saving 0 per day was refused with "Batas per hari harus antara 1 dan 20000."
  and the stored value was unchanged.

All test state was restored: config back to the environment value, student's
number restored, notification disabled, opt-outs cleared, test log rows deleted.
