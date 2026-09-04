package handlers

// Duplicate-key detection.
//
// GORM surfaces MySQL's 1062 as a driver error, not a typed sentinel, so the
// message is what there is to match on. Matching the index name specifically
// keeps an unrelated unique violation from being reported as the wrong thing.

import "strings"

// isDuplicateAttendance reports whether err is the uniq_attendance_per_day
// violation — a second clock-in for the same user on the same day.
func isDuplicateAttendance(err error) bool {
	return isDuplicateKey(err, "uniq_attendance_per_day")
}

// isDuplicateKey reports whether err is a unique-constraint violation for the
// named index. The generic "Duplicate entry" fallback covers deployments where
// the index has not been created yet under its expected name.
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
