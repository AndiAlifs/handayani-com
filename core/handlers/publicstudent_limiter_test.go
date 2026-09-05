package handlers

import (
	"testing"
	"time"
)

func TestAttemptLimiterCapsWithinWindow(t *testing.T) {
	lim := newAttemptLimiter(time.Hour, 3)
	// The first `max` attempts are within the cap.
	for i := 1; i <= 3; i++ {
		if lim.exceeded("k") {
			t.Fatalf("attempt %d was unexpectedly over the cap", i)
		}
	}
	// The next attempt exceeds it.
	if !lim.exceeded("k") {
		t.Fatalf("the 4th attempt should exceed a cap of 3")
	}
	// A different key keeps its own independent budget.
	if lim.exceeded("other") {
		t.Fatalf("an independent key should not be over the cap")
	}
}

func TestAttemptLimiterResetsAfterWindow(t *testing.T) {
	lim := newAttemptLimiter(30*time.Millisecond, 1)
	if lim.exceeded("k") {
		t.Fatalf("first attempt should be within the cap")
	}
	if !lim.exceeded("k") {
		t.Fatalf("second attempt should exceed a cap of 1")
	}
	time.Sleep(45 * time.Millisecond)
	if lim.exceeded("k") {
		t.Fatalf("after the window elapsed, the count should have reset")
	}
}
