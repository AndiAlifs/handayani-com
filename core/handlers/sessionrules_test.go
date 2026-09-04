package handlers

import (
	"testing"
	"time"
)

func TestValidateSessionTimes(t *testing.T) {
	now := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)
	in := time.Date(2026, 9, 4, 8, 0, 0, 0, time.UTC)

	if err := ValidateSessionTimes(in, in.Add(2*time.Hour), now); err != nil {
		t.Errorf("a normal 2h session must be valid, got %v", err)
	}
	if err := ValidateSessionTimes(in, in, now); err == nil {
		t.Error("zero-length session must be rejected")
	}
	if err := ValidateSessionTimes(in, in.Add(-time.Hour), now); err == nil {
		t.Error("check-out before check-in must be rejected")
	}
	if err := ValidateSessionTimes(in, in.Add(13*time.Hour), now); err == nil {
		t.Error("a 13h session must be rejected (max 12h)")
	}
	if err := ValidateSessionTimes(in, now.Add(time.Hour), now); err == nil {
		t.Error("a check-out in the future must be rejected")
	}
	if err := ValidateSessionTimes(in, now.Add(2*time.Minute), now); err != nil {
		t.Errorf("small clock skew must be tolerated, got %v", err)
	}
}

// The ledger invariant: sum(deducted_hours) must equal total - remaining.
// Storing more than was actually taken makes every report that sums the column
// overstate, and AdminGetStudentSessions sums it into total_hours.
func TestComputeDeductionCapsAtRemainingQuota(t *testing.T) {
	in := time.Date(2026, 9, 4, 8, 0, 0, 0, time.UTC)

	if got := ComputeDeduction(in, in.Add(2*time.Hour), 6.5); got != 2 {
		t.Errorf("want 2, got %v", got)
	}
	if got := ComputeDeduction(in, in.Add(8*time.Hour), 6.5); got != 6.5 {
		t.Errorf("must cap at remaining quota: want 6.5, got %v", got)
	}
	if got := ComputeDeduction(in, in.Add(-time.Hour), 6.5); got != 0 {
		t.Errorf("negative elapsed must floor at 0, got %v", got)
	}
	if got := ComputeDeduction(in, in.Add(2*time.Hour), 0); got != 0 {
		t.Errorf("no quota means no deduction, got %v", got)
	}
	if got := ComputeDeduction(in, in.Add(90*time.Minute), 6.5); got != 1.5 {
		t.Errorf("want 1.5, got %v", got)
	}
}

func TestScanBlockers(t *testing.T) {
	if got := ScanBlockers(true, 6.5, false); len(got) != 0 {
		t.Errorf("a startable session must have no blockers, got %v", got)
	}
	if got := ScanBlockers(false, 6.5, false); len(got) != 1 || got[0] != "student_inactive" {
		t.Errorf("want [student_inactive], got %v", got)
	}
	if got := ScanBlockers(true, 0, false); len(got) != 1 || got[0] != "quota_exhausted" {
		t.Errorf("want [quota_exhausted], got %v", got)
	}
	if got := ScanBlockers(true, 6.5, true); len(got) != 1 || got[0] != "instructor_has_active_session" {
		t.Errorf("want [instructor_has_active_session], got %v", got)
	}
	// All three at once, so the confirm screen can list every reason rather
	// than surfacing them one 400 at a time.
	if got := ScanBlockers(false, 0, true); len(got) != 3 {
		t.Errorf("want 3 blockers, got %v", got)
	}
}
