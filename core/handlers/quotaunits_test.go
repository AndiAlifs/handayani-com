package handlers

import (
	"testing"
	"time"

	"handayani-core/models"
)

// Anything unrecognised must read as hours, because hours is what every row
// recorded before units existed already means. Defaulting the other way would
// reinterpret those balances.
func TestNormalizeQuotaUnitDefaultsToHours(t *testing.T) {
	for _, in := range []string{"", "jam", "hours", "JAM", "garbage", "Pertemuan"} {
		if got := NormalizeQuotaUnit(in); got != models.QuotaUnitHours {
			t.Errorf("NormalizeQuotaUnit(%q) = %q, want hours", in, got)
		}
	}
	if got := NormalizeQuotaUnit(models.QuotaUnitMeetings); got != models.QuotaUnitMeetings {
		t.Errorf("NormalizeQuotaUnit(pertemuan) = %q", got)
	}
}

func TestDeductionForHoursMatchesElapsedTime(t *testing.T) {
	in := time.Date(2026, 9, 8, 9, 0, 0, 0, time.UTC)
	out := in.Add(2 * time.Hour)
	if got := DeductionFor(models.QuotaUnitHours, in, out, 10); got != 2 {
		t.Errorf("got %v, want 2 hours", got)
	}
}

// The point of the meetings unit: a class that overran by 20 minutes costs the
// student one meeting, not 2.33 of anything.
func TestDeductionForMeetingsIgnoresTheClock(t *testing.T) {
	in := time.Date(2026, 9, 8, 9, 0, 0, 0, time.UTC)
	for _, d := range []time.Duration{time.Minute, 90 * time.Minute, 5 * time.Hour} {
		if got := DeductionFor(models.QuotaUnitMeetings, in, in.Add(d), 10); got != 1 {
			t.Errorf("a %v session deducted %v, want exactly 1 meeting", d, got)
		}
	}
}

// deducted_hours is a ledger: sum(deducted) must never exceed total_quota, or
// every report that adds the column up overstates it.
func TestDeductionForMeetingsIsCappedAtTheBalance(t *testing.T) {
	in := time.Date(2026, 9, 8, 9, 0, 0, 0, time.UTC)
	out := in.Add(90 * time.Minute)

	if got := DeductionFor(models.QuotaUnitMeetings, in, out, 0.5); got != 0.5 {
		t.Errorf("got %v, want the 0.5 they actually had", got)
	}
	if got := DeductionFor(models.QuotaUnitMeetings, in, out, 0); got != 0 {
		t.Errorf("got %v, want 0 with nothing left", got)
	}
	// A negative balance must not credit the student back.
	if got := DeductionFor(models.QuotaUnitMeetings, in, out, -3); got != 0 {
		t.Errorf("got %v, want 0 for a negative balance", got)
	}
}

// Scheduling has to agree with billing. Reserving clock hours against a
// meetings balance would let a student with 10 meetings book only three
// 3-hour lessons.
func TestPlanCommitmentForMeetingsIsOnePerLesson(t *testing.T) {
	if got := PlanCommitmentFor(models.QuotaUnitMeetings, "08:00", "11:00"); got != 1 {
		t.Errorf("a 3-hour slot committed %v, want 1 meeting", got)
	}
	if got := PlanCommitmentFor(models.QuotaUnitHours, "08:00", "11:00"); got != 3 {
		t.Errorf("hours mode committed %v, want 3", got)
	}
}

// A row with unparseable or inverted times is a bad row. It must not reserve
// under either unit — under 'jam' planDurationHours already returns 0, and
// 'pertemuan' must not turn that same bad row into a whole committed meeting.
func TestPlanCommitmentForRejectsBadRows(t *testing.T) {
	for _, c := range [][2]string{{"", ""}, {"10:00", "08:00"}, {"garbage", "x"}, {"09:00", "09:00"}} {
		if got := PlanCommitmentFor(models.QuotaUnitMeetings, c[0], c[1]); got != 0 {
			t.Errorf("PlanCommitmentFor(pertemuan, %q, %q) = %v, want 0", c[0], c[1], got)
		}
	}
}

// A meetings-based student books lessons by count, so the balance drains one
// per scheduled lesson regardless of how long each slot is.
func TestAvailableQuotaCountsMeetings(t *testing.T) {
	slots := []lessonSlot{{"08:00", "11:00"}, {"13:00", "16:00"}}
	if got := availableQuota(models.QuotaUnitMeetings, 10, slots); got != 8 {
		t.Errorf("got %v, want 8 meetings left", got)
	}
	// The same two slots eat six hours under the hours unit.
	if got := availableQuota(models.QuotaUnitHours, 10, slots); got != 4 {
		t.Errorf("got %v, want 4 hours left", got)
	}
}
