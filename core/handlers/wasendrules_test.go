package handlers

import (
	"testing"
	"time"

	"handayani-core/models"
)

// testPolicy is a permissive baseline each case narrows, so a test only states
// the limit it is about.
func testPolicy() models.WhatsAppSendPolicy {
	return models.WhatsAppSendPolicy{
		MaxPerMinute:        10,
		MaxPerHour:          100,
		MaxPerDay:           1000,
		MaxPerContactPerDay: 5,
	}
}

func at(hour, min int) time.Time {
	return time.Date(2026, 9, 6, hour, min, 0, 0, time.Local)
}

func TestEvaluateSendPolicyAllowsWithinLimits(t *testing.T) {
	v := evaluateSendPolicy(testPolicy(), sendWindow{}, at(10, 0), 0)
	if !v.Send {
		t.Fatalf("blocked with empty windows: %+v", v)
	}
}

func TestEvaluateSendPolicyEnforcesEachWindow(t *testing.T) {
	cases := []struct {
		name   string
		w      sendWindow
		reason string
	}{
		{"per minute", sendWindow{Minute: 10, Hour: 10, Day: 10}, holdPerMinute},
		{"per hour", sendWindow{Hour: 100, Day: 100}, holdPerHour},
		{"per day", sendWindow{Day: 1000}, holdPerDay},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := at(10, 0)
			v := evaluateSendPolicy(testPolicy(), tc.w, now, 0)
			if v.Send {
				t.Fatal("allowed a send past the cap")
			}
			if v.Reason != tc.reason {
				t.Fatalf("reason = %q, want %q", v.Reason, tc.reason)
			}
			if v.Scope != deferGlobal {
				t.Fatalf("scope = %q; a spent shared budget blocks everyone", v.Scope)
			}
			if !v.RetryAt.After(now) {
				t.Fatalf("retry at %v is not in the future", v.RetryAt)
			}
		})
	}
}

// The day cap must wait for local midnight rather than re-checking forever.
func TestDayCapRetriesAtMidnight(t *testing.T) {
	now := at(22, 30)
	p := testPolicy()
	v := evaluateSendPolicy(p, sendWindow{Day: p.MaxPerDay}, now, 0)
	want := time.Date(2026, 9, 7, 0, 0, 0, 0, time.Local)
	if !v.RetryAt.Equal(want) {
		t.Fatalf("retry = %v, want %v", v.RetryAt, want)
	}
}

func TestGapIsEnforcedFromLastSend(t *testing.T) {
	now := at(10, 0)
	w := sendWindow{LastSentAt: now.Add(-3 * time.Second)}
	v := evaluateSendPolicy(testPolicy(), w, now, 10*time.Second)
	if v.Send || v.Reason != holdGap {
		t.Fatalf("expected a gap hold, got %+v", v)
	}
	if want := w.LastSentAt.Add(10 * time.Second); !v.RetryAt.Equal(want) {
		t.Fatalf("retry = %v, want %v", v.RetryAt, want)
	}

	w.LastSentAt = now.Add(-11 * time.Second)
	if v := evaluateSendPolicy(testPolicy(), w, now, 10*time.Second); !v.Send {
		t.Fatalf("gap elapsed but still held: %+v", v)
	}
}

// The very first message after a restart has no previous send to measure
// against and must not be held for a gap that cannot be computed.
func TestGapSkippedWhenNothingSentYet(t *testing.T) {
	v := evaluateSendPolicy(testPolicy(), sendWindow{}, at(10, 0), time.Minute)
	if !v.Send {
		t.Fatalf("first-ever send held: %+v", v)
	}
}

// A contact at their daily cap must defer only THEIR message. A global scope
// here would let one over-messaged student stall the whole queue.
func TestContactCapDefersOnlyThatMessage(t *testing.T) {
	p := testPolicy()
	v := evaluateSendPolicy(p, sendWindow{ContactDay: p.MaxPerContactPerDay}, at(10, 0), 0)
	if v.Send {
		t.Fatal("allowed a send past the per-contact cap")
	}
	if v.Scope != deferMessage {
		t.Fatalf("scope = %q, want %q so the queue keeps draining", v.Scope, deferMessage)
	}
	if v.Reason != holdPerContact {
		t.Fatalf("reason = %q", v.Reason)
	}
}

func TestPausedBlocksEverything(t *testing.T) {
	p := testPolicy()
	p.Paused = true
	v := evaluateSendPolicy(p, sendWindow{}, at(10, 0), 0)
	if v.Send || v.Reason != holdPaused || v.Scope != deferGlobal {
		t.Fatalf("pause did not hold: %+v", v)
	}
}

// Pause is checked before the per-contact cap on purpose: otherwise a capped
// contact's message would be pushed to tomorrow during a pause that was going
// to lift in a minute.
func TestPauseTakesPrecedenceOverContactCap(t *testing.T) {
	p := testPolicy()
	p.Paused = true
	v := evaluateSendPolicy(p, sendWindow{ContactDay: 99}, at(10, 0), 0)
	if v.Reason != holdPaused {
		t.Fatalf("reason = %q, want %q", v.Reason, holdPaused)
	}
}

func TestQuietHoursWrapMidnight(t *testing.T) {
	p := testPolicy()
	p.QuietHoursEnabled = true
	p.QuietStartMinutes, p.QuietEndMinutes = 21*60, 7*60

	quiet := []time.Time{at(21, 0), at(23, 59), at(0, 30), at(6, 59)}
	for _, now := range quiet {
		if !inQuietHours(p, now) {
			t.Errorf("%s should be inside quiet hours", now.Format("15:04"))
		}
	}
	loud := []time.Time{at(7, 0), at(12, 0), at(20, 59)}
	for _, now := range loud {
		if inQuietHours(p, now) {
			t.Errorf("%s should be outside quiet hours", now.Format("15:04"))
		}
	}
}

// A message written at 23:00 leaves at 07:00 the next day — one hold, not 480
// retries.
func TestQuietHoursEndCrossesToNextMorning(t *testing.T) {
	p := testPolicy()
	p.QuietHoursEnabled = true
	p.QuietStartMinutes, p.QuietEndMinutes = 21*60, 7*60

	got := quietHoursEnd(p, at(23, 0))
	if want := time.Date(2026, 9, 7, 7, 0, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("end = %v, want %v", got, want)
	}
	// Before midnight the same window ends this morning's 07:00 tomorrow, but
	// at 01:00 it is still today's.
	if got := quietHoursEnd(p, at(1, 0)); !got.Equal(at(7, 0)) {
		t.Fatalf("end = %v, want %v", got, at(7, 0))
	}
}

// Equal bounds mean "off". Reading them as a 24-hour window would silently
// stop every message, which is the opposite of what clearing the fields means.
func TestQuietHoursEqualBoundsMeansDisabled(t *testing.T) {
	p := testPolicy()
	p.QuietHoursEnabled = true
	p.QuietStartMinutes, p.QuietEndMinutes = 8*60, 8*60
	for h := 0; h < 24; h++ {
		if inQuietHours(p, at(h, 0)) {
			t.Fatalf("%02d:00 read as quiet with equal bounds", h)
		}
	}
}

// ==================== OPT-OUT KEYWORDS ====================

func TestClassifyOptOutMessage(t *testing.T) {
	cases := []struct {
		body    string
		out, in bool
	}{
		{"STOP", true, false},
		{"stop.", true, false},
		{"  Berhenti  ", true, false},
		{"unsubscribe", true, false},
		{"jangan kirim", true, false},
		{"MULAI", false, true},
		{"lanjut!", false, true},
		{"", false, false},
		// The whole point: an opt-out keyword INSIDE a sentence is not a
		// request to unsubscribe. Substring matching here would silently cut
		// students off from every notification.
		{"jam berapa saya berhenti latihan?", false, false},
		{"stop dulu ya besok lanjut", false, false},
		{"kak mau tanya jadwal", false, false},
		{"tolong stop kirim pesan promo", false, false},
	}
	for _, tc := range cases {
		out, in := classifyOptOutMessage(tc.body)
		if out != tc.out || in != tc.in {
			t.Errorf("%q → (out=%v in=%v), want (out=%v in=%v)", tc.body, out, in, tc.out, tc.in)
		}
	}
}

// ==================== VALIDATION ====================

func TestValidateSendPolicyAcceptsDefaults(t *testing.T) {
	if msg := validateSendPolicy(defaultSendPolicy()); msg != "" {
		t.Fatalf("shipped defaults rejected: %s", msg)
	}
}

// Zero must be rejected, not read as unlimited: a manager typing 0 into "max
// per day" means stop, and they have a Pause switch for that.
func TestValidateSendPolicyRejectsZeroAndOutOfRange(t *testing.T) {
	cases := map[string]func(*models.WhatsAppSendPolicy){
		"zero per minute":     func(p *models.WhatsAppSendPolicy) { p.MaxPerMinute = 0 },
		"zero per hour":       func(p *models.WhatsAppSendPolicy) { p.MaxPerHour = 0 },
		"zero per day":        func(p *models.WhatsAppSendPolicy) { p.MaxPerDay = 0 },
		"zero per contact":    func(p *models.WhatsAppSendPolicy) { p.MaxPerContactPerDay = 0 },
		"negative gap":        func(p *models.WhatsAppSendPolicy) { p.MinGapSeconds = -1 },
		"negative jitter":     func(p *models.WhatsAppSendPolicy) { p.JitterSeconds = -1 },
		"per minute too high": func(p *models.WhatsAppSendPolicy) { p.MaxPerMinute = 61 },
		"quiet start high":    func(p *models.WhatsAppSendPolicy) { p.QuietStartMinutes = 1440 },
		"quiet end negative":  func(p *models.WhatsAppSendPolicy) { p.QuietEndMinutes = -1 },
	}
	for name, mutate := range cases {
		p := defaultSendPolicy()
		mutate(&p)
		if msg := validateSendPolicy(p); msg == "" {
			t.Errorf("%s was accepted", name)
		}
	}
}

// The defaults must actually throttle. A default that limits nothing would
// ship the ban risk it exists to remove.
func TestDefaultPolicyIsConservative(t *testing.T) {
	p := defaultSendPolicy()
	if p.Paused {
		t.Error("shipped paused; the queue would silently hold everything")
	}
	if p.MaxPerMinute > 10 || p.MaxPerDay > 500 {
		t.Errorf("defaults too permissive: %d/min %d/day", p.MaxPerMinute, p.MaxPerDay)
	}
	if p.MinGapSeconds < 5 {
		t.Errorf("default gap %ds is too tight to look human", p.MinGapSeconds)
	}
	if p.JitterSeconds <= 0 {
		t.Error("no jitter by default; identical intervals are the automation fingerprint")
	}
	if !p.QuietHoursEnabled {
		t.Error("quiet hours off by default; 03:00 messages earn blocks")
	}
}
