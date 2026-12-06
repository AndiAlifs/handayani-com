package handlers

// Server-side client for the internal AI service's non-proxied endpoints.
// Unlike aiproxy.go (which streams a request straight through to the browser),
// the chatbot path is invoked from the WAHA webhook, which has no user token —
// so we mint a short-lived internal JWT and decode the JSON reply ourselves.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"handayani-core/auth"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

type chatReply struct {
	Reply     string   `json:"reply"`
	Citations []string `json:"citations"`
	Fallback  bool     `json:"fallback"`
}

type chatRequest struct {
	Message        string `json:"message"`
	ConversationID string `json:"conversationId,omitempty"`
}

// aiChatTimeout covers what the AI service may spend on one reply: the
// instructor fetch for the knowledge base (10 s), then the model call (25 s),
// retried once without JSON mode when a provider rejects it (25 s more). At
// 30 s the gateway gave up on replies that were still being written, sent
// the customer the "cannot answer" fallback, and the model was billed anyway.
const aiChatTimeout = 65 * time.Second

var aiHTTPClient = &http.Client{
	Timeout:   aiChatTimeout,
	Transport: otelhttp.NewTransport(http.DefaultTransport),
}

func callChatbotAI(ctx context.Context, message, conversationID string) (*chatReply, error) {
	token, err := auth.GenerateToken(0, "manager", 1)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(chatRequest{Message: message, ConversationID: conversationID})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, aiServiceURL()+"/api/wa/chat", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := aiHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ai /api/wa/chat: status %d", resp.StatusCode)
	}
	var out chatReply
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}
