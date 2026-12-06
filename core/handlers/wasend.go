package handlers

// The ONE way to send a WhatsApp message.
//
// Every send must go through SendAndLog. Before this existed, each call site
// hand-rolled the same create-pending / send / update-status / publish dance,
// and the two automated student messages (link + welcome) simply skipped it —
// so the message log silently omitted exactly the traffic nobody was watching.
// Routing every send through one function is what makes "forgot to log"
// impossible rather than merely discouraged.
//
// That single choke point is now also what makes rate limiting possible. These
// two functions no longer talk to WAHA at all: they ENQUEUE, and waqueue.go's
// worker drains the queue under the policy in wasendrules.go. Sending inline
// could never be throttled, because the three messages a closing lesson emits
// are emitted in one function call and a lesson cannot be made to wait 30
// seconds to close.

import (
	"context"
	"encoding/base64"
	"errors"
	"log"
	"strings"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/observability"
)

// ErrWANotConfigured is returned when no WAHA client is wired up. Callers that
// treat delivery as best-effort (student link, welcome) can ignore it; the log
// row still records the attempt as failed.
var ErrWANotConfigured = errors.New("WhatsApp (WAHA) belum dikonfigurasi")

// Message log contexts. Kept as constants so a typo cannot invent a context
// the UI filter does not offer.
const (
	ContextManual      = "manual"
	ContextChatbot     = "chatbot"
	ContextWelcome     = "welcome"
	ContextStudentLink = "student_link"
)

// Contact types, in resolution order below.
const (
	ContactStudent = "student"
	ContactLead    = "lead"
	ContactUnknown = "unknown"
)

// contact is the resolved identity of the other party.
type contact struct {
	Type string
	Name string
	ID   *uint
}

// ResolveContact identifies whoever owns a phone number.
//
// Order matters: students first because they are the highest-volume audience
// and the one the log is mostly about, then staff (whose role becomes the
// contact type, so "did this go to an instructor?" is answerable), then CRM
// leads. Falls back to unknown rather than guessing.
//
// phone may be a bare number or a chat id ("628…@c.us", or the "@lid" form
// WAHA uses for some group/linked-device senders).
func ResolveContact(phone string) contact {
	digits := digitsOnly(phone)
	if digits == "" {
		return contact{Type: ContactUnknown}
	}
	// Match both stored forms: admin-created rows normalise to "62…", seeded
	// rows keep "0…". Same helper the student login uses.
	variants := whatsAppLookupVariants(digits)

	var student models.Student
	if err := database.DB.Select("id, name").
		Where("whats_app IN ?", variants).First(&student).Error; err == nil {
		return contact{Type: ContactStudent, Name: student.Name, ID: &student.ID}
	}

	var user models.User
	// Column is whats_app — GORM's snake_case mapping of User.WhatsApp. The
	// json tag says "whatsapp", which is not the column name.
	if err := database.DB.Select("id, full_name, username, role").
		Where("whats_app IN ? AND whats_app <> ''", variants).First(&user).Error; err == nil {
		name := user.FullName
		if name == "" {
			name = user.Username
		}
		// The staff member's role IS the contact type, so an instructor and a
		// manager are distinguishable in the log.
		return contact{Type: user.Role, Name: name, ID: &user.ID}
	}

	var lead models.StudentCrm
	if err := database.DB.Select("id, name").
		Where("phone IN ?", variants).First(&lead).Error; err == nil {
		return contact{Type: ContactLead, Name: lead.Name, ID: &lead.ID}
	}

	return contact{Type: ContactUnknown}
}

// digitsOnly strips a chat-id suffix and any punctuation, leaving the number.
//
// Returns "" for the "@lid" form: that id is a linked-device/group identifier,
// not a phone number, so feeding its digits to a contact lookup could attach a
// real person's name to a message from someone else entirely.
func digitsOnly(s string) string {
	if at := strings.IndexByte(s, '@'); at >= 0 {
		if strings.EqualFold(s[at:], "@lid") {
			return ""
		}
		s = s[:at]
	}
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// errorDetailLimit matches the varchar(512) on WhatsAppMessageLog.ErrorDetail.
// Postgres counts characters there, not bytes.
const errorDetailLimit = 512

// truncateErrorDetail caps a message so it cannot overflow the column.
//
// This is load-bearing, not defensive: WAHA answers a failed send with a ~2.5KB
// blob including a full Puppeteer stack trace, and Postgres rejects the WHOLE
// update with "Data too long for column 'error_detail'". That left status stuck
// at "pending" forever, so a failed send read as still-in-flight in the UI —
// precisely the invisibility this log exists to prevent.
//
// Truncates on a rune boundary, since the blob can contain multi-byte text.
func truncateErrorDetail(msg string) string {
	runes := []rune(msg)
	if len(runes) <= errorDetailLimit {
		return msg
	}
	const ellipsis = "…"
	return string(runes[:errorDetailLimit-len([]rune(ellipsis))]) + ellipsis
}

// markFailed records why a send failed, capped to fit, and publishes the row.
func markFailed(rec *models.WhatsAppMessageLog, err error) {
	msg := truncateErrorDetail(err.Error())
	database.DB.Model(rec).Updates(map[string]interface{}{"status": statusFailed, "error_detail": &msg})
	rec.Status, rec.ErrorDetail = statusFailed, &msg
	observability.WhatsAppMessage(rec.Context, statusFailed)
	publishWAMessage(*rec)
}

// newOutboundLog builds the queued row both senders start from.
func newOutboundLog(chatID, content, context string, refID *uint) models.WhatsAppMessageLog {
	who := ResolveContact(chatID)
	now := time.Now()
	return models.WhatsAppMessageLog{
		Direction:   "outbound",
		ChatID:      chatID,
		PhoneNumber: strings.TrimSuffix(chatID, "@c.us"),
		MessageType: "text",
		Content:     content,
		// Queued, not pending: "pending" means handed to WAHA and awaiting an
		// ack, which is a different state that the webhook still writes.
		Status:       statusQueued,
		ScheduledAt:  &now,
		Context:      context,
		ContextRefID: refID,
		ContactType:  who.Type,
		ContactName:  who.Name,
		ContactID:    who.ID,
	}
}

// ErrOptedOut is returned when the recipient has asked to stop receiving
// automated messages. Callers treat it like any other send failure; the log row
// records the suppression so a message that was deliberately NOT sent is as
// visible as one that was.
var ErrOptedOut = errors.New("nomor ini telah berhenti berlangganan notifikasi")

// honoursOptOut decides whether an opt-out suppresses this context.
//
// Automated traffic: yes. A manual send by staff and a chatbot reply: no. Both
// exceptions are deliberate — someone who texted STOP and then asks a question
// still wants an answer, and a human choosing to message one person is not the
// automation the opt-out was about. Suppressing those would make the feature
// look broken and push people to phone the office instead.
func honoursOptOut(context string) bool {
	switch context {
	case ContextManual, ContextChatbot:
		return false
	}
	return true
}

// readOptOut reports whether a chat id belongs to an unsubscribed number.
//
// The error is the caller's to act on, and never means "not opted out": the
// check used to discard it, so a failed read let a message through to
// someone who had replied STOP. The worker holds on it; enqueue queues the
// message and leaves the decision to the worker's check before sending.
func readOptOut(chatID string) (bool, error) {
	digits := digitsOnly(chatID)
	if digits == "" {
		return false, nil
	}
	var n int64
	err := database.DB.Model(&models.WhatsAppOptOut{}).
		Where("phone_number IN ?", whatsAppLookupVariants(digits)).Count(&n).Error
	return n > 0, err
}

// enqueue writes the row and wakes the worker, or records it as blocked.
//
// The row is created whatever the outcome, for the same reason the old inline
// path created it before sending: a message that vanishes without a trace is
// the failure this log exists to prevent, and "suppressed by opt-out" is
// something a manager has to be able to see.
func enqueue(rec *models.WhatsAppMessageLog) (models.WhatsAppMessageLog, error) {
	return enqueueCtx(context.Background(), rec)
}

func enqueueCtx(ctx context.Context, rec *models.WhatsAppMessageLog) (models.WhatsAppMessageLog, error) {
	db := database.DB.WithContext(ctx)
	optedOut := false
	if honoursOptOut(rec.Context) {
		var err error
		if optedOut, err = readOptOut(rec.ChatID); err != nil {
			log.Printf("[wa-queue] opt-out check deferred to send time: %v", err)
		}
	}
	if optedOut {
		detail := truncateErrorDetail(ErrOptedOut.Error())
		rec.Status, rec.ErrorDetail, rec.ScheduledAt = statusBlocked, &detail, nil
		db.Create(rec)
		observability.WhatsAppMessage(rec.Context, statusBlocked)
		publishWAMessage(*rec)
		return *rec, ErrOptedOut
	}

	if err := db.Create(rec).Error; err != nil {
		return *rec, err
	}
	observability.WhatsAppMessage(rec.Context, statusQueued)
	publishWAMessage(*rec)
	signalSender()
	return *rec, nil
}

// SendAndLog queues text for chatID and records it.
//
// Returns nil error once the message is QUEUED, not once it is delivered — the
// send happens later, on the worker, and its outcome lands on the same log row.
// Callers that used to log a send failure here now see failures only in the
// message log, which is where a manager looks anyway.
func SendAndLog(chatID, text, contextLabel string, refID *uint) (models.WhatsAppMessageLog, error) {
	return SendAndLogCtx(context.Background(), chatID, text, contextLabel, refID)
}

// SendAndLogCtx is SendAndLog carrying ctx for database trace propagation.
func SendAndLogCtx(ctx context.Context, chatID, text, contextLabel string, refID *uint) (models.WhatsAppMessageLog, error) {
	rec := newOutboundLog(chatID, text, contextLabel, refID)
	return enqueueCtx(ctx, &rec)
}

// SendImageAndLog queues an image with a caption, so a QR-bearing welcome is as
// visible in the log as a text one.
//
// The caption is what gets logged as the content — the image bytes are not
// worth storing twice, and the caption is what a human reads. The bytes do ride
// along on the row until the send, since a queued message has to survive a
// restart without regenerating anything.
func SendImageAndLog(chatID, caption, filename, mimeType string, data []byte,
	context string, refID *uint) (models.WhatsAppMessageLog, error) {
	rec := newOutboundLog(chatID, caption, context, refID)
	payload := base64.StdEncoding.EncodeToString(data)
	rec.MessageType = "image"
	rec.MediaFilename, rec.MediaMimeType, rec.MediaPayload = filename, mimeType, &payload
	return enqueue(&rec)
}
