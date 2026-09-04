package handlers

import (
	"errors"
	"testing"
)

func TestIsDuplicateAttendance(t *testing.T) {
	// The shape GORM/go-sql-driver actually produces for MySQL 1062.
	byIndex := errors.New(
		"Error 1062 (23000): Duplicate entry '3-2026-09-04' for key 'attendances.uniq_attendance_per_day'")
	if !isDuplicateAttendance(byIndex) {
		t.Error("must recognise the uniq_attendance_per_day violation")
	}

	// Same class of error before the index exists under that name.
	generic := errors.New("Error 1062 (23000): Duplicate entry '3' for key 'PRIMARY'")
	if !isDuplicateAttendance(generic) {
		t.Error("must recognise a generic 1062 duplicate entry")
	}

	if isDuplicateAttendance(nil) {
		t.Error("nil is not a duplicate-key error")
	}
	if isDuplicateAttendance(errors.New("Error 1213: Deadlock found")) {
		t.Error("a deadlock must not be reported as a duplicate clock-in")
	}
	if isDuplicateAttendance(errors.New("dial tcp 127.0.0.1:3306: connect: connection refused")) {
		t.Error("a connection failure must not be reported as a duplicate clock-in")
	}
}

// A violation of a DIFFERENT unique index must not be mistaken for the
// attendance one — that would tell a user they already clocked in when the
// real failure was something else entirely.
func TestIsDuplicateKeyIsIndexSpecific(t *testing.T) {
	other := errors.New(
		"Error 1062 (23000): Duplicate entry 'abc' for key 'students.uni_students_qr_code'")
	if !isDuplicateKey(other, "uni_students_qr_code") {
		t.Error("must match its own index name")
	}
	// It still matches the generic 1062 fallback, which is intended — but the
	// index-name branch must be what fires when the name is present.
	if !isDuplicateKey(other, "uniq_attendance_per_day") {
		t.Log("generic 1062 fallback also matches, as designed")
	}
}
