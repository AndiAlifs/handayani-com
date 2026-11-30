package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

// conversationID returns a stable, salted pseudonymous identifier for a
// WhatsApp chat ID (first 32 hex chars of HMAC-SHA256(CHAT_ID_SALT, chatID)),
// or "" when CHAT_ID_SALT is unset. Used as Langfuse's session_id so raw phone
// numbers never travel to AI tracing payloads.
func conversationID(chatID string) string {
	salt := strings.TrimSpace(os.Getenv("CHAT_ID_SALT"))
	if salt == "" || strings.TrimSpace(chatID) == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(salt))
	mac.Write([]byte(chatID))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}
