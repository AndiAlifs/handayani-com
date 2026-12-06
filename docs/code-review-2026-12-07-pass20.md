# Code review — whole codebase, twentieth pass (2026-12-07)

**Scope:** the whole repository at `88014c0`. This pass covered the time-driven notifications in `core/handlers/notify.go`:
- the session reminder;
- the instructors' daily schedule;
- the claims that keep each from repeating.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Notifications | Archived students still get lesson reminders, and their lessons stay on the instructor's daily schedule | ✅ Fixed |
| — | correction | Pass 19 report | Pass 19 said overlapping dispatchers would send the daily schedule twice. They would not; that line is now struck through. | ✅ Corrected |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `notify.go`, the new test fails: the archived student got the reminder.

---

## 1. Notifications for students who are no longer active

- **File:** [core/handlers/notify.go](../core/handlers/notify.go) (`sendSessionReminders`, `sendDailySchedules`, new `activeStudentIDs`)
- **Problem:**
  - Archiving a student only clears `is_active`. This happens by hand (`AdminArchiveStudent`) or automatically when a closed lesson uses up the quota.
  - The student's planned lessons stay in place.
  - Neither sender looked at `is_active`.
- **Failure scenario:**
  1. A student quits and the office archives them, but next week's lessons are still booked.
  2. The student keeps getting "your lesson starts soon" on WhatsApp.
  3. The instructor's morning schedule still lists the student, so the instructor goes out to teach someone who cannot open a session: archived students are refused at check-in.
- **Fix:**
  - Both senders read only lessons of active students.
  - A student reactivated through a quota adjustment gets reminders again, because the archived lesson was never marked as reminded.
  - Archiving still does not cancel the lessons. That stays a decision for the office.
- **Test:** `TestPass20ArchivedStudentsGetNoReminderAndLeaveTheSchedule`

## Correction to pass 19

The pass 19 report and the comment on `StartBackgroundWorkers` said that two overlapping dispatchers would send each instructor's daily schedule twice. That was wrong:
- `sendDailySchedules` claims the day with a conditional update on `last_sent_date`.
- `sendSessionReminders` claims each lesson on `reminder_sent`.

So a second dispatcher repeats nothing. The harm in pass 19's overlap was the doubled send rate from two drainers, and that fix stands. Both texts are now corrected.

---

## Reviewed with no finding

- A lesson moved to another day or time has `reminder_sent` reset (`lessonclash.go`), so it is reminded again.
- The reminder window spans midnight, which `TestMsgSendSessionRemindersAcrossMidnight` covers.
- A missed daily-schedule minute is caught up within the hour.
