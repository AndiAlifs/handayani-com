package handlers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/observability"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestChatbotRequestCarriesTraceparentAndNoMessageTextInSpans(t *testing.T) {
	setupWADB(t)
	_ = database.DB.AutoMigrate(&models.AIConfig{}, &models.WhatsAppConfig{})
	database.EnableTracing()
	wa := stubWAHA(t)
	defer wa.Close()

	exp := tracetest.NewInMemoryExporter()
	shutdown := observability.SetupTracingWithExporter(exp)
	defer func() { _ = shutdown(context.Background()) }()

	traceparentCh := make(chan string, 1)
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceparentCh <- r.Header.Get("traceparent")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"reply": "Halo Kak, biaya SIM A Rp1.500.000.", "citations": []string{"kursus-1"}, "fallback": false,
		})
	}))
	defer ai.Close()

	t.Setenv("AI_SERVICE_URL", ai.URL)
	t.Setenv("WAHA_HMAC_KEY", "hmac-trace-test")
	ReloadWAConfig()
	database.DB.Create(&models.AIConfig{ID: models.AIConfigRowID, ChatEnabled: true})

	body := []byte(`{"event":"message","session":"default","payload":{"id":"msg-trace-1","from":"6281234567890@c.us","fromMe":false,"body":"halo NOMOR 6281234567890"}}`)
	mac := hmac.New(sha512.New, []byte("hmac-trace-test"))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(observability.OtelGinMiddleware("core"))
	r.POST("/api/webhooks/whatsapp", WAWebhook)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/whatsapp", bytes.NewReader(body))
	req.Header.Set("X-Webhook-Hmac", sig)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("webhook status = %d, want 200", w.Code)
	}

	var tp string
	select {
	case tp = <-traceparentCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for chatbot AI request")
	}
	if tp == "" {
		t.Fatal("expected traceparent header on AI request, got empty")
	}

	// Allow outbound enqueue goroutine to finish recording spans.
	time.Sleep(100 * time.Millisecond)

	spans := exp.GetSpans()
	var webhookTraceID string
	for _, s := range spans {
		if strings.Contains(s.Name, "/api/webhooks/whatsapp") {
			webhookTraceID = s.SpanContext.TraceID().String()
		}
		for _, attr := range s.Attributes {
			val := attr.Value.Emit()
			if strings.Contains(val, "6281234567890") || strings.Contains(strings.ToLower(val), "halo nomor") {
				t.Fatalf("PII leaked into span %s attr %s=%q", s.Name, attr.Key, val)
			}
		}
	}
	if webhookTraceID == "" {
		t.Fatalf("no webhook span found in %d spans", len(spans))
	}
	if !strings.Contains(tp, webhookTraceID) {
		t.Fatalf("AI traceparent %q does not contain webhook trace_id %q", tp, webhookTraceID)
	}
}
