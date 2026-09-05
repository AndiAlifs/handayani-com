package handlers

// The ONE way to send a WhatsApp message.
//
// Every send must go through SendAndLog. Before this existed, each call site
// hand-rolled the same create-pending → send → update-status → publish dance,
// and the two automated student messages (link + welcome) simply skipped it —
// so the message log silently omitted exactly the traffic nobody was watching.
// Routing every send through one function is what makes "forgot to log"
// impossible rather than merely discouraged.

import (
	"errors"
	"strings"

	"handayani-core/database"
	"handayani-core/models"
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
// MySQL counts characters there, not bytes.
const errorDetailLimit = 512

// truncateErrorDetail caps a message so it cannot overflow the column.
//
// This is load-bearing, not defensive: WAHA answers a failed send with a ~2.5KB
// blob including a full Puppeteer stack trace, and MySQL rejects the WHOLE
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
	database.DB.Model(rec).Updates(map[string]interface{}{"status": "failed", "error_detail": &msg})
	rec.Status, rec.ErrorDetail = "failed", &msg
	publishWAMessage(*rec)
}

// SendImageAndLog sends an image with a caption and records it like any other
// message, so a QR-bearing welcome is as visible in the log as a text one.
// The caption is what gets logged as the content — the image bytes are not
// worth storing twice, and the caption is what a human reads.
func SendImageAndLog(chatID, caption, filename, mimeType string, data []byte,
	context string, refID *uint) (models.WhatsAppMessageLog, error) {
	rec := newOutboundLog(chatID, caption, context, refID)
	rec.MessageType = "image"
	database.DB.Create(&rec)

	client := WA()
	if client == nil {
		markFailed(&rec, ErrWANotConfigured)
		return rec, ErrWANotConfigured
	}
	res, err := client.SendImage(chatID, caption, filename, mimeType, data)
	if err != nil {
		markFailed(&rec, err)
		return rec, err
	}
	markSent(&rec, res.MessageID())
	return rec, nil
}

// newOutboundLog builds the pending row both senders start from.
func newOutboundLog(chatID, content, context string, refID *uint) models.WhatsAppMessageLog {
	who := ResolveContact(chatID)
	return models.WhatsAppMessageLog{
		Direction:    "outbound",
		ChatID:       chatID,
		PhoneNumber:  strings.TrimSuffix(chatID, "@c.us"),
		MessageType:  "text",
		Content:      content,
		Status:       "pending",
		Context:      context,
		ContextRefID: refID,
		ContactType:  who.Type,
		ContactName:  who.Name,
		ContactID:    who.ID,
	}
}

// markSent records a successful send and publishes the row.
func markSent(rec *models.WhatsAppMessageLog, wahaID string) {
	updates := map[string]interface{}{"status": "sent"}
	rec.Status = "sent"
	if wahaID != "" {
		updates["waha_message_id"] = &wahaID
		rec.WahaMessageID = &wahaID
	}
	database.DB.Model(rec).Updates(updates)
	publishWAMessage(*rec)
}

// SendAndLog sends text to chatID and records it, whatever the outcome.
//
// The log row is created BEFORE the send so a message that fails, or that
// crashes the process mid-flight, still leaves a trace — a send that is
// invisible when it breaks is worse than no log at all. Returns the final log
// record so callers can surface its id.
func SendAndLog(chatID, text, context string, refID *uint) (models.WhatsAppMessageLog, error) {
	rec := newOutboundLog(chatID, text, context, refID)
	database.DB.Create(&rec)

	client := WA()
	if client == nil {
		// WAHA unconfigured. Record it as failed rather than dropping the
		// message silently — "nothing was sent and nobody knows" is the exact
		// failure this log exists to prevent.
		markFailed(&rec, ErrWANotConfigured)
		return rec, ErrWANotConfigured
	}

	res, err := client.SendText(chatID, text)
	if err != nil {
		markFailed(&rec, err)
		return rec, err
	}

	markSent(&rec, res.MessageID())
	return rec, nil
}
