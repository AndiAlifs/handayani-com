# Code review — whole codebase, third pass (2026-12-06)

**Scope:** the whole repository at `90ed913`, after the first two reviews' fixes. This pass started with `90ed913` (metric priming), the only change since the second review, and found nothing wrong in it. It then covered areas the first two passes did not: attendance and leave, offices, staff and instructor accounts, student administration and learning plans, the notification catalogue and dispatcher, sessions, CRM, the QR scan, the WhatsApp event stream and the AI chat endpoint. There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Instructors | Deleting an instructor ignores the sessions they taught and the lessons booked for them; the employee endpoint skips every check | ✅ Fixed |
| 2 | pre-existing | Sessions | An admin force-close can overwrite a session the instructor has just closed, recording 0 hours deducted | ✅ Fixed |
| 3 | pre-existing | Students | Adjusting a student's quota writes the whole row back and undoes a reassignment made at the same time | ✅ Fixed |
| 4 | pre-existing | Offices | Deleting an office leaves its employees outside every manager's view | ✅ Fixed |
| 5 | nit | Notifications | The daily schedule accepts a send time of 1440 or more, which never comes | ✅ Fixed |
| 6 | nit | Accounts | `POST /api/admin/users` accepts a one-character password | ✅ Fixed |
| 7 | nit | Attendance | The attendance history has no page-size limit (`?limit=-1` returns everything) | ✅ Fixed |
| 8 | nit | Notifications | A lesson just after midnight is reminded at midnight instead of the full lead time before | ✅ Fixed |
| — | test | Router test | `TestPplRouterWiring` has failed since the second review's payroll fix | ✅ Fixed |

Verification after the fixes: `go build ./...`, `go vet ./...` and `go test ./...` (all packages pass); `python -m pytest backend/tests` (214 passed). No frontend file changed, so the Angular suite was not re-run.

---

## 1. Deleting an instructor ignores the sessions they taught and the lessons booked for them

- **Files:** [core/handlers/instructors.go](../core/handlers/instructors.go) (`DeleteInstructor`, now `deleteInstructorAccount`), [core/handlers/admin.go](../core/handlers/admin.go) (`DeleteEmployee`)
- **Problem:** the "teaching history" check counted only `students.instructor_id`. The sessions an instructor taught (`student_sessions.instructor_id`) and the lessons booked for them (`learning_plans.instructor_id`) have no foreign key, so nothing else stopped the delete. Separately, `DELETE /api/admin/employees/:id` accepted an instructor with no checks at all and left their profile, schedule and course rows behind. The SPA sends instructors to the instructor endpoint, but a direct API call did not.
- **Failure scenario:** instructor B covers three lessons for instructor A's student, then is deleted. B has no students of their own, so the delete succeeds. Those three sessions now name an instructor who doesn't exist: the student's history shows "—" and B's taught hours disappear. Any lesson still booked for B stays on a calendar nobody can open.
- **Fix:** the checks and cleanup moved into `deleteInstructorAccount`, which also counts sessions taught and lessons booked, soft-deleted rows included. `DeleteEmployee` now sends instructors through it.
- **Tests:** `TestPplDeleteInstructorRefusesSessionAndLessonHistory`, `TestPplDeleteEmployeeAppliesInstructorRules`.

## 2. An admin force-close can overwrite a session the instructor has just closed

- **File:** [core/handlers/admin_students.go](../core/handlers/admin_students.go) (`AdminForceCloseSession`)
- **Problem:** the handler read the session, checked it was still open, and then wrote the whole row back with no condition.
- **Failure scenario:** the instructor taps *Selesai*, which deducts 2 hours, between the admin's read and the admin's write. The admin's write then sets `deducted_hours = 0`, a new check-out time and the "ditutup paksa" note. The student has been charged 2 hours that no session accounts for.
- **Fix:** the close is a conditional update (`WHERE id = ? AND check_out_time IS NULL`), the same guard the instructor's own close uses. If the session closed in the meantime, the admin gets 409.
- **Test:** `TestStuAdminForceCloseSessionKeepsAnInstructorClose` (it fails on the old code).

## 3. Adjusting a student's quota undoes a reassignment made at the same time

- **File:** [core/handlers/admin_students.go](../core/handlers/admin_students.go) (`AdminAdjustStudentQuota`)
- **Problem:** the handler wrote the whole student row back with `Save`. `AdminArchiveStudent`'s own comment warns against doing that.
- **Failure scenario:** a manager reassigns a student to instructor C while another manager's quota adjustment is in flight. The reassignment moves the student's upcoming lessons to C. The adjustment's write then puts the old instructor back, so the lessons are on C's calendar while the student is assigned to someone else. An archive or a course change made in between is lost the same way.
- **Fix:** only `remaining_quota_hours` and `total_quota_hours` are written, plus `is_active` when the adjustment reactivates the student.
- **Test:** `TestStuAdminAdjustStudentQuotaKeepsAConcurrentReassign` (it fails on the old code).

## 4. Deleting an office leaves its employees outside every manager's view

- **File:** [core/handlers/office_management.go](../core/handlers/office_management.go) (`DeleteOffice`)
- **Problem:** the delete was refused only when attendance records referenced the office. It ignored employees still assigned to it (`users.office_id`), and it removed every manager's assignment to the office.
- **Failure scenario:** a branch manager deletes an office that still has 6 employees. They vanish from every regular manager's employee list and daily dashboard. `ClockIn` then finds no manager for their office and falls back to the first manager in the database, so their clock-ins are checked against that manager's offices and marked "outside radius".
- **Fix:** the delete is refused while any user is still assigned to the office, with a message to move them first.
- **Test:** `TestPplDeleteOffice` now covers the refusal.

## 5. The daily schedule accepts a send time that never comes (nit)

- **File:** [core/handlers/notifications.go](../core/handlers/notifications.go) (`UpdateNotification`)
- **Problem:** for `daily_schedule`, the lead-time field is the send time in minutes past midnight, but only negative values were refused. A value of 1440 or more never matches the dispatcher's clock, so the schedule is silently never sent.
- **Fix:** values must be between 0 and 1439 for this notification type.
- **Test:** a new case in `TestMsgUpdateNotificationRejects`.

## 6. `POST /api/admin/users` accepts a one-character password (nit)

- **File:** [core/handlers/auth.go](../core/handlers/auth.go) (`RegisterInput`)
- **Fix:** passwords must be at least 6 characters, the same rule as `CreateEmployee` and `UpdateEmployee`.
- **Test:** a new case in `TestPplCreateUser`.

## 7. The attendance history has no page-size limit (nit)

- **File:** [core/handlers/attendance.go](../core/handlers/attendance.go) (`GetMyAttendanceHistory`)
- **Problem:** the raw `limit` was passed to GORM, which treats -1 as "no limit"; any large number was accepted as well.
- **Fix:** `historyPage` limits the page size to 1–200 rows, default 50, and sets a negative offset to 0. The SPA asks for 50 rows, so it is unaffected.
- **Test:** new cases in the attendance history test.

## 8. A lesson just after midnight is reminded too late (nit)

- **File:** [core/handlers/notify.go](../core/handlers/notify.go) (`sendSessionReminders`)
- **Problem:** the dispatcher only looked at lessons scheduled for today. With a 2-hour lead time, a lesson at 00:30 tomorrow was not considered until midnight, so the reminder went out 30 minutes before the lesson instead of 2 hours.
- **Fix:** the query now covers every day the lead window reaches.
- **Test:** `TestMsgSendSessionRemindersAcrossMidnight`.

## Router test broken since the second review

- **File:** [core/cov_people_main_test.go](../core/cov_people_main_test.go) (`TestPplRouterWiring`)
- The second review made payroll super-admin only (`d8a81c1`), but this test still expected a plain manager to get 200, so `go test ./...` in `core/` has failed since that commit, which is already on `origin/main`. The second review's report wrongly said all packages passed. The test now expects 403 for a plain manager and 200 for a super admin.

---

## Reviewed with no finding

- `90ed913`: every primed label set matches what the code actually emits, citation labels are limited to the knowledge base's own prefixes, and the AI proxy routes are read from the router.
- Clock-in and clock-out: duplicate-day protection, choosing the open row when there are duplicates, lateness against the office time.
- Leave requests: the overlap check, date handling in the WITA session zone, and office scoping on approval.
- Clock-in approval, employee updates and the office-assignment rules.
- Instructor creation, office scoping and the public roster masking.
- Learning-plan create and update: the instructor lock, quota reservation and clash checks.
- The notification template validation, and replacements made in a single pass (a student's name cannot inject another placeholder).
- The QR scan: it creates nothing and flags substitutes.
- The WhatsApp event stream: it is authenticated through `fetch` and the token never goes into the URL.
- The AI chat endpoint and the settings precedence: the API key is bound to its base URL, and the service falls back to the environment if the settings table can't be read.
