package handlers

// Duplicate-key detection.
//
// GORM surfaces MySQL's 1062 as a driver error, not a typed sentinel, so the
// message is what there is to match on. The index name is checked first; a
// generic 1062 fallback then catches an index that exists under a different
// name (a hand-rolled migration, a renamed constraint).
//
// That fallback is NOT index-specific, so these helpers are only safe on a
// write to a table carrying a SINGLE unique constraint — anywhere else an
// unrelated violation would be reported as the wrong thing. Both current
// callers qualify: attendances has only uniq_attendance_per_day, and
// student_sessions only uniq_open_session_per_instructor. Adding a second
// unique index to either table means revisiting this.

import "strings"

// isDuplicateAttendance reports whether err is the uniq_attendance_per_day
// violation — a second clock-in for the same user on the same day.
func isDuplicateAttendance(err error) bool {
	return isDuplicateKey(err, "uniq_attendance_per_day")
}

// isDuplicateKey reports whether err is a unique-constraint violation for the
// named index, falling back to any 1062 (see the caveat in the file comment).
func isDuplicateKey(err error, indexName string) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if strings.Contains(msg, indexName) {
		return true
	}
	return strings.Contains(msg, "Duplicate entry") && strings.Contains(msg, "Error 1062")
}
