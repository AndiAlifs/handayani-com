package handlers

import (
	"testing"

	"handayani-core/observability"
)

// seriesExists reports whether the registry holds a series with exactly these
// labels, whatever its value (metricVal cannot tell a missing series from 0).
func seriesExists(t *testing.T, name string, labels map[string]string) bool {
	t.Helper()
	fams, err := observability.Registry.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	for _, fam := range fams {
		if fam.GetName() != name {
			continue
		}
		for _, m := range fam.GetMetric() {
			if labelsMatch(m.GetLabel(), labels) {
				return true
			}
		}
	}
	return false
}

func TestPrimeMetricsCreatesDomainSeries(t *testing.T) {
	PrimeMetrics()

	for _, ctx := range []string{ContextManual, ContextChatbot, NotifySessionReminder, NotifyDailySchedule} {
		for _, st := range []string{statusQueued, statusBlocked, statusSent, statusFailed} {
			if !seriesExists(t, "handayani_whatsapp_messages_total", map[string]string{"context": ctx, "status": st}) {
				t.Errorf("no handayani_whatsapp_messages_total{context=%q,status=%q}", ctx, st)
			}
		}
	}
	for _, o := range chatbotOutcomes {
		if !seriesExists(t, "handayani_chatbot_replies_total", map[string]string{"outcome": o}) {
			t.Errorf("no handayani_chatbot_replies_total{outcome=%q}", o)
		}
	}
}

func TestWhatsAppContextsHasNoDuplicates(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range whatsAppContexts() {
		if seen[c] {
			t.Fatalf("context %q listed twice", c)
		}
		seen[c] = true
	}
	if !seen[NotifyLeadWelcome] || !seen[ContextStudentLink] {
		t.Fatalf("contexts missing a notification or fixed context: %v", whatsAppContexts())
	}
}
