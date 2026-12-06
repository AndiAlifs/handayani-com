package models

import "time"

// WhatsApp/WAHA integration models — Go-owned, AutoMigrated, camelCase JSON to
// match the knowledge.go content models and the Angular wire contract.

// WhatsAppSession mirrors the WAHA session state locally so the dashboard can
// render status without polling WAHA on every page load.
type WhatsAppSession struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	SessionName  string     `gorm:"uniqueIndex;size:64" json:"sessionName"`
	Status       string     `gorm:"size:16" json:"status"` // STOPPED|STARTING|SCAN_QR_CODE|WORKING|FAILED
	PhoneNumber  string     `gorm:"size:24" json:"phoneNumber"`
	PairedAt     *time.Time `json:"pairedAt"`
	LastSyncedAt time.Time  `json:"lastSyncedAt"`
}

// WhatsAppMessageLog is the outbound/inbound message audit trail. wahaMessageId
// is uniquely indexed for webhook dedup + ack correlation.
type WhatsAppMessageLog struct {
	ID            uint    `gorm:"primaryKey" json:"id"`
	Direction     string  `gorm:"size:8;index" json:"direction"` // outbound|inbound
	ChatID        string  `gorm:"size:64;index" json:"chatId"`   // 628xxx@c.us
	PhoneNumber   string  `gorm:"size:24" json:"phoneNumber"`
	MessageType   string  `gorm:"size:16" json:"messageType"` // text|image|file|voice|...
	Content       string  `gorm:"type:text" json:"content"`
	MediaURL      *string `gorm:"size:512" json:"mediaUrl"`
	WahaMessageID *string `gorm:"uniqueIndex;size:128" json:"wahaMessageId"`
	Status        string  `gorm:"size:12;index" json:"status"` // pending|sent|delivered|read|failed
	ErrorDetail   *string `gorm:"size:512" json:"errorDetail"`
	// size:32, not 16: notification types double as the context, and
	// "feedback_received" is 17 characters — at 16 the INSERT failed with
	// "Data too long" and the message vanished from the log entirely, while the
	// send itself had already gone out. TestCatalogFitsMessageLogContext keeps
	// the catalogue inside this width.
	Context      string    `gorm:"size:32;index" json:"context"`
	ContextRefID *uint     `json:"contextRefId"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`

	// Who the other party is, resolved from the phone number at write time and
	// STORED rather than joined on read. Three reasons: the phone formats
	// differ across students (62…/0…), users and students_crm so a join is
	// fragile; a log is an audit trail and should record who the message
	// reached at the time, not whoever owns that number now; and it lets an
	// inbound sender be identified with the same code.
	//
	// ContactType is student|instructor|manager|employee|lead|unknown — the
	// role for a staff match, so "sent to an instructor" is answerable.
	ContactType string `gorm:"size:12;index" json:"contactType"`
	ContactName string `gorm:"size:255" json:"contactName"`
	// ContactID is the id within whichever table matched; meaningless without
	// ContactType, hence no association.
	ContactID *uint `json:"contactId"`

	// ── Outbound queue ────────────────────────────────────────────────────
	// This table IS the send queue: a message is written here with status
	// "queued" and a worker drains it under the rate policy. One table rather
	// than a queue plus a log, because the log row has to exist either way and
	// the existing message screen then shows the backlog for free.

	// ScheduledAt is the earliest this may be sent. Deferral (quiet hours, a
	// per-contact cap) moves it forward rather than dropping the message.
	ScheduledAt *time.Time `gorm:"index" json:"scheduledAt"`
	// SentAt is when WAHA actually accepted it, which is NOT CreatedAt once a
	// queue exists. Every rate window counts on this column — counting on
	// created_at would measure enqueue rate and let a backlog burst out at
	// whatever speed it was written.
	SentAt *time.Time `gorm:"index" json:"sentAt"`
	// Attempts guards against a permanently poisoned row retrying forever.
	Attempts int `json:"attempts"`

	// Media for a queued image. The bytes must survive until the send, so
	// they travel with the row; cleared once sent so the table does not grow
	// into a blob store.
	MediaFilename string  `gorm:"size:128" json:"mediaFilename"`
	MediaMimeType string  `gorm:"size:64" json:"mediaMimeType"`
	MediaPayload  *string `gorm:"type:text" json:"-"`
}

// WhatsAppSendPolicy is the single-row outbound throttle.
//
// WAHA drives an unofficial WhatsApp client, so the account can be banned for
// looking automated: bursts, machine-perfect timing, messaging at 3am, and
// above all messaging people who then block or report. None of that is
// preventable by being careful at the call sites — there are five of them and
// the dispatcher fires on a clock — so it is enforced in one place that every
// send has to pass through.
//
// Defaults are deliberately timid. A number that has never sent automation
// before should ramp up over weeks, and the cost of being too slow is a
// message arriving late, while the cost of being too fast is losing the
// number.
type WhatsAppSendPolicy struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// Paused is the kill switch: the queue keeps filling, nothing leaves.
	// Deliberately not "disabled" — messages are held, not discarded, so
	// pausing during an incident loses nothing.
	Paused bool `json:"paused"`

	// Burst ceilings over three sliding windows. The per-minute one stops a
	// loop; the daily one is what actually keeps a young number alive.
	MaxPerMinute int `json:"maxPerMinute"`
	MaxPerHour   int `json:"maxPerHour"`
	MaxPerDay    int `json:"maxPerDay"`

	// Pacing between consecutive sends. The jitter matters as much as the gap:
	// a message every 10.000s is a stronger automation signal than the volume
	// itself, so the real gap is MinGapSeconds + rand(0, JitterSeconds).
	MinGapSeconds int `json:"minGapSeconds"`
	JitterSeconds int `json:"jitterSeconds"`

	// MaxPerContactPerDay is the anti-annoyance cap, and the one that limits
	// the damage of a bug: a runaway loop irritates one person a few times
	// instead of earning a block from all of them.
	MaxPerContactPerDay int `json:"maxPerContactPerDay"`

	// Quiet hours, as minutes past midnight, wrapping midnight when start >
	// end. Messages inside the window are held until it ends. Set both equal
	// to disable.
	QuietHoursEnabled bool `json:"quietHoursEnabled"`
	QuietStartMinutes int  `json:"quietStartMinutes"`
	QuietEndMinutes   int  `json:"quietEndMinutes"`

	UpdatedAt time.Time `json:"updatedAt"`
}

// WhatsAppSendPolicyRowID is the fixed primary key of the one policy row.
const WhatsAppSendPolicyRowID = 1

// WhatsAppOptOut records a number that asked to stop receiving automation.
//
// Honouring this is the single most effective ban mitigation available: WhatsApp
// weights blocks and spam reports far above volume, and someone who has asked
// to be left alone and is messaged anyway is exactly who reports. It suppresses
// automated notifications only — a reply to a message they just sent, and a
// deliberate manual send by staff, still go out.
type WhatsAppOptOut struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// Digits only, normalised to 62… so the stored student/user formats all
	// resolve to one key.
	PhoneNumber string `gorm:"uniqueIndex;size:24" json:"phoneNumber"`
	ContactType string `gorm:"size:12" json:"contactType"`
	ContactName string `gorm:"size:255" json:"contactName"`
	// Source is "keyword" (they replied STOP) or "manual" (staff added them).
	Source    string    `gorm:"size:12" json:"source"`
	Note      string    `gorm:"size:255" json:"note"`
	CreatedAt time.Time `json:"createdAt"`
}

// ChatbotConversation holds per-contact AI conversation state.
type ChatbotConversation struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	ChatID        string    `gorm:"uniqueIndex;size:64" json:"chatId"`
	PhoneNumber   string    `gorm:"size:24" json:"phoneNumber"`
	StudentName   *string   `gorm:"size:255" json:"studentName"`
	StudentCrmID  *uint     `json:"studentCrmId"`                // soft FK → students_crm (cross-DB-owned; no hard constraint)
	Status        string    `gorm:"size:12;index" json:"status"` // active|expired|escalated
	MessageCount  int       `json:"messageCount"`
	LastMessageAt time.Time `gorm:"index" json:"lastMessageAt"`
	CreatedAt     time.Time `json:"createdAt"`
}

// ChatbotMessage is a single message within a conversation.
type ChatbotMessage struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	ConversationID uint      `gorm:"index" json:"conversationId"`
	Role           string    `gorm:"size:10" json:"role"` // user|assistant|system
	Content        string    `gorm:"type:text" json:"content"`
	Citations      *string   `gorm:"type:text" json:"citations"` // JSON array, e.g. ["kursus-3"]
	CreatedAt      time.Time `json:"createdAt"`
}

// NotificationSchedule is the per-type configurable notification rule.
type NotificationSchedule struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	NotificationType string    `gorm:"uniqueIndex;size:24" json:"notificationType"` // session_reminder|daily_schedule|quota_low|upsell
	Enabled          bool      `json:"enabled"`
	LeadTimeMinutes  int       `json:"leadTimeMinutes"`
	CronExpression   *string   `gorm:"size:32" json:"cronExpression"`
	TemplateText     string    `gorm:"type:text" json:"templateText"`
	// LastSentDate is the local date ("2006-01-02") a once-a-day kind last
	// went out. The daily schedule claims the day with it, so a missed minute
	// can be caught up without sending twice. Written only by the dispatcher.
	LastSentDate *string   `gorm:"size:10" json:"-"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// WhatsAppConfig is the single-row, DB-backed override of the WAHA_* environment
// variables, edited from the dashboard so the gateway can be repointed at a WAHA
// hosted elsewhere without a redeploy. A blank field falls back to the
// environment, so clearing one reverts it to the compose/.env value.
//
// Both secrets are json:"-": this struct must not be able to serialize them, no
// matter which handler ends up marshalling it.
type WhatsAppConfig struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	BaseURL     string    `gorm:"size:255" json:"baseUrl"`
	APIKey      string    `gorm:"size:255" json:"-"`
	HMACKey     string    `gorm:"size:255" json:"-"`
	SessionName string    `gorm:"size:64" json:"sessionName"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// WhatsAppConfigRowID is the fixed primary key of the one config row.
const WhatsAppConfigRowID = 1
