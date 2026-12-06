package handlers

import "handayani-core/observability"

// chatbotOutcomes is every outcome replyToChatbotMessage, sendKeywordAck and
// the webhook pass to observability.ChatbotReply.
var chatbotOutcomes = []string{"ai", "fallback", "text_only_notice", "keyword_ack", "disabled"}

// whatsAppContexts is every message-log context a send can carry: the fixed
// ones plus one per notification type (a notification's context is its type).
func whatsAppContexts() []string {
	seen := map[string]bool{}
	var out []string
	add := func(c string) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, c := range []string{ContextManual, ContextChatbot, ContextWelcome, ContextStudentLink} {
		add(c)
	}
	for _, k := range NotificationCatalog {
		add(k.Type)
	}
	return out
}

// PrimeMetrics creates this package's domain counter series at zero, so the
// first message or reply after a restart still shows up in increase().
func PrimeMetrics() {
	observability.PrimeWhatsAppMessages(whatsAppContexts(),
		[]string{statusQueued, statusBlocked, statusSent, statusFailed})
	observability.PrimeChatbotReplies(chatbotOutcomes...)
}
