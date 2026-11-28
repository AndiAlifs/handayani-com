package handlers

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgDup is the shape pgx produces for a unique violation, wrapped as GORM
// returns it.
func pgDup(constraint string) error {
	return fmt.Errorf("create: %w", &pgconn.PgError{
		Severity:       "ERROR",
		Code:           "23505",
		Message:        fmt.Sprintf("duplicate key value violates unique constraint %q", constraint),
		ConstraintName: constraint,
	})
}

func TestIsDuplicateAttendance(t *testing.T) {
	if !isDuplicateAttendance(pgDup("uniq_attendance_per_day")) {
		t.Error("must recognise the uniq_attendance_per_day violation")
	}

	// Same class of error before the index exists under that name.
	if !isDuplicateAttendance(pgDup("attendances_pkey")) {
		t.Error("must recognise a generic unique violation")
	}

	if isDuplicateAttendance(nil) {
		t.Error("nil is not a duplicate-key error")
	}
	deadlock := &pgconn.PgError{Code: "40P01", Message: "deadlock detected"}
	if isDuplicateAttendance(deadlock) {
		t.Error("a deadlock must not be reported as a duplicate clock-in")
	}
	if isDuplicateAttendance(errors.New("dial tcp 127.0.0.1:5432: connect: connection refused")) {
		t.Error("a connection failure must not be reported as a duplicate clock-in")
	}
}

// The index name is matched in the text even when the error is not typed (a
// wrapped or re-stringified error), which is what the sqlite tests produce.
func TestIsDuplicateKeyIsIndexSpecific(t *testing.T) {
	other := errors.New(`UNIQUE constraint failed: index 'uni_students_qr_code'`)
	if !isDuplicateKey(other, "uni_students_qr_code") {
		t.Error("must match its own index name")
	}
	if isDuplicateKey(other, "uniq_attendance_per_day") {
		t.Error("an untyped error naming another index must not match")
	}
}
