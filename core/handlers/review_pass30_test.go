package handlers

import (
	"testing"
	"time"
)

// The gateway waits at least as long as the AI service may take to answer:
// the knowledge-base fetch (10 s) plus the model call (25 s) and its one
// retry without JSON mode (25 s). At 30 s a slow but successful reply was
// thrown away and the customer got the fallback.
func TestPass30ChatbotWaitsForTheAIServiceBudget(t *testing.T) {
	const aiServiceBudget = 10*time.Second + 2*25*time.Second
	if aiHTTPClient.Timeout < aiServiceBudget {
		t.Fatalf("the gateway gives up after %v; the AI service may take %v", aiHTTPClient.Timeout, aiServiceBudget)
	}
}
