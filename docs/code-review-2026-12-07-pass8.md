# Code review — whole codebase, eighth pass (2026-12-07)

**Scope:** the whole repository at `e84e19d`. This pass covered:
- office management;
- the notification dispatcher and its settings;
- staff login;
- the CRM/AI training sessions.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Notifications | The instructors' daily schedule is skipped for the whole day if its one minute is missed | ✅ Fixed |
| 2 | pre-existing | Offices | An office edit racing a delete brings the deleted office back; deleting writes the whole row back | ✅ Fixed |
| 3 | pre-existing | Offices | A deleted office can be assigned to a manager and counts toward the four-office limit | ✅ Fixed |
| 4 | pre-existing | Notifications | Saving a notification writes the whole row back, losing a concurrent change | ✅ Fixed |
| 5 | nit | Sessions | Session times, order and status are not checked; a partial update blanks the times; deleting a missing session returns 204 | ✅ Fixed |

Verification:
- `go build ./...`, `go vet ./...` and `go test ./...` in `core/`: all packages pass.
- Every new test fails on the pre-fix handlers. To run them there, a one-line stand-in for the new `dailyScheduleCatchUp` constant was added temporarily.
- `TestStuSessionsCRUD` also fails on the old code.
- No Python or frontend file changed. The frontend session form already sends `YYYY-MM-DDTHH:MM:00` and checks that the end is after the start.

---

## 1. A missed minute skips the daily schedule

- **Files:** [core/handlers/notify.go](../core/handlers/notify.go) (`sendDailySchedules`), [core/models/whatsapp.go](../core/models/whatsapp.go) (`NotificationSchedule.LastSentDate`)
- **Problem:** the schedule was sent only when the dispatcher ticked in exactly the configured minute.
- **Failure scenario:** the day's schedule never went out if, over that minute:
  - the pod restarted (the dispatcher sleeps to the next whole minute after boot);
  - the worker lock passed to another pod during a rolling update;
  - the previous pass ran long enough for the ticker to drop a tick.

  The instructors then got nothing that day.
- **Fix:**
  - The schedule is now due from its minute for 60 minutes (`dailyScheduleCatchUp`).
  - The day is claimed with a conditional write of the new `last_sent_date` column, so it is still sent only once.
  - The claim comes after the day's plans have been read, so a pass that could not read them leaves the day for the next tick.
  - AutoMigrate adds the column.
- **Tests:**
  - `TestPass8DailyScheduleCatchesUpAMissedMinute`
  - `TestMsgSendDailySchedules` now also checks that a later tick the same day sends nothing.

## 2. Editing a deleted office brings it back

- **File:** [core/handlers/office_management.go](../core/handlers/office_management.go) (`UpdateOffice`, `DeleteOffice`)
- **Problem:** both handlers wrote the whole office row with `Save`, including `is_active`.
- **Failure scenarios:**
  - A manager's edit landing just after a delete wrote `is_active = true` back. The deleted office came back with no manager assigned, and employees could clock in against it again.
  - A delete landing just after an edit wrote the old name and coordinates back.
  - A super admin could also edit an office that was already deleted and get a 200.
- **Fix:**
  - The edit updates only its six columns, and only while the office is active. A deleted office answers 404.
  - The delete writes only `is_active`.
- **Tests:**
  - `TestPass8UpdateOfficeDoesNotReviveADeletedOffice`
  - `TestPass8DeleteOfficeKeepsAConcurrentEdit`

## 3. A deleted office can be assigned

- **File:** [core/handlers/office_management.go](../core/handlers/office_management.go) (`AssignOfficeToManager`)
- **Problem:** the office lookup did not check `is_active`.
- **Failure scenario:** a super admin assigns a deleted office. The manager never sees it, because every list filters on `is_active`. It still counted toward the four-office limit, so the manager was told "sudah memiliki 4 kantor" (already has 4 offices) while seeing three.
- **Fix:** only an active office can be assigned. A deleted one answers 404.
- **Test:** `TestPass8AssignRefusesADeletedOffice`

## 4. Saving a notification loses a concurrent change

- **File:** [core/handlers/notifications.go](../core/handlers/notifications.go) (`UpdateNotification`)
- **Problem:** the handler read the row, applied the fields that were sent and wrote everything back with `Save`.
- **Failure scenarios:**
  - One manager switches a notification on while another fixes its wording, and one of the two changes is lost.
  - With finding 1, the full-row write could also rewind `last_sent_date` and send the day's schedule a second time.
- **Fix:**
  - An existing row gets only the fields in the request.
  - A new row is inserted without `last_sent_date`.
- **Test:** `TestPass8UpdateNotificationWritesOnlyWhatWasSent`

## 5. Session input (nit)

- **File:** [core/handlers/sessions.go](../core/handlers/sessions.go) (`CreateSession`, `UpdateSession`, `DeleteSession`, new `validateSessionInput`)
- **Problem:** the update writes all eleven non-AI columns from the body.
  - A body without its times blanked them. On Postgres that failed as a bare 500.
  - A body with only `rawNotes` would also have reset the student, instructor and course to zero.
- **Fix:**
  - Both times are required, in the forms the dashboard sends, and the end must be after the start.
  - The status must be `scheduled`, `completed` or `cancelled`.
  - Session numbers must be at least 1.
  - Names are capped at their 128-character columns.
  - Deleting a session that doesn't exist answers 404.
- **Tests:**
  - `TestPass8SessionInputIsChecked`
  - `TestStuSessionsCRUD`: the notes-only update is now refused, and the failure cases send a valid body.

---

## Reviewed with no finding

- Staff login: the per-IP failure budget, and the dummy bcrypt comparison that stops the response time revealing which usernames are real.
- Office deletion: refused while the office has attendance history or assigned staff.
- Session reminders: the window that spans midnight, and the claim made before sending.
- The CRM sessions update leaves the `ai_*` columns and absent `rawNotes` untouched.
