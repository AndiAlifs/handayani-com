package handlers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/observability"
	"handayani-core/whatsapp"

	"github.com/gin-gonic/gin"
	dto "github.com/prometheus/client_model/go"
)

func metricVal(t *testing.T, name string, labels map[string]string) float64 {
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
				if m.Counter != nil {
					return m.Counter.GetValue()
				}
				if m.Gauge != nil {
					return m.Gauge.GetValue()
				}
			}
		}
	}
	return 0
}

func labelsMatch(pairs []*dto.LabelPair, want map[string]string) bool {
	got := make(map[string]string, len(pairs))
	for _, p := range pairs {
		got[p.GetName()] = p.GetValue()
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

func TestEnqueueCountsByContext(t *testing.T) {
	setupWADB(t)
	beforeQueued := metricVal(t, "handayani_whatsapp_messages_total", map[string]string{
		"context": NotifyLeadWelcome, "status": "queued",
	})
	if _, err := SendAndLog("628111@c.us", "Halo", NotifyLeadWelcome, nil); err != nil {
		t.Fatalf("SendAndLog: %v", err)
	}
	if got := metricVal(t, "handayani_whatsapp_messages_total", map[string]string{
		"context": NotifyLeadWelcome, "status": "queued",
	}) - beforeQueued; got != 1 {
		t.Fatalf("queued delta = %v, want 1", got)
	}

	if _, err := recordOptOut("628222@c.us", "keyword", "STOP"); err != nil {
		t.Fatalf("recordOptOut: %v", err)
	}
	beforeBlocked := metricVal(t, "handayani_whatsapp_messages_total", map[string]string{
		"context": NotifyLeadWelcome, "status": "blocked",
	})
	_, err := SendAndLog("628222@c.us", "Halo", NotifyLeadWelcome, nil)
	if !errors.Is(err, ErrOptedOut) {
		t.Fatalf("err = %v, want ErrOptedOut", err)
	}
	if got := metricVal(t, "handayani_whatsapp_messages_total", map[string]string{
		"context": NotifyLeadWelcome, "status": "blocked",
	}) - beforeBlocked; got != 1 {
		t.Fatalf("blocked delta = %v, want 1", got)
	}
}

func TestSendOutcomesCounted(t *testing.T) {
	setupWADB(t)
	rec, err := SendAndLog("628333@c.us", "Hi", ContextWelcome, nil)
	if err != nil {
		t.Fatalf("SendAndLog: %v", err)
	}
	beforeSent := metricVal(t, "handayani_whatsapp_messages_total", map[string]string{
		"context": ContextWelcome, "status": "sent",
	})
	markQueuedSent(&rec, "WAHA-1")
	if got := metricVal(t, "handayani_whatsapp_messages_total", map[string]string{
		"context": ContextWelcome, "status": "sent",
	}) - beforeSent; got != 1 {
		t.Fatalf("sent delta = %v, want 1", got)
	}

	rec2, err := SendAndLog("628444@c.us", "Hi2", ContextStudentLink, nil)
	if err != nil {
		t.Fatalf("SendAndLog: %v", err)
	}
	rec2.Attempts = maxSendAttempts - 1
	beforeFailed := metricVal(t, "handayani_whatsapp_messages_total", map[string]string{
		"context": ContextStudentLink, "status": "failed",
	})
	retryOrFail(&rec2, errors.New("waha down"))
	if got := metricVal(t, "handayani_whatsapp_messages_total", map[string]string{
		"context": ContextStudentLink, "status": "failed",
	}) - beforeFailed; got != 1 {
		t.Fatalf("failed delta = %v, want 1", got)
	}
}

func TestChatbotOutcomes(t *testing.T) {
	setupWADB(t)
	wa := stubWAHA(t)
	defer wa.Close()

	var seenReq map[string]any
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&seenReq)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"reply": "Biaya SIM A Rp500.000", "citations": []string{"kursus-1"}, "fallback": false,
		})
	}))
	defer ai.Close()
	t.Setenv("AI_SERVICE_URL", ai.URL)
	t.Setenv("CHAT_ID_SALT", "salt-abc")

	beforeAI := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "ai"})
	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628111222@c.us", Body: "harga?"})
	if got := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "ai"}) - beforeAI; got != 1 {
		t.Fatalf("ai delta = %v, want 1", got)
	}
	if cid, _ := seenReq["conversationId"].(string); cid != conversationID("628111222@c.us") || cid == "" {
		t.Fatalf("conversationId = %q, want %q", cid, conversationID("628111222@c.us"))
	}

	// Python-reported fallback (HTTP 200 with fallback: true) must count as fallback, not ai.
	aiFallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"reply": "Maaf, silakan hubungi kantor.", "citations": []string{}, "fallback": true,
		})
	}))
	defer aiFallback.Close()
	t.Setenv("AI_SERVICE_URL", aiFallback.URL)
	beforeFB := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "fallback"})
	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628111222@c.us", Body: "harga?"})
	if got := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "fallback"}) - beforeFB; got != 1 {
		t.Fatalf("fallback (from Python flag) delta = %v, want 1", got)
	}

	// Unreachable AI counts fallback.
	t.Setenv("AI_SERVICE_URL", "http://127.0.0.1:1")
	beforeFB2 := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "fallback"})
	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628111222@c.us", Body: "harga?"})
	if got := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "fallback"}) - beforeFB2; got != 1 {
		t.Fatalf("fallback (AI down) delta = %v, want 1", got)
	}

	// Empty body counts text_only_notice.
	beforeText := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "text_only_notice"})
	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628111222@c.us", Body: "   "})
	if got := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "text_only_notice"}) - beforeText; got != 1 {
		t.Fatalf("text_only_notice delta = %v, want 1", got)
	}

	// Keyword ack counts keyword_ack.
	beforeKW := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "keyword_ack"})
	sendKeywordAck(context.Background(), "628111222@c.us", optOutAckText)
	if got := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "keyword_ack"}) - beforeKW; got != 1 {
		t.Fatalf("keyword_ack delta = %v, want 1", got)
	}

	// Inbound DM while AIChatEnabled() is false counts disabled on webhook.
	t.Setenv("WAHA_HMAC_KEY", "test-hmac")
	ReloadWAConfig()
	database.DB.Delete(&models.AIConfig{}, models.AIConfigRowID)
	beforeDisabled := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "disabled"})

	body := []byte(`{"event":"message","session":"default","payload":{"id":"msg-disabled-1","from":"628555666@c.us","fromMe":false,"body":"halo"}}`)
	mac := hmac.New(sha512.New, []byte("test-hmac"))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/webhooks/whatsapp", WAWebhook)
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/whatsapp", bytes.NewReader(body))
	req.Header.Set("X-Webhook-Hmac", sig)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("webhook status = %d, want 200", w.Code)
	}
	if got := metricVal(t, "handayani_chatbot_replies_total", map[string]string{"outcome": "disabled"}) - beforeDisabled; got != 1 {
		t.Fatalf("disabled delta = %v, want 1", got)
	}
}

func TestAIProxyErrorUsesRouteTemplate(t *testing.T) {
	prevProxy := aiProxy
	t.Cleanup(func() { aiProxy = prevProxy })
	t.Setenv("AI_SERVICE_URL", "http://127.0.0.1:1")
	aiProxy = newAIProxy()

	before := metricVal(t, "handayani_ai_proxy_errors_total", map[string]string{"route": "/api/sessions/:id/analyze"})

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/sessions/:id/analyze", ProxyToAI)
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/sessions/42/analyze", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("POST proxy: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", resp.StatusCode)
	}

	if got := metricVal(t, "handayani_ai_proxy_errors_total", map[string]string{"route": "/api/sessions/:id/analyze"}) - before; got != 1 {
		t.Fatalf("proxy error delta = %v, want 1", got)
	}
	if raw := metricVal(t, "handayani_ai_proxy_errors_total", map[string]string{"route": "/api/sessions/42/analyze"}); raw != 0 {
		t.Fatalf("raw path leaked into ai_proxy_errors_total: %v", raw)
	}
}
