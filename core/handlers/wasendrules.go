package handlers

// Outbound rate-policy decisions, as pure functions.
//
// Kept free of the DB for the reason CLAUDE.md gives: the student/session
// tables cannot be AutoMigrated on sqlite, so a handler test cannot reach a
// real database. Everything that decides *whether* a message may leave lives
// here and is unit-tested; waqueue.go does the counting and the sending.

import (
	"strings"
	"time"

	"handayani-core/models"
)

// Deferral scopes. A global block stops the whole pass — the budget is spent,
// so the next message in line cannot go either. A per-message block only
// defers that one row, because a contact who has had their daily quota must
// not stall the queue behind them (head-of-line blocking would turn one
// over-messaged student into a total outage).
const (
	deferGlobal  = "global"
	deferMessage = "message"
)

// Reasons, surfaced in the UI and stored on the held row so a message that has
// not gone out yet is explicable without reading the logs.
const (
	holdPaused     = "paused"
	holdQuietHours = "quiet_hours"
	holdPerMinute  = "rate_minute"
	holdPerHour    = "rate_hour"
	holdPerDay     = "rate_day"
	holdGap        = "min_gap"
	holdPerContact = "contact_daily_cap"
)

// sendWindow is the observed state the policy is evaluated against: how many
// messages have actually gone out over each window, and when the last one did.
type sendWindow struct {
	// LastSentAt is the zero time when nothing has ever been sent.
	LastSentAt time.Time
	Minute     int
	Hour       int
	Day        int
	// ContactDay counts only the intended recipient of the message under
	// consideration.
	ContactDay int
}

// sendVerdict is the answer for one message.
type sendVerdict struct {
	Send bool
	// RetryAt is when to look again; never in the past for a hold.
	RetryAt time.Time
	Reason  string
	Scope   string
}

// evaluateSendPolicy decides whether one message may go out now.
//
// gap is the already-jittered spacing to enforce since the previous send; the
// caller randomises it so this function stays deterministic and testable.
//
// Order matters. The absolute checks come first, and the per-contact cap comes
// last so a message is only ever deferred individually once the shared budget
// has been shown to allow it — otherwise a capped contact would have its
// schedule pushed to tomorrow during a pause that was going to lift in a
// minute.
func evaluateSendPolicy(p models.WhatsAppSendPolicy, w sendWindow, now time.Time, gap time.Duration) sendVerdict {
	if p.Paused {
		// A minute, not forever: un-pausing should not require a restart to
		// take effect. The worker is also signalled directly when the policy
		// is saved, so this is only the fallback.
		return hold(now.Add(time.Minute), holdPaused, deferGlobal)
	}

	if inQuietHours(p, now) {
		return hold(quietHoursEnd(p, now), holdQuietHours, deferGlobal)
	}

	// Sliding windows. Retry granularity is coarse on purpose: re-evaluating a
	// day cap once a minute costs one COUNT and is always correct, whereas
	// computing a sliding window's exact expiry needs the timestamp of the
	// oldest send inside it and goes wrong the moment a send is retried.
	if p.MaxPerDay > 0 && w.Day >= p.MaxPerDay {
		return hold(startOfNextDay(now), holdPerDay, deferGlobal)
	}
	if p.MaxPerHour > 0 && w.Hour >= p.MaxPerHour {
		return hold(now.Add(time.Minute), holdPerHour, deferGlobal)
	}
	if p.MaxPerMinute > 0 && w.Minute >= p.MaxPerMinute {
		return hold(now.Add(5*time.Second), holdPerMinute, deferGlobal)
	}

	// Pacing. Skipped when nothing has been sent yet, so the first message
	// after a restart is not held for a gap it cannot measure.
	if !w.LastSentAt.IsZero() && gap > 0 {
		if next := w.LastSentAt.Add(gap); next.After(now) {
			return hold(next, holdGap, deferGlobal)
		}
	}

	if p.MaxPerContactPerDay > 0 && w.ContactDay >= p.MaxPerContactPerDay {
		return hold(startOfNextDay(now), holdPerContact, deferMessage)
	}

	return sendVerdict{Send: true}
}

func hold(retryAt time.Time, reason, scope string) sendVerdict {
	return sendVerdict{RetryAt: retryAt, Reason: reason, Scope: scope}
}

// minutesOfDay is the wall-clock position the quiet-hours comparisons use.
func minutesOfDay(t time.Time) int { return t.Hour()*60 + t.Minute() }

// inQuietHours reports whether now falls inside the do-not-disturb window.
//
// Equal bounds mean "no window" rather than "all day": a manager who clears
// both fields expects quiet hours off, and reading it as 24h would silently
// stop every message.
func inQuietHours(p models.WhatsAppSendPolicy, now time.Time) bool {
	if !p.QuietHoursEnabled || p.QuietStartMinutes == p.QuietEndMinutes {
		return false
	}
	m := minutesOfDay(now)
	if p.QuietStartMinutes < p.QuietEndMinutes {
		return m >= p.QuietStartMinutes && m < p.QuietEndMinutes
	}
	// Wraps midnight, e.g. 21:00 to 07:00.
	return m >= p.QuietStartMinutes || m < p.QuietEndMinutes
}

// quietHoursEnd is the next instant the window is over. Used as the retry time
// so a message written at midnight leaves at 07:00 rather than being retried
// 420 times.
func quietHoursEnd(p models.WhatsAppSendPolicy, now time.Time) time.Time {
	end := startOfDay(now).Add(time.Duration(p.QuietEndMinutes) * time.Minute)
	if !end.After(now) {
		end = end.AddDate(0, 0, 1)
	}
	return end
}

// startOfDay and startOfNextDay bound the daily counters in LOCAL time — the
// day a human means, not a UTC day.
func startOfDay(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

func startOfNextDay(now time.Time) time.Time { return startOfDay(now).AddDate(0, 0, 1) }

// ==================== OPT-OUT KEYWORDS ====================

// Opt-out and opt-back-in keywords, Indonesian first.
var (
	optOutKeywords = []string{"stop", "berhenti", "unsubscribe", "berhenti langganan", "stop promo", "jangan kirim"}
	optInKeywords  = []string{"mulai", "start", "lanjut", "subscribe", "aktifkan", "daftar lagi"}
)

// classifyOptOutMessage reads an inbound body as an opt-out or opt-in request.
//
// Matches the WHOLE normalised message, never a substring. That is the entire
// difficulty of the feature: as a substring, "berhenti" would unsubscribe a
// student who wrote "jam berapa saya berhenti latihan?", and an opt-out nobody
// asked for is indistinguishable from the system being broken.
func classifyOptOutMessage(body string) (optOut, optIn bool) {
	norm := normalizeKeyword(body)
	if norm == "" {
		return false, false
	}
	for _, k := range optOutKeywords {
		if norm == k {
			return true, false
		}
	}
	for _, k := range optInKeywords {
		if norm == k {
			return false, true
		}
	}
	return false, false
}

// normalizeKeyword lowercases, strips surrounding punctuation and collapses
// inner whitespace, so "STOP.", " Stop " and "stop!" are one keyword.
func normalizeKeyword(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Trim(s, ".!?,;:'\"()[]-_*")
	return strings.Join(strings.Fields(s), " ")
}

// ==================== POLICY VALIDATION ====================

// Bounds for the editable policy fields. The upper bounds are sanity rails,
// not recommendations: 60/minute is already far past anything survivable.
const (
	maxPerMinuteCeiling  = 60
	maxPerHourCeiling    = 2000
	maxPerDayCeiling     = 20000
	maxGapSecondsCeiling = 600
	maxPerContactCeiling = 100
	minutesInDay         = 24 * 60
)

// validateSendPolicy returns an Indonesian message for the first invalid field,
// or "" when the policy is usable.
//
// Zero is rejected for the ceilings rather than read as "unlimited": a manager
// typing 0 into "max per day" means "stop sending", and they have a Pause
// switch for that. Reading it as unlimited would do the opposite of what they
// asked, on the one setting where being wrong costs the account.
func validateSendPolicy(p models.WhatsAppSendPolicy) string {
	switch {
	case p.MaxPerMinute < 1 || p.MaxPerMinute > maxPerMinuteCeiling:
		return "Batas per menit harus antara 1 dan 60."
	case p.MaxPerHour < 1 || p.MaxPerHour > maxPerHourCeiling:
		return "Batas per jam harus antara 1 dan 2.000."
	case p.MaxPerDay < 1 || p.MaxPerDay > maxPerDayCeiling:
		return "Batas per hari harus antara 1 dan 20.000."
	case p.MinGapSeconds < 0 || p.MinGapSeconds > maxGapSecondsCeiling:
		return "Jeda minimum harus antara 0 dan 600 detik."
	case p.JitterSeconds < 0 || p.JitterSeconds > maxGapSecondsCeiling:
		return "Variasi jeda harus antara 0 dan 600 detik."
	case p.MaxPerContactPerDay < 1 || p.MaxPerContactPerDay > maxPerContactCeiling:
		return "Batas per kontak per hari harus antara 1 dan 100."
	case p.QuietStartMinutes < 0 || p.QuietStartMinutes >= minutesInDay:
		return "Jam mulai senyap tidak terbaca. Pilih jamnya lagi."
	case p.QuietEndMinutes < 0 || p.QuietEndMinutes >= minutesInDay:
		return "Jam selesai senyap tidak terbaca. Pilih jamnya lagi."
	}
	return ""
}
