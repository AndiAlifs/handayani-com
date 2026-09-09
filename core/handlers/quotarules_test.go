package handlers

import (
	"testing"

	"handayani-core/models"
)

func TestPlanDurationHours(t *testing.T) {
	cases := []struct {
		start, end string
		want       float64
	}{
		{"08:00", "10:00", 2},
		{"08:00", "09:30", 1.5},
		{"13:15", "14:00", 0.75},
		{"08:00", "08:00", 0},  // zero-length
		{"10:00", "08:00", 0},  // reversed: not negative hours
		{"", "10:00", 0},       // unparseable
		{"08:00", "", 0},       // unparseable
		{"garbage", "x", 0},    // unparseable
		{"00:00", "23:59", 23.98},
	}
	for _, c := range cases {
		if got := planDurationHours(c.start, c.end); got != c.want {
			t.Errorf("planDurationHours(%q, %q) = %v, want %v", c.start, c.end, got, c.want)
		}
	}
}

func TestCommittedHours(t *testing.T) {
	if got := committedHours(models.QuotaUnitHours, nil); got != 0 {
		t.Errorf("no slots must commit 0 hours, got %v", got)
	}
	slots := []lessonSlot{
		{"08:00", "10:00"}, // 2
		{"13:00", "14:30"}, // 1.5
		{"10:00", "08:00"}, // reversed, contributes 0 rather than -2
	}
	if got := committedHours(models.QuotaUnitHours, slots); got != 3.5 {
		t.Errorf("want 3.5, got %v", got)
	}
}

// The bug: scheduling reserved against remaining_quota_hours alone, ignoring
// lessons already on the calendar, so repeated calls booked more hours than
// the student had paid for.
func TestAvailableQuota(t *testing.T) {
	if got := availableQuota(models.QuotaUnitHours, 10, nil); got != 10 {
		t.Errorf("nothing planned means the whole balance is available, got %v", got)
	}
	if got := availableQuota(models.QuotaUnitHours, 10, []lessonSlot{{"08:00", "10:00"}}); got != 8 {
		t.Errorf("want 8, got %v", got)
	}
	// Already fully booked — further scheduling must see zero, not the raw
	// remaining balance.
	if got := availableQuota(models.QuotaUnitHours, 4, []lessonSlot{{"08:00", "10:00"}, {"13:00", "15:00"}}); got != 0 {
		t.Errorf("want 0, got %v", got)
	}
	// Over-committed from before this fix existed: clamp at zero rather than
	// reporting negative availability.
	if got := availableQuota(models.QuotaUnitHours, 2, []lessonSlot{{"08:00", "12:00"}}); got != 0 {
		t.Errorf("want 0 (clamped), got %v", got)
	}
}
