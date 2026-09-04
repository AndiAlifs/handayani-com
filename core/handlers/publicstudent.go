package handlers

// Public, unauthenticated student page.
//
// Every miss returns the same generic 404: a bad token and an archived student
// are indistinguishable, so the endpoint cannot be used to probe for valid
// tokens.
//
// The gate is the last 4 digits of the student's own WhatsApp number. Four
// digits is only 10^4, so the attempt limiter — not the secret — is what makes
// it meaningful.
//
// JSON is snake_case here, matching models.Student / models.StudentSession.
// CLAUDE.md's camelCase rule covers the models/knowledge.go content structs.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
	qrcode "github.com/skip2/go-qrcode"
)

const (
	unlockCookieName  = "hdy_student_unlock"
	unlockTTL         = 12 * time.Hour
	maxUnlockPerHour  = 5
	sessionHistoryCap = 50
)

type publicNextLesson struct {
	ScheduledDate string `json:"scheduled_date"`
	StartTime     string `json:"start_time"`
	EndTime       string `json:"end_time"`
}

type publicSession struct {
	CheckInTime   string  `json:"check_in_time"`
	CheckOutTime  string  `json:"check_out_time"`
	DeductedHours float64 `json:"deducted_hours"`
}

type publicStudentPage struct {
	Name                string            `json:"name"`
	QRCode              string            `json:"qr_code"`
	InstructorName      string            `json:"instructor_name"`
	RemainingQuotaHours float64           `json:"remaining_quota_hours"`
	TotalQuotaHours     float64           `json:"total_quota_hours"`
	IsActive            bool              `json:"is_active"`
	NextLesson          *publicNextLesson `json:"next_lesson"`
	Sessions            []publicSession   `json:"sessions"`
}

type publicStudentGated struct {
	NameMasked string `json:"name_masked"`
	Gate       string `json:"gate"`
}

// unlockAttempts throttles gate guesses per token, independently of the IP
// limiter: 10^4 possibilities means an unthrottled gate is no gate at all.
type unlockRecord struct {
	count  int
	window time.Time
}

var (
	unlockMu       sync.Mutex
	unlockAttempts = map[string]unlockRecord{}
)

// unlockSecret reuses JWT_SECRET, which main.go already refuses to start
// without, so there is no second secret to manage or forget.
func unlockSecret() []byte {
	return []byte(os.Getenv("JWT_SECRET"))
}

// cookieSecure reports whether the gate cookie should carry the Secure flag.
//
// Derived from PUBLIC_BASE_URL's scheme rather than hardcoded: a Secure cookie
// is discarded by browsers over plain HTTP (localhost excepted), which would
// silently make the gate re-prompt on every reload during local or LAN testing.
// Fails closed — anything that is not explicitly http:// gets Secure.
func cookieSecure() bool {
	return !strings.HasPrefix(os.Getenv("PUBLIC_BASE_URL"), "http://")
}

// unlockSignature binds a cookie to one student token, so an unlocked link can
// never unlock a different student's page.
func unlockSignature(token string, exp int64) string {
	mac := hmac.New(sha256.New, unlockSecret())
	mac.Write([]byte(token))
	mac.Write([]byte("|"))
	mac.Write([]byte(time.Unix(exp, 0).UTC().Format(time.RFC3339)))
	return hex.EncodeToString(mac.Sum(nil))
}

func findStudentByToken(token string) (models.Student, bool) {
	var student models.Student
	if token == "" {
		return student, false
	}
	if err := database.DB.Where("public_token = ?", token).First(&student).Error; err != nil {
		return student, false
	}
	return student, true
}

// isUnlocked verifies the cookie is well-formed, unexpired, and signed for
// THIS token. hmac.Equal, not ==, so the comparison is constant-time.
func isUnlocked(c *gin.Context, token string) bool {
	raw, err := c.Cookie(unlockCookieName)
	if err != nil {
		return false
	}
	parts := strings.SplitN(raw, ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := time.Parse(time.RFC3339, parts[0])
	if err != nil || time.Now().After(exp) {
		return false
	}
	return hmac.Equal([]byte(parts[1]), []byte(unlockSignature(token, exp.Unix())))
}

// PublicStudentPage returns the masked stub until the gate is satisfied, then
// the full self-service payload.
func PublicStudentPage(c *gin.Context) {
	token := c.Param("token")
	student, ok := findStudentByToken(token)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Halaman tidak ditemukan"})
		return
	}

	if !isUnlocked(c, token) {
		c.JSON(http.StatusOK, publicStudentGated{
			NameMasked: utils.MaskName(student.Name),
			Gate:       "whatsapp_last4",
		})
		return
	}
	c.JSON(http.StatusOK, buildPublicStudentPage(student))
}

func buildPublicStudentPage(student models.Student) publicStudentPage {
	out := publicStudentPage{
		Name:                student.Name,
		RemainingQuotaHours: student.RemainingQuotaHours,
		TotalQuotaHours:     student.TotalQuotaHours,
		IsActive:            student.IsActive,
		Sessions:            []publicSession{},
	}
	if student.QRCode != nil {
		out.QRCode = *student.QRCode
	}

	var instructor models.User
	if err := database.DB.Select("full_name, username").
		Where("id = ?", student.InstructorID).First(&instructor).Error; err == nil {
		out.InstructorName = instructor.FullName
		if out.InstructorName == "" {
			out.InstructorName = instructor.Username
		}
	}

	// meeting_point is deliberately absent: the student already knows their own
	// pickup spot, and it is the one field that turns a forwarded link into
	// "named person, this place, this time".
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var plan models.LearningPlan
	if err := database.DB.Where("student_id = ? AND status = ? AND scheduled_date >= ?",
		student.ID, "planned", today).
		Order("scheduled_date ASC").Order("start_time ASC").First(&plan).Error; err == nil {
		out.NextLesson = &publicNextLesson{
			ScheduledDate: plan.ScheduledDate.Format("2006-01-02"),
			StartTime:     plan.StartTime,
			EndTime:       plan.EndTime,
		}
	}

	// Completed sessions only, newest first, capped — an unauthenticated
	// endpoint must not return unbounded rows.
	var sessions []models.StudentSession
	database.DB.Where("student_id = ? AND check_out_time IS NOT NULL", student.ID).
		Order("check_in_time DESC").Limit(sessionHistoryCap).Find(&sessions)
	for _, s := range sessions {
		item := publicSession{
			CheckInTime:   s.CheckInTime.Format(time.RFC3339),
			DeductedHours: s.DeductedHours,
		}
		if s.CheckOutTime != nil {
			item.CheckOutTime = s.CheckOutTime.Format(time.RFC3339)
		}
		out.Sessions = append(out.Sessions, item)
	}
	return out
}

type unlockInput struct {
	Last4 string `json:"last4"`
}

// PublicStudentUnlock satisfies the gate and sets the signed cookie.
func PublicStudentUnlock(c *gin.Context) {
	token := c.Param("token")

	// Throttle first, before any lookup, so a guessing loop cannot use the
	// response timing or shape to learn anything either.
	unlockMu.Lock()
	rec := unlockAttempts[token]
	if time.Since(rec.window) >= time.Hour {
		rec.count, rec.window = 0, time.Now()
	}
	rec.count++
	unlockAttempts[token] = rec
	over := rec.count > maxUnlockPerHour
	unlockMu.Unlock()

	if over {
		c.JSON(http.StatusTooManyRequests,
			gin.H{"error": "Terlalu banyak percobaan, coba lagi dalam satu jam"})
		return
	}

	var in unlockInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Masukkan 4 angka terakhir nomor WhatsApp Anda"})
		return
	}

	student, ok := findStudentByToken(token)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Halaman tidak ditemukan"})
		return
	}

	wa := student.WhatsApp
	if len(wa) < 4 || strings.TrimSpace(in.Last4) != wa[len(wa)-4:] {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nomor tidak cocok"})
		return
	}

	exp := time.Now().Add(unlockTTL)
	value := exp.UTC().Format(time.RFC3339) + "." + unlockSignature(token, exp.Unix())
	// Path-scoped to this student's endpoint so one unlocked link never
	// unlocks another. Secure + HttpOnly: the page is HTTPS-only anyway, and
	// no script needs to read this.
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(unlockCookieName, value, int(unlockTTL.Seconds()),
		"/api/public/students/"+token, "", cookieSecure(), true)

	c.JSON(http.StatusOK, buildPublicStudentPage(student))
}

// PublicStudentQR renders the student's scan code as a PNG.
//
// Encodes the bare 8-char code, not a URL: fewer modules means it scans faster
// off a phone screen held at an angle through a car window.
func PublicStudentQR(c *gin.Context) {
	student, ok := findStudentByToken(c.Param("token"))
	if !ok || student.QRCode == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Halaman tidak ditemukan"})
		return
	}
	png, err := qrcode.Encode(*student.QRCode, qrcode.Medium, 512)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat QR"})
		return
	}
	// qr_code is permanent, so this is safely cacheable — which is also what
	// lets a student screenshot it once and rely on it offline forever.
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, "image/png", png)
}
