package handlers

// Server-side client for the internal AI service's non-proxied endpoints.
// Unlike aiproxy.go (which streams a request straight through to the browser),
// the chatbot path is invoked from the WAHA webhook, which has no user token —
// so we mint a short-lived internal JWT and decode the JSON reply ourselves.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"handayani-core/auth"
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

var aiHTTPClient = &http.Client{Timeout: 30 * time.Second}

func callChatbotAI(message, conversationID string) (*chatReply, error) {
	token, err := auth.GenerateToken(0, "manager", 1)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(chatRequest{Message: message, ConversationID: conversationID})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, aiServiceURL()+"/api/wa/chat", bytes.NewReader(body))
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
