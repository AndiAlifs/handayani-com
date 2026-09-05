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

// Only FAILURES spend the budget. Students overwhelmingly share one carrier-NAT
// or school-Wi-Fi address, so charging successful logins would lock the whole
// group out — see PublicStudentLogin.
func TestAttemptLimiterOnlyFailuresSpendBudget(t *testing.T) {
	lim := newAttemptLimiter(time.Hour, 2)

	// A successful request only ever consults blocked(), which must not count.
	for i := 0; i < 50; i++ {
		if lim.blocked("nat-ip") {
			t.Fatalf("blocked() consumed the budget on iteration %d", i)
		}
	}

	// Failures do count, and the cap still bites.
	lim.fail("nat-ip")
	if lim.blocked("nat-ip") {
		t.Fatal("1 failure against a cap of 2 should not block")
	}
	lim.fail("nat-ip")
	if !lim.blocked("nat-ip") {
		t.Fatal("2 failures against a cap of 2 should block the next attempt")
	}

	// An independent key keeps its own budget.
	if lim.blocked("other-ip") {
		t.Fatal("one IP's failures must not block another")
	}
}
