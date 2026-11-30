package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/waha"
	"handayani-core/whatsapp"
)

func stubWAHA(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": map[string]string{"_serialized": "MSG_OK"}})
	}))
	SetWAClient(waha.New(waha.Config{BaseURL: srv.URL, Session: "default"}))
	return srv
}

func TestReplyToChatbotMessageSendsGroundedReply(t *testing.T) {
	setupWADB(t)
	wa := stubWAHA(t)
	defer wa.Close()

	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"reply": "Biaya kursus SIM A adalah Rp500.000.", "citations": []string{"kursus-3"},
		})
	}))
	defer ai.Close()
	t.Setenv("AI_SERVICE_URL", ai.URL)

	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628111222333@c.us", Body: "berapa harga SIM A?"})

	var logRec models.WhatsAppMessageLog
	if err := database.DB.Where("direction = ?", "outbound").First(&logRec).Error; err != nil {
		t.Fatalf("no outbound log: %v", err)
	}
	if logRec.Content != "Biaya kursus SIM A adalah Rp500.000." {
		t.Errorf("content = %q", logRec.Content)
	}
	// Queued, not sent: the chatbot's job ends at handing the reply to the
	// outbound queue, which then paces it under the rate policy.
	if logRec.Status != statusQueued {
		t.Errorf("status = %q, want %q", logRec.Status, statusQueued)
	}
	if logRec.Context != "chatbot" {
		t.Errorf("context = %q, want chatbot", logRec.Context)
	}
}

func TestReplyToChatbotMessageIgnoresGroups(t *testing.T) {
	setupWADB(t)
	wa := stubWAHA(t)
	defer wa.Close()

	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "62000@g.us", Body: "halo grup"})

	var count int64
	database.DB.Model(&models.WhatsAppMessageLog{}).Count(&count)
	if count != 0 {
		t.Errorf("group message produced %d logs, want 0", count)
	}
}

func TestReplyToChatbotMessageFallsBackWhenAIDown(t *testing.T) {
	setupWADB(t)
	wa := stubWAHA(t)
	defer wa.Close()
	t.Setenv("AI_SERVICE_URL", "http://127.0.0.1:1") // unreachable

	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628999@c.us", Body: "halo"})

	var logRec models.WhatsAppMessageLog
	if err := database.DB.Where("direction = ?", "outbound").First(&logRec).Error; err != nil {
		t.Fatalf("no outbound log: %v", err)
	}
	if logRec.Content != chatbotFallbackText() {
		t.Errorf("content = %q, want fallback", logRec.Content)
	}
	if logRec.Status != statusQueued {
		t.Errorf("status = %q, want %q (the fallback is still queued for delivery)",
			logRec.Status, statusQueued)
	}
}
