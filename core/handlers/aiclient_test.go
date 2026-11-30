package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCallChatbotAIDecodesReply(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(b)
		gotBody = string(b)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"reply": "Biaya SIM A adalah Rp500.000.", "citations": []string{"kursus-3"},
		})
	}))
	defer srv.Close()
	t.Setenv("AI_SERVICE_URL", srv.URL)

	out, err := callChatbotAI(context.Background(), "berapa harga SIM A?", "")
	if err != nil {
		t.Fatalf("callChatbotAI: %v", err)
	}
	if out.Reply != "Biaya SIM A adalah Rp500.000." {
		t.Errorf("reply = %q", out.Reply)
	}
	if len(out.Citations) != 1 || out.Citations[0] != "kursus-3" {
		t.Errorf("citations = %v", out.Citations)
	}
	if gotPath != "/api/wa/chat" {
		t.Errorf("path = %q", gotPath)
	}
	if !strings.HasPrefix(gotAuth, "Bearer ") {
		t.Errorf("missing bearer token, got %q", gotAuth)
	}
	if !strings.Contains(gotBody, "berapa harga SIM A?") {
		t.Errorf("body = %q", gotBody)
	}
}

func TestCallChatbotAIErrorsOnNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	t.Setenv("AI_SERVICE_URL", srv.URL)

	if _, err := callChatbotAI(context.Background(), "halo", ""); err == nil {
		t.Fatal("expected error on 500, got nil")
	}
}
