package handlers

// Pure decision logic for student sessions.
//
// These live apart from the handlers deliberately: AutoMigrate(&Student{})
// cannot run on sqlite (GORM follows the Instructor association, and
// users.role is a MySQL enum), so DB-backed handler tests are not possible
// here. Keeping the rules pure is the only way to test them, and it keeps the
// handlers thin.

import (
	"errors"
	"time"
)

// MaxSessionHours bounds an instructor-supplied custom time range. Without it
// a mistyped date deducts an arbitrary number of hours, wiping the student's
// paid balance and auto-archiving them.
const MaxSessionHours = 12.0

// clockSkewTolerance allows a device clock slightly ahead of the server's.
const clockSkewTolerance = 5 * time.Minute

var (
	ErrCheckOutNotAfterCheckIn = errors.New("Jam selesai harus setelah jam mulai")
	ErrSessionTooLong          = errors.New("Durasi sesi melebihi 12 jam — periksa jam yang dimasukkan")
	ErrCheckOutInFuture        = errors.New("Jam selesai tidak boleh di masa depan")
)

// ValidateSessionTimes bounds a check-in/check-out pair before it is allowed to
// move quota.
func ValidateSessionTimes(checkIn, checkOut, now time.Time) error {
	if !checkOut.After(checkIn) {
		return ErrCheckOutNotAfterCheckIn
	}
	if checkOut.Sub(checkIn).Hours() > MaxSessionHours {
		return ErrSessionTooLong
	}
	if checkOut.After(now.Add(clockSkewTolerance)) {
		return ErrCheckOutInFuture
	}
	return nil
}

// ComputeDeduction returns the hours to take off a student's quota, floored at
// zero and capped at what they actually have. The cap keeps the ledger honest:
// deducted_hours is what was taken, so sum(deducted_hours) always equals
// total_quota - remaining_quota. Recording elapsed time instead would let
// reports that sum the column exceed the student's total.
func ComputeDeduction(checkIn, checkOut time.Time, remainingQuota float64) float64 {
	elapsed := roundTo2(checkOut.Sub(checkIn).Hours())
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > remainingQuota {
		elapsed = roundTo2(remainingQuota)
	}
	if elapsed < 0 {
		elapsed = 0
	}
	return elapsed
}

// ScanBlockers lists every machine-readable reason a session could not start,
// so the confirm screen explains the problem before the instructor commits
// rather than surfacing one 400 after the fact. Order is stable for tests.
func ScanBlockers(isActive bool, remainingQuota float64, instructorHasOpenSession bool) []string {
	blockers := []string{}
	if !isActive {
		blockers = append(blockers, "student_inactive")
	}
	if remainingQuota <= 0 {
		blockers = append(blockers, "quota_exhausted")
	}
	if instructorHasOpenSession {
		blockers = append(blockers, "instructor_has_active_session")
	}
	return blockers
}
