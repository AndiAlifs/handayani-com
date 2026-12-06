package handlers

// Reactive chatbot orchestration. Given an inbound DM, ask the AI service for
// a grounded reply, send it back via WAHA, and log the outbound message. Any AI
// failure degrades to a deterministic defer-to-human reply.
//
// Single-turn: no conversation state is read or written, so the assistant
// answers "berapa harga SIM A?" but not "dan yang C?". A deliberate limit
// rather than an oversight — a stateless answer grounded in the knowledge base
// cannot drift, and that grounding is the only thing stopping a model from
// inventing course fees.
//
// Reached from the webhook only when a manager has switched the assistant on
// AND a key is configured; see aiconfig.go.

import (
	"context"
	"log"
	"strings"

	"handayani-core/observability"
	"handayani-core/whatsapp"
)

// chatbotFallbackText is what a customer gets when the AI service is
// unreachable or unconfigured. The office numbers come from the AI settings
// rather than being baked in: they were hardcoded in three places (here and two
// Python literals) and offices change numbers.
func chatbotFallbackText() string {
	return "Maaf, saat ini kami belum dapat memproses pesan Anda secara otomatis. " +
		"Silakan hubungi tim kami melalui WhatsApp di " + aiContactInfo() + ". 🙏"
}

// aiContactInfo is the configured human fallback contact.
func aiContactInfo() string {
	return resolveAIConfig(loadAIConfigRow(), aiEnv{}).ContactInfo
}

const chatbotTextOnlyNotice = "Maaf, saat ini saya hanya dapat memproses pesan teks. " +
	"Silakan ketik pertanyaan Anda. \U0001f64f"

// chatbotDispatch is the seam the webhook invokes; overridable in tests.
var chatbotDispatch = replyToChatbotMessage

// dispatchChatbot is what the webhook calls, in a goroutine.
//
// The recover is load-bearing: a panic in an unrecovered goroutine takes the
// whole process down, so one malformed model reply would stop attendance,
// sessions and payroll rather than merely failing to answer a WhatsApp message.
func dispatchChatbot(ctx context.Context, p whatsapp.MessagePayload) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[chatbot] %srecovered while replying to %s: %v", observability.TraceLogPrefix(ctx), p.From, r)
		}
	}()
	chatbotDispatch(ctx, p)
}

// Fixed acknowledgements for the two keywords. Not model-generated on purpose:
// the one message that must never be creatively reinterpreted is the one
// confirming that somebody has been unsubscribed.
const (
	optOutAckText = "Baik, kami sudah menghentikan notifikasi otomatis ke nomor ini. " +
		"Anda tidak akan menerima pengingat jadwal atau informasi lainnya lagi.\n\n" +
		"Jika suatu saat ingin menerimanya kembali, balas *MULAI*. " +
		"Terima kasih sudah belajar bersama YPA Handayani."

	optInAckText = "Terima kasih! Notifikasi otomatis untuk nomor ini sudah aktif kembali. " +
		"Anda akan menerima pengingat jadwal, catatan instruktur, dan informasi kuota seperti biasa."

	// keywordUnresolvedText answers a keyword that could not be applied
	// because the sender's chat id carries no phone number.
	keywordUnresolvedText = "Maaf, kami belum bisa mengenali nomor WhatsApp Anda secara otomatis, " +
		"jadi permintaan ini belum kami proses. Silakan hubungi admin YPA Handayani " +
		"dan sebutkan nomor WhatsApp Anda agar kami bantu."
)

// isDirectChat reports whether a chat id is a one-to-one chat. Groups
// ("@g.us"), status posts ("status@broadcast") and channels ("@newsletter")
// are not: nobody there is asking this number a question, and an answer sent
// back to a broadcast id would go to everyone who can see it.
func isDirectChat(chatID string) bool {
	at := strings.LastIndexByte(chatID, '@')
	if at < 0 {
		return true
	}
	switch strings.ToLower(chatID[at:]) {
	case "@g.us", "@broadcast", "@newsletter":
		return false
	}
	return true
}

// sendKeywordAck confirms a keyword took effect. Panic-safe like the
// dispatcher, because it also runs in a goroutine off the webhook.
func sendKeywordAck(ctx context.Context, chatID, text string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[chatbot] %srecovered while acknowledging %s: %v", observability.TraceLogPrefix(ctx), chatID, r)
		}
	}()
	observability.ChatbotReply("keyword_ack")
	if _, err := SendAndLogCtx(ctx, chatID, text, ContextChatbot, nil); err != nil {
		log.Printf("[chatbot] %skeyword ack to %s failed: %v", observability.TraceLogPrefix(ctx), chatID, err)
	}
}

func replyToChatbotMessage(ctx context.Context, p whatsapp.MessagePayload) {
	if !isDirectChat(p.From) {
		return // groups, status posts and channels are out of scope
	}

	prefix := observability.TraceLogPrefix(ctx)
	text := chatbotFallbackText()
	var citations []string
	outcome := "fallback"
	switch {
	case strings.TrimSpace(p.Body) == "":
		text = chatbotTextOnlyNotice
		outcome = "text_only_notice"
	default:
		reply, err := callChatbotAI(ctx, p.Body, conversationID(p.From))
		if err != nil {
			log.Printf("[chatbot] %sAI reply failed for %s: %v", prefix, p.From, err)
		} else if strings.TrimSpace(reply.Reply) != "" {
			text = reply.Reply
			citations = reply.Citations
			if !reply.Fallback {
				outcome = "ai"
			}
		}
	}
	observability.ChatbotReply(outcome)
	log.Printf("[chatbot] %soutcome=%s citations=%d", prefix, outcome, len(citations))
	if len(citations) > 0 {
		// No ChatbotMessage table this phase — surface citations in the log only.
		log.Printf("[chatbot] %sreply to %s cited %v", prefix, p.From, citations)
	}

	if _, err := SendAndLogCtx(ctx, p.From, text, ContextChatbot, nil); err != nil {
		log.Printf("[chatbot] %sreply to %s failed: %v", prefix, p.From, err)
		return
	}
}
