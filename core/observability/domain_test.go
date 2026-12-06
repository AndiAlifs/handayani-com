package observability

import "testing"

func TestWAHAStatusPreinitializedAndSwitches(t *testing.T) {
	// Pre-initialized states must exist even before SetWAHAStatus is called.
	for _, st := range []string{"WORKING", "STARTING", "SCAN_QR_CODE", "STOPPED", "FAILED"} {
		if _, ok := gatherMetricValue(t, "handayani_waha_session_status", map[string]string{"status": st}); !ok {
			t.Fatalf("expected pre-initialized handayani_waha_session_status{status=%q}", st)
		}
	}

	SetWAHAStatus("SCAN_QR_CODE")
	if v, _ := gatherMetricValue(t, "handayani_waha_session_status", map[string]string{"status": "SCAN_QR_CODE"}); v != 1 {
		t.Fatalf("SCAN_QR_CODE = %v, want 1", v)
	}
	if v, _ := gatherMetricValue(t, "handayani_waha_session_status", map[string]string{"status": "WORKING"}); v != 0 {
		t.Fatalf("WORKING = %v, want 0", v)
	}

	SetWAHAStatus("WORKING")
	if v, _ := gatherMetricValue(t, "handayani_waha_session_status", map[string]string{"status": "WORKING"}); v != 1 {
		t.Fatalf("WORKING = %v, want 1", v)
	}
	if v, _ := gatherMetricValue(t, "handayani_waha_session_status", map[string]string{"status": "SCAN_QR_CODE"}); v != 0 {
		t.Fatalf("SCAN_QR_CODE = %v, want 0", v)
	}
}

func TestQueueDepthAndSendPausedGauges(t *testing.T) {
	RegisterQueueDepth(func() float64 { return 7 })
	RegisterSendPaused(func() float64 { return 1 })

	if v, ok := gatherMetricValue(t, "handayani_whatsapp_queue_depth", nil); !ok || v != 7 {
		t.Fatalf("queue_depth = %v (ok=%v), want 7", v, ok)
	}
	if v, ok := gatherMetricValue(t, "handayani_whatsapp_send_paused", nil); !ok || v != 1 {
		t.Fatalf("send_paused = %v (ok=%v), want 1", v, ok)
	}
}

func TestPrimeCreatesCounterSeriesAtZero(t *testing.T) {
	PrimeWhatsAppMessages([]string{"prime_ctx"}, []string{"queued", "sent"})
	PrimeChatbotReplies("prime_outcome")
	PrimeAIProxyErrors("/prime/route")

	for _, c := range []struct {
		name   string
		labels map[string]string
	}{
		{"handayani_whatsapp_messages_total", map[string]string{"context": "prime_ctx", "status": "queued"}},
		{"handayani_whatsapp_messages_total", map[string]string{"context": "prime_ctx", "status": "sent"}},
		{"handayani_chatbot_replies_total", map[string]string{"outcome": "prime_outcome"}},
		{"handayani_ai_proxy_errors_total", map[string]string{"route": "/prime/route"}},
	} {
		v, ok := gatherMetricValue(t, c.name, c.labels)
		if !ok || v != 0 {
			t.Fatalf("%s%v = %v (present=%v), want a series at 0", c.name, c.labels, v, ok)
		}
	}
}
