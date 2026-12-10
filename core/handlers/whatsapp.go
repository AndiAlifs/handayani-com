package handlers

// Manager-only WhatsApp admin endpoints (mounted under /api/admin/whatsapp).
// All WAHA calls degrade gracefully — WAHA being down never crashes the gateway.

import (
	"context"
	"net/http"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/observability"
	"handayani-core/waha"

	"github.com/gin-gonic/gin"
)

// InitWAHAMetrics seeds the WAHA session status gauge from the database cache
// and registers the outbound queue depth and send-paused GaugeFuncs.
func InitWAHAMetrics() {
	var rec models.WhatsAppSession
	if database.DB != nil && database.DB.Order("last_synced_at DESC").First(&rec).Error == nil && rec.Status != "" {
		observability.SetWAHAStatus(rec.Status)
	} else {
		observability.SetWAHAStatus("STOPPED")
	}

	observability.RegisterQueueDepth(func() float64 {
		if database.DB == nil {
			return 0
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var n int64
		if err := database.DB.WithContext(ctx).
			Model(&models.WhatsAppMessageLog{}).
			Where("direction = ? AND status = ?", "outbound", statusQueued).
			Count(&n).Error; err != nil {
			return 0
		}
		return float64(n)
	})

	observability.RegisterSendPaused(func() float64 {
		if database.DB == nil {
			return 0
		}
		p := loadSendPolicy()
		if p.Paused || inQuietHours(p, time.Now()) {
			return 1
		}
		return 0
	})
}

// syncSession upserts the local WhatsAppSession cache from a live WAHA response
// and pushes the result to any dashboard on the event stream. Every path that
// learns a fresh status goes through here, so this is the single publish point.
func syncSession(s *waha.SessionInfo) models.WhatsAppSession {
	rec := models.WhatsAppSession{SessionName: WA().Session}
	phone := ""
	if s.Me != nil {
		phone = s.Me.ID
	}
	database.DB.Where(models.WhatsAppSession{SessionName: WA().Session}).
		Assign(models.WhatsAppSession{Status: s.Status, PhoneNumber: phone, LastSyncedAt: time.Now()}).
		FirstOrCreate(&rec)
	publishWAStatus(rec)
	return rec
}

func GetWhatsAppStatus(c *gin.Context) {
	s, err := WA().GetSession()
	if err != nil {
		// Graceful degradation: return last-known cache, or a STOPPED placeholder.
		var rec models.WhatsAppSession
		database.DB.Where("session_name = ?", WA().Session).First(&rec)
		if rec.SessionName == "" {
			rec = models.WhatsAppSession{SessionName: WA().Session, Status: "STOPPED"}
		}
		if rec.Status != "" {
			observability.SetWAHAStatus(rec.Status)
		}
		c.JSON(http.StatusOK, rec)
		return
	}
	c.JSON(http.StatusOK, syncSession(s))
}

func waSessionAction(c *gin.Context, fn func() (*waha.SessionInfo, error)) {
	s, err := fn()
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Layanan WhatsApp belum bisa dihubungi. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, syncSession(s))
}

func StartWhatsApp(c *gin.Context)   { waSessionAction(c, WA().StartSession) }
func StopWhatsApp(c *gin.Context)    { waSessionAction(c, WA().StopSession) }
func RestartWhatsApp(c *gin.Context) { waSessionAction(c, WA().RestartSession) }
func LogoutWhatsApp(c *gin.Context)  { waSessionAction(c, WA().LogoutSession) }

func GetWhatsAppQR(c *gin.Context) {
	b, ct, err := WA().GetQR()
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Kode QR WhatsApp belum bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.Data(http.StatusOK, ct, b)
}

type sendTestReq struct {
	Phone string `json:"phone"`
	Text  string `json:"text"`
}

func SendTestMessage(c *gin.Context) {
	var req sendTestReq
	if err := c.ShouldBindJSON(&req); err != nil || req.Phone == "" || req.Text == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Isi nomor WhatsApp dan teks pesan, lalu kirim lagi."})
		return
	}
	phone := waha.NormalizePhone(req.Phone)
	// A number has 10 to 15 digits with its country code. Anything else used
	// to be queued as typed: a long one overflowed phone_number (varchar 24)
	// and came back as "send failed", which the screen read as WAHA being
	// down; a short one was queued for a chat that cannot exist.
	if n := len(phone); n < 10 || n > 15 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Nomor WhatsApp belum sesuai. Tulis 10 sampai 15 angka dengan kode negara, misalnya 6281234567890."})
		return
	}
	chatID := phone + "@c.us"
	rec, err := SendAndLog(chatID, req.Text, ContextManual, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Pesan gagal dimasukkan ke antrean. Coba lagi."})
		return
	}
	// Queued, not sent: the worker delivers it under the send policy, so it
	// may wait out quiet hours or a pause. The row's status says which.
	c.JSON(http.StatusOK, rec)
}
