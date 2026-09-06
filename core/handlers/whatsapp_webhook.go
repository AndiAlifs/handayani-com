package handlers

// Public WAHA webhook receiver. No auth middleware — validated by HMAC.
// WAHA (container) → host gateway via host.docker.internal:8080.

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/whatsapp"

	"github.com/gin-gonic/gin"
)

func WAWebhook(c *gin.Context) {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20)) // 1 MB cap
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))

	// Fail closed: an unconfigured HMAC key must not leave the webhook open to
	// forged, unauthenticated DB mutations. Reject until a key is configured.
	// The key comes from the resolved config (stored override, else env), so a
	// settings change takes effect without a restart and costs no query here.
	key := WAHMACKey()
	if key == "" {
		log.Println("[whatsapp] WAHA_HMAC_KEY not set — rejecting webhook; configure the key to enable it")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "webhook not configured"})
		return
	}
	if !whatsapp.VerifyHMAC(raw, c.GetHeader("X-Webhook-Hmac"), key) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "bad hmac"})
		return
	}

	var env whatsapp.WebhookEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	switch env.Event {
	case "session.status":
		var p whatsapp.SessionStatusPayload
		_ = json.Unmarshal(env.Payload, &p)
		if env.Session != "" && p.Status != "" {
			rec := models.WhatsAppSession{SessionName: env.Session}
			database.DB.Where(models.WhatsAppSession{SessionName: env.Session}).
				Assign(models.WhatsAppSession{Status: p.Status}).
				FirstOrCreate(&rec)
			// This is what makes the dashboard badge move on its own: WAHA
			// reports the transition, we push it straight out to the browser.
			publishWAStatus(rec)
		}
	case "message.ack":
		var p whatsapp.AckPayload
		_ = json.Unmarshal(env.Payload, &p)
		if st := whatsapp.AckToStatus(p.Ack); st != "" && p.ID != "" {
			database.DB.Model(&models.WhatsAppMessageLog{}).
				Where("waha_message_id = ?", p.ID).Update("status", st)
			// Re-read so the dashboard gets the whole row rather than a bare
			// status: the browser upserts message frames by id.
			var rec models.WhatsAppMessageLog
			if database.DB.Where("waha_message_id = ?", p.ID).First(&rec).Error == nil {
				publishWAMessage(rec)
			}
		}
	case "message":
		var p whatsapp.MessagePayload
		_ = json.Unmarshal(env.Payload, &p)
		if p.FromMe { // ignore our own messages
			break
		}
		// Phase 1: log inbound only. Chatbot orchestration is Phase 3.
		// Dedup is enforced by the unique index on waha_message_id.
		msgID := p.ID
		// Identify the sender with the same resolver the outbound path uses, so
		// a conversation reads as a name rather than a bare number in the log.
		who := ResolveContact(p.From)
		rec := models.WhatsAppMessageLog{
			Direction: "inbound", ChatID: p.From, MessageType: "text",
			PhoneNumber: strings.TrimSuffix(p.From, "@c.us"),
			Content:     p.Body, Status: "delivered", Context: "chatbot",
			WahaMessageID: &msgID,
			ContactType:   who.Type, ContactName: who.Name, ContactID: who.ID,
		}
		if database.DB.Create(&rec).Error == nil {
			publishWAMessage(rec)
		}

		// Opt-out keywords, handled here rather than in the chatbot so they
		// work with the chatbot switched off: "STOP" has to mean stop whether
		// or not anything is answering. Honouring it is the strongest ban
		// mitigation available, since WhatsApp weights blocks and spam reports
		// far above volume, and the people who report are the ones who asked
		// to be left alone and were messaged anyway.
		if optOut, optIn := classifyOptOutMessage(p.Body); optOut {
			if _, err := recordOptOut(p.From, "keyword", strings.TrimSpace(p.Body)); err != nil {
				log.Printf("[whatsapp] opt-out for %s failed: %v", p.From, err)
			}
		} else if optIn {
			clearOptOut(p.From)
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
