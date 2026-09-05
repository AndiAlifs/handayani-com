package handlers

// Reactive chatbot orchestration (Phase 3). Given an inbound DM, ask the AI
// service for a grounded reply, send it back via WAHA, and log the outbound
// message. Any AI failure degrades to a deterministic defer-to-human reply.
// Single-turn: no conversation state is read or written.

import (
	"log"
	"strings"

	"handayani-core/whatsapp"
)

const chatbotFallbackText = "Maaf, saat ini kami belum dapat memproses pesan Anda secara otomatis. " +
	"Silakan hubungi tim kami melalui WhatsApp di 082191927620 atau 082193234971. \U0001f64f"

const chatbotTextOnlyNotice = "Maaf, saat ini saya hanya dapat memproses pesan teks. " +
	"Silakan ketik pertanyaan Anda. \U0001f64f"

// chatbotDispatch is the seam the webhook invokes; overridable in tests.
var chatbotDispatch = replyToChatbotMessage

func replyToChatbotMessage(p whatsapp.MessagePayload) {
	if strings.HasSuffix(p.From, "@g.us") {
		return // groups are out of scope this phase
	}

	text := chatbotFallbackText
	var citations []string
	switch {
	case strings.TrimSpace(p.Body) == "":
		text = chatbotTextOnlyNotice
	default:
		reply, err := callChatbotAI(p.Body)
		if err != nil {
			log.Printf("[chatbot] AI reply failed for %s: %v", p.From, err)
		} else if strings.TrimSpace(reply.Reply) != "" {
			text = reply.Reply
			citations = reply.Citations
		}
	}
	if len(citations) > 0 {
		// No ChatbotMessage table this phase — surface citations in the log only.
		log.Printf("[chatbot] reply to %s cited %v", p.From, citations)
	}

	if _, err := SendAndLog(p.From, text, ContextChatbot, nil); err != nil {
		log.Printf("[chatbot] reply to %s failed: %v", p.From, err)
		return
	}
}
