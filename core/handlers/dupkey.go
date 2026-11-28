package handlers

// Duplicate-key detection.
//
// The index name is checked first: Postgres names the violated constraint in
// both the error text and the typed error. A generic unique-violation fallback
// (SQLSTATE 23505) then catches an index that exists under a different name (a
// hand-rolled migration, a renamed constraint).
//
// That fallback is NOT index-specific, so these helpers are only safe on a
// write to a table carrying a SINGLE unique constraint — anywhere else an
// unrelated violation would be reported as the wrong thing. Both current
// callers qualify: attendances has only uniq_attendance_per_day, and
// student_sessions only uniq_open_session_per_instructor. Adding a second
// unique index to either table means revisiting this.

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgUniqueViolation is Postgres's SQLSTATE for a unique-constraint violation.
const pgUniqueViolation = "23505"

// isDuplicateAttendance reports whether err is the uniq_attendance_per_day
// violation — a second clock-in for the same user on the same day.
func isDuplicateAttendance(err error) bool {
	return isDuplicateKey(err, "uniq_attendance_per_day")
}

// isDuplicateKey reports whether err is a unique-constraint violation for the
// named index, falling back to any unique violation (see the caveat in the
// file comment).
func isDuplicateKey(err error, indexName string) bool {
	if err == nil {
		return false
	}
	if strings.Contains(err.Error(), indexName) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation
}
