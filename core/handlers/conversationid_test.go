package handlers

import (
	"strings"
	"testing"
)

func TestConversationIDIsSaltedAndStable(t *testing.T) {
	t.Setenv("CHAT_ID_SALT", "")
	if got := conversationID("6281234567890@c.us"); got != "" {
		t.Fatalf("unset salt = %q, want empty", got)
	}

	t.Setenv("CHAT_ID_SALT", "s1")
	h1 := conversationID("6281234567890@c.us")
	h2 := conversationID("6281234567890@c.us")
	if len(h1) != 32 {
		t.Fatalf("len = %d (%q), want 32 hex chars", len(h1), h1)
	}
	if h1 != h2 {
		t.Fatalf("unstable hash: %q vs %q", h1, h2)
	}
	if strings.Contains(h1, "62812345") || strings.Contains(h1, "567890") {
		t.Fatalf("hash leaked phone digits: %q", h1)
	}

	other := conversationID("6289999999999@c.us")
	if other == h1 {
		t.Fatalf("different chat IDs collided: %q", h1)
	}

	t.Setenv("CHAT_ID_SALT", "s2")
	diffSalt := conversationID("6281234567890@c.us")
	if diffSalt == h1 {
		t.Fatalf("different salts produced same hash: %q", diffSalt)
	}
}
