package handlers

// Manager endpoints for the outbound rate policy and the opt-out list.
//
// These are the UI side of the ban mitigation: the limits are useless if
// nobody can see what they are currently doing, so the status payload reports
// the live queue as well as the configured numbers. A manager who cannot tell
// whether messages are held or lost will simply raise every limit.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/waha"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// sendPolicyStatus is the policy plus what the throttle is doing right now.
type sendPolicyStatus struct {
	models.WhatsAppSendPolicy
	// Defaults so the UI can offer "restore recommended" without hardcoding
	// numbers that would then drift from the server's.
	Defaults models.WhatsAppSendPolicy `json:"defaults"`

	Queued      int64      `json:"queued"`
	OldestQueue *time.Time `json:"oldestQueuedAt"`
	SentMinute  int        `json:"sentLastMinute"`
	SentHour    int        `json:"sentLastHour"`
	SentToday   int        `json:"sentToday"`
	FailedToday int64      `json:"failedToday"`
	BlockedTodo int64      `json:"blockedToday"`
	OptOutCount int64      `json:"optOutCount"`
	// Hold is why nothing is leaving at this instant, or "" when clear. Shown
	// verbatim so "quiet hours" is never mistaken for "broken".
	Hold        string     `json:"hold"`
	HoldUntil   *time.Time `json:"holdUntil"`
	LastSentAt  *time.Time `json:"lastSentAt"`
	QuietActive bool       `json:"quietHoursActive"`
}

// sendPolicyReadFailedText answers a failed read of the policy row. Showing
// the defaults instead would put them in the form, and the next save would
// write them over the limits the manager had set.
const sendPolicyReadFailedText = "Batas pengiriman tidak bisa dimuat. Coba lagi sebentar lagi."

// GetSendPolicy returns the policy and the live queue picture.
func GetSendPolicy(c *gin.Context) {
	now := time.Now()
	p, err := readSendPolicy()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": sendPolicyReadFailedText})
		return
	}
	w, err := globalSendWindow(now)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": sendPolicyReadFailedText})
		return
	}

	st := sendPolicyStatus{
		WhatsAppSendPolicy: p,
		Defaults:           defaultSendPolicy(),
		SentMinute:         w.Minute,
		SentHour:           w.Hour,
		SentToday:          w.Day,
		QuietActive:        inQuietHours(p, now),
	}
	if !w.LastSentAt.IsZero() {
		t := w.LastSentAt
		st.LastSentAt = &t
	}

	database.DB.Model(&models.WhatsAppMessageLog{}).
		Where("direction = ? AND status = ?", "outbound", statusQueued).Count(&st.Queued)
	database.DB.Model(&models.WhatsAppMessageLog{}).
		Where("direction = ? AND status = ? AND created_at >= ?", "outbound", statusFailed, startOfDay(now)).
		Count(&st.FailedToday)
	database.DB.Model(&models.WhatsAppMessageLog{}).
		Where("direction = ? AND status = ? AND created_at >= ?", "outbound", statusBlocked, startOfDay(now)).
		Count(&st.BlockedTodo)
	database.DB.Model(&models.WhatsAppOptOut{}).Count(&st.OptOutCount)

	// Limit(1).Find rather than First, so an empty queue is not logged as an
	// error on every poll of this endpoint.
	var oldest []models.WhatsAppMessageLog
	database.DB.Select("created_at").
		Where("direction = ? AND status = ?", "outbound", statusQueued).
		Order("created_at ASC").Limit(1).Find(&oldest)
	if len(oldest) == 1 {
		t := oldest[0].CreatedAt
		st.OldestQueue = &t
	}

	// Evaluate with a contact count of zero: this reports the SHARED state, so
	// a single capped contact does not read as a system-wide hold.
	if v := evaluateSendPolicy(p, sendWindow{
		LastSentAt: w.LastSentAt, Minute: w.Minute, Hour: w.Hour, Day: w.Day,
	}, now, time.Duration(p.MinGapSeconds)*time.Second); !v.Send {
		st.Hold = v.Reason
		t := v.RetryAt
		st.HoldUntil = &t
	}

	c.JSON(http.StatusOK, gin.H{"data": st})
}

type sendPolicyInput struct {
	Paused              *bool `json:"paused"`
	MaxPerMinute        *int  `json:"maxPerMinute"`
	MaxPerHour          *int  `json:"maxPerHour"`
	MaxPerDay           *int  `json:"maxPerDay"`
	MinGapSeconds       *int  `json:"minGapSeconds"`
	JitterSeconds       *int  `json:"jitterSeconds"`
	MaxPerContactPerDay *int  `json:"maxPerContactPerDay"`
	QuietHoursEnabled   *bool `json:"quietHoursEnabled"`
	QuietStartMinutes   *int  `json:"quietStartMinutes"`
	QuietEndMinutes     *int  `json:"quietEndMinutes"`
}

// UpdateSendPolicy saves the policy, validating before it can take effect.
//
// Patch semantics (every field a pointer) so the Pause switch can be flipped on
// its own without the client having to round-trip every limit — and so it
// cannot accidentally reset one it did not know about.
func UpdateSendPolicy(c *gin.Context) {
	var in sendPolicyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": requestUnreadableText})
		return
	}

	// The pause switch sends {paused} alone: every other field is what was
	// read here, so a failed read must not stand in for the stored row.
	p, err := readSendPolicy()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": sendPolicyReadFailedText})
		return
	}
	p.ID = models.WhatsAppSendPolicyRowID

	if in.Paused != nil {
		p.Paused = *in.Paused
	}
	if in.MaxPerMinute != nil {
		p.MaxPerMinute = *in.MaxPerMinute
	}
	if in.MaxPerHour != nil {
		p.MaxPerHour = *in.MaxPerHour
	}
	if in.MaxPerDay != nil {
		p.MaxPerDay = *in.MaxPerDay
	}
	if in.MinGapSeconds != nil {
		p.MinGapSeconds = *in.MinGapSeconds
	}
	if in.JitterSeconds != nil {
		p.JitterSeconds = *in.JitterSeconds
	}
	if in.MaxPerContactPerDay != nil {
		p.MaxPerContactPerDay = *in.MaxPerContactPerDay
	}
	if in.QuietHoursEnabled != nil {
		p.QuietHoursEnabled = *in.QuietHoursEnabled
	}
	if in.QuietStartMinutes != nil {
		p.QuietStartMinutes = *in.QuietStartMinutes
	}
	if in.QuietEndMinutes != nil {
		p.QuietEndMinutes = *in.QuietEndMinutes
	}

	if msg := validateSendPolicy(p); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	if err := database.DB.Save(&p).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Batas pengiriman belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	// Wake the worker so un-pausing or widening a limit takes effect now
	// rather than at the end of whatever sleep it is in.
	signalSender()
	c.JSON(http.StatusOK, gin.H{"message": "Batas pengiriman tersimpan.", "data": p})
}

// ==================== OPT-OUT LIST ====================

// ListOptOuts returns every unsubscribed number, newest first.
//
// A failed read is a 500: answered as an empty list, the screen told the
// manager that nobody had unsubscribed.
func ListOptOuts(c *gin.Context) {
	var rows []models.WhatsAppOptOut
	if err := database.DB.Order("created_at DESC").Limit(500).Find(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": optOutListReadFailedText})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows})
}

const optOutListReadFailedText = "Daftar berhenti berlangganan tidak bisa dimuat. Coba lagi sebentar lagi."

// maxOptOutDigits is E.164's limit, which also keeps a number inside the
// 24-wide phone_number column; maxOptOutNoteRunes is the note column's width.
const (
	maxOptOutDigits    = 15
	maxOptOutNoteRunes = 255
)

type optOutInput struct {
	Phone string `json:"phone"`
	Note  string `json:"note"`
}

// CreateOptOut adds a number by hand, for someone who asked to stop by phone or
// in person rather than by replying STOP.
func CreateOptOut(c *gin.Context) {
	var in optOutInput
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Phone) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Isi nomor WhatsApp yang ingin dihentikan."})
		return
	}
	// Judged on what was typed: the normalised form always carries "62", so
	// checking it would accept input with no digits at all.
	phone := waha.NormalizePhone(in.Phone)
	if digitsOnly(in.Phone) == "" || len(digitsOnly(phone)) > maxOptOutDigits {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Nomor WhatsApp belum sesuai. Tulis paling banyak 15 angka, misalnya 0812 3456 7890."})
		return
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > maxOptOutNoteRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Catatan paling banyak %d karakter", maxOptOutNoteRunes)})
		return
	}
	rec, err := recordOptOut(phone, "manual", note)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Nomor belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Nomor sudah masuk daftar berhenti berlangganan.", "data": rec})
}

// DeleteOptOut subscribes a number back in.
func DeleteOptOut(c *gin.Context) {
	if err := deleteByIDParam(c, &models.WhatsAppOptOut{}).Error; err != nil {
		// deleteByIDParam answers a non-numeric id as not found.
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Data tidak ditemukan"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Nomor belum terhapus dari daftar. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Nomor ini bisa menerima notifikasi lagi."})
}

// recordOptOut adds or refreshes an opt-out, resolving who the number belongs
// to so the list reads as names rather than digits.
//
// Idempotent: replying STOP twice must not fail, and an ON CONFLICT DO NOTHING
// would leave a stale name on a re-used number, so the identity is re-resolved
// and updated.
func recordOptOut(phone, source, note string) (models.WhatsAppOptOut, error) {
	digits := digitsOnly(phone)
	if digits == "" {
		// A blank number on the list would suppress nothing; every caller
		// that can meet one says so instead.
		return models.WhatsAppOptOut{}, errors.New("opt-out needs a phone number")
	}
	who := ResolveContact(digits)
	rec := models.WhatsAppOptOut{
		PhoneNumber: digits,
		ContactType: who.Type,
		ContactName: who.Name,
		Source:      source,
		Note:        note,
	}
	err := database.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "phone_number"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"contact_type", "contact_name", "source", "note",
		}),
	}).Create(&rec).Error
	return rec, err
}

// clearOptOut removes an opt-out by phone number, for an opt-back-in keyword.
func clearOptOut(phone string) {
	digits := digitsOnly(phone)
	if digits == "" {
		return
	}
	database.DB.Where("phone_number IN ?", whatsAppLookupVariants(digits)).
		Delete(&models.WhatsAppOptOut{})
}
