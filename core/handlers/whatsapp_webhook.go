package handlers

// Public WAHA webhook receiver. No auth middleware — validated by HMAC.
// WAHA (container) → host gateway via host.docker.internal:8080.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/observability"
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

	reqCtx := c.Request.Context()
	db := database.DB.WithContext(reqCtx)

	switch env.Event {
	case "session.status":
		var p whatsapp.SessionStatusPayload
		_ = json.Unmarshal(env.Payload, &p)
		if env.Session != "" && p.Status != "" {
			rec := models.WhatsAppSession{SessionName: env.Session}
			db.Where(models.WhatsAppSession{SessionName: env.Session}).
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
			// Only forward: acks arrive late and out of order, and an
			// unconditional write let ack 0 turn a sent message back into
			// "pending", which the rate windows do not count.
			res := db.Model(&models.WhatsAppMessageLog{}).
				Where("waha_message_id = ? AND status IN ?", p.ID, ackReplaceableStatuses(st)).
				Update("status", st)
			// Re-read so the dashboard gets the whole row rather than a bare
			// status: the browser upserts message frames by id. Nothing to push
			// when the ack was stale and changed nothing.
			var rec models.WhatsAppMessageLog
			if res.Error == nil && res.RowsAffected > 0 && db.Where("waha_message_id = ?", p.ID).First(&rec).Error == nil {
				publishWAMessage(rec)
			}
		}
	case "message":
		var p whatsapp.MessagePayload
		_ = json.Unmarshal(env.Payload, &p)
		if p.FromMe { // ignore our own messages
			break
		}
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
		// The insert IS the dedup, via the unique index on waha_message_id. WAHA
		// redelivers a webhook it did not get a 200 for, so acting on a message
		// whose row already exists would answer the same question twice. Bailing
		// out here makes everything below exactly-once for free.
		if err := db.Create(&rec).Error; err != nil {
			break
		}
		publishWAMessage(rec)

		// Detach from request cancellation while keeping the active trace span
		// so background replies join the webhook trace.
		bgCtx := context.WithoutCancel(reqCtx)

		// Keywords and the assistant answer one person in a one-to-one chat.
		// A "stop" typed in a group, a status post or a channel is not that
		// person asking us to stop: acting on it stored the group's id as an
		// opt-out and posted the unsubscribe confirmation to the whole group.
		// The message is still logged above.
		if !isDirectChat(p.From) {
			break
		}

		// Opt-out keywords come FIRST, before the assistant sees the message.
		// Two reasons: "STOP" has to mean stop whether or not anything is
		// answering, and running it through a model instead would reply with a
		// cheerful answer about course prices to somebody who just asked to be
		// left alone. Honouring this is the strongest ban mitigation available,
		// since WhatsApp weights blocks and spam reports far above volume.
		//
		// The confirmation is sent on the chatbot context, which is exempt from
		// the opt-out suppression — otherwise the acknowledgement that they have
		// been unsubscribed would itself be blocked by the unsubscribe.
		optOut, optIn := classifyOptOutMessage(p.Body)
		if (optOut || optIn) && digitsOnly(p.From) == "" {
			// An "@lid" sender carries no phone number, and the opt-out list
			// is keyed by number. Storing it put a blank number on the list,
			// which suppresses nothing, while the reply told the sender they
			// were unsubscribed. Say we could not do it instead; the request
			// stays in the log for a manager to act on by hand.
			log.Printf("[whatsapp] %skeyword from a sender with no phone number; not applied", observability.TraceLogPrefix(reqCtx))
			go sendKeywordAck(bgCtx, p.From, keywordUnresolvedText)
			break
		}
		if optOut {
			if _, err := recordOptOut(p.From, "keyword", strings.TrimSpace(p.Body)); err != nil {
				log.Printf("[whatsapp] %sopt-out for %s failed: %v", observability.TraceLogPrefix(reqCtx), p.From, err)
			}
			go sendKeywordAck(bgCtx, p.From, optOutAckText)
			break
		} else if optIn {
			clearOptOut(p.From)
			go sendKeywordAck(bgCtx, p.From, optInAckText)
			break
		}

		// Auto-reply, off unless a manager has switched the assistant on AND
		// configured a model. In a goroutine because a model call takes seconds
		// and WAHA is waiting on this response — a slow webhook gets retried,
		// which is how one question becomes three answers.
		if AIChatEnabled() {
			go dispatchChatbot(bgCtx, p)
		} else {
			observability.ChatbotReply("disabled")
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ackOrder ranks the delivery statuses an ack can report.
var ackOrder = []string{"pending", "sent", "delivered", "read"}

// ackReplaceableStatuses lists the statuses an ack reporting st may replace:
// every earlier delivery status, so a message never moves backwards. A
// failure ack replaces only a message not yet known to have arrived; a
// delivery or read ack replaces a failure, since it proves the message got
// there after all.
func ackReplaceableStatuses(st string) []string {
	if st == statusFailed {
		return []string{"pending", statusSent}
	}
	out := []string{}
	for _, s := range ackOrder {
		if s == st {
			break
		}
		out = append(out, s)
	}
	if st == "delivered" || st == "read" {
		out = append(out, statusFailed)
	}
	return out
}
