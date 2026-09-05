package handlers

// Reactive chatbot orchestration (Phase 3). Given an inbound DM, ask the AI
// service for a grounded reply, send it back via WAHA, and log the outbound
// message. Any AI failure degrades to a deterministic defer-to-human reply.
// Single-turn: no conversation state is read or written.

import (
	"log"
	"strings"

	"handayani-core/database"
	"handayani-core/models"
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

	logRec := models.WhatsAppMessageLog{
		Direction:   "outbound",
		ChatID:      p.From,
		PhoneNumber: strings.TrimSuffix(p.From, "@c.us"),
		MessageType: "text",
		Content:     text,
		Status:      "pending",
		Context:     "chatbot",
	}
	database.DB.Create(&logRec)

	res, err := WA().SendText(p.From, text)
	if err != nil {
		msg := err.Error()
		database.DB.Model(&logRec).Updates(map[string]interface{}{"status": "failed", "error_detail": &msg})
		logRec.Status = "failed"
		logRec.ErrorDetail = &msg
		publishWAMessage(logRec)
		return
	}
	id := res.MessageID()
	database.DB.Model(&logRec).Updates(map[string]interface{}{"status": "sent", "waha_message_id": &id})
	logRec.Status = "sent"
	logRec.WahaMessageID = &id
	publishWAMessage(logRec)
}
