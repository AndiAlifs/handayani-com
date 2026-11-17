package handlers

import (
	"strings"
	"testing"
	"time"

	"handayani-core/models"
)

func TestCatalogIsInternallyConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range NotificationCatalog {
		if seen[k.Type] {
			t.Errorf("duplicate notification type %q", k.Type)
		}
		seen[k.Type] = true

		if k.Audience != AudienceStudent && k.Audience != AudienceInstructor && k.Audience != AudienceLead {
			t.Errorf("%s: audience %q is not student, instructor or lead", k.Type, k.Audience)
		}
		if k.Trigger != TriggerEvent && k.Trigger != TriggerSchedule {
			t.Errorf("%s: trigger %q is neither event nor schedule", k.Type, k.Trigger)
		}
		if strings.TrimSpace(k.Default) == "" {
			t.Errorf("%s: has no default wording, so enabling it would send an empty message", k.Type)
		}
		if strings.TrimSpace(k.Label) == "" {
			t.Errorf("%s: has no label for the settings screen", k.Type)
		}
		// Every token in the shipped default must be one this kind can
		// substitute, or the message we ship would contain a literal
		// "{placeholder}" the first time it is sent.
		if msg := validateTemplate(k, k.Default); msg != "" {
			t.Errorf("%s: default template uses tokens it cannot fill: %s", k.Type, msg)
		}
		// A schedule kind with no lead time would fire at midnight or never.
		if k.Trigger == TriggerSchedule && !k.UsesLeadTime {
			t.Errorf("%s: a scheduled kind must use a lead time", k.Type)
		}
	}
	// The senders address types by constant; every one must be in the catalogue.
	for _, want := range []string{
		NotifyLeadWelcome, NotifyWelcome, NotifyStudentLink, NotifySessionReminder, NotifySessionStarted,
		NotifySessionDone, NotifyFeedbackRequest, NotifyFeedbackReceived,
		NotifyQuotaLow, NotifyDailySchedule,
	} {
		if !seen[want] {
			t.Errorf("sender references %q but the catalogue has no such kind", want)
		}
	}
}

func TestValidateTemplateRejectsForeignPlaceholders(t *testing.T) {
	instructorKind := kindByType[NotifyFeedbackReceived]

	if msg := validateTemplate(instructorKind, "Halo {instruktur}, {murid} memberi {rating}/5"); msg != "" {
		t.Fatalf("its own tokens should be accepted, got %q", msg)
	}
	// {sisa_kuota} is a student-facing token. An instructor template using it
	// would send a literal "{sisa_kuota}" to a real person.
	msg := validateTemplate(instructorKind, "Halo {instruktur}, sisa {sisa_kuota} jam")
	if msg == "" {
		t.Fatal("a student-only token must be rejected on an instructor template")
	}
	if !strings.Contains(msg, "{sisa_kuota}") {
		t.Fatalf("the message should name the offending token, got %q", msg)
	}
}

func TestTemplateTokensIgnoresProse(t *testing.T) {
	got := templateTokens("Halo {nama}, jam {jam} — bukan token: { ini } atau {")
	want := map[string]bool{"{nama}": true, "{jam}": true}
	if len(got) != len(want) {
		t.Fatalf("got %v, want exactly %v", got, want)
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("unexpected token %q", g)
		}
	}
}

func TestRenderTemplateLeavesUnknownTokens(t *testing.T) {
	got := renderTemplate("Halo {nama}, {typo} selamat", notifyVars{"{nama}": "Budi"})
	if !strings.Contains(got, "Halo Budi") {
		t.Fatalf("known token should substitute, got %q", got)
	}
	// A typo costs one odd word, not the whole message.
	if !strings.Contains(got, "{typo}") {
		t.Fatalf("unknown token should survive, got %q", got)
	}
}

func TestHoursTextUsesIndonesianDecimalComma(t *testing.T) {
	if got := hoursText(6.5); got != "6,50" {
		t.Fatalf("got %q, want 6,50", got)
	}
}

func TestPlanStartTimeCombinesDateAndClock(t *testing.T) {
	plan := models.LearningPlan{
		ScheduledDate: time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC),
		StartTime:     "09:30",
	}
	got, err := planStartTime(plan, time.UTC)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := time.Date(2026, 9, 8, 9, 30, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	// A malformed clock must error rather than silently reminding at midnight.
	if _, err := planStartTime(models.LearningPlan{StartTime: "pagi"}, time.UTC); err == nil {
		t.Fatal("an unparseable start time should error")
	}
}

// The notification type IS the message-log context, so a type longer than that
// column makes the INSERT fail with "Data too long" — the message goes out but
// vanishes from the log, which is the one place anyone would look for it.
// "feedback_received" (17) did exactly that against the original varchar(16).
func TestCatalogFitsMessageLogContext(t *testing.T) {
	for _, k := range NotificationCatalog {
		if len(k.Type) > messageContextLimit {
			t.Errorf("%s: %d chars exceeds the %d-char context column, so its log row would be dropped",
				k.Type, len(k.Type), messageContextLimit)
		}
	}
	// The hand-written contexts share the column.
	for _, ctx := range []string{ContextManual, ContextChatbot, ContextWelcome, ContextStudentLink} {
		if len(ctx) > messageContextLimit {
			t.Errorf("context %q exceeds the %d-char column", ctx, messageContextLimit)
		}
	}
}
