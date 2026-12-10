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
	"errors"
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
	"gorm.io/gorm"
)

const (
	unlockCookieName  = "hdy_student_unlock"
	unlockTTL         = 12 * time.Hour
	maxUnlockPerHour  = 5
	sessionHistoryCap = 50
	// Login is throttled per client IP: the WhatsApp number is the credential,
	// so the defence against enumerating it is a per-IP attempt cap (a per-number
	// cap does nothing — each guess targets a different number). Lenient enough
	// for a shared/NAT'd IP where several students log in, tight enough that one
	// IP cannot sweep the number space.
	loginWindow      = 15 * time.Minute
	maxLoginAttempts = 20
)

type publicNextLesson struct {
	ScheduledDate string `json:"scheduled_date"`
	StartTime     string `json:"start_time"`
	EndTime       string `json:"end_time"`
	// What will be taught, so the student can pre-read BEFORE the lesson —
	// which is the whole point of hanging material on the plan rather than
	// only on the session.
	Material     *publicMaterial `json:"material"`
	MaterialNote string          `json:"material_note"`
}

// publicMaterialFile is a pre-read attachment as the student sees it. The
// stored name never crosses the wire — the file is fetched by id through the
// gated endpoint, so the on-disk layout stays invisible.
type publicMaterialFile struct {
	ID           uint   `json:"id"`
	OriginalName string `json:"original_name"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
}

type publicMaterial struct {
	ID          uint                 `json:"id"`
	SortOrder   int                  `json:"sort_order"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Files       []publicMaterialFile `json:"files"`
}

// publicFeedback is the student's own rating echoed back, so the page can show
// "already rated" instead of offering the form again.
type publicFeedback struct {
	Rating  int    `json:"rating"`
	Comment string `json:"comment"`
}

type publicSession struct {
	// ID is exposed so the page can post feedback against this session. It is
	// safe: every feedback write re-verifies the session belongs to the student
	// the token resolves to.
	ID            uint            `json:"id"`
	MeetingNumber int             `json:"meeting_number"`
	CheckInTime   string          `json:"check_in_time"`
	CheckOutTime  string          `json:"check_out_time"`
	DeductedHours float64         `json:"deducted_hours"`
	Notes         string          `json:"notes"`
	Material      *publicMaterial `json:"material"`
	MaterialNote  string          `json:"material_note"`
	Feedback      *publicFeedback `json:"feedback"`
}

// publicActiveSession is the in-progress session, so a student who opened one
// sees it rather than an offer to open another.
type publicActiveSession struct {
	ID            uint   `json:"id"`
	MeetingNumber int    `json:"meeting_number"`
	CheckInTime   string `json:"check_in_time"`
	Source        string `json:"source"`
}

type publicStudentPage struct {
	Name                string  `json:"name"`
	QRCode              string  `json:"qr_code"`
	InstructorName      string  `json:"instructor_name"`
	RemainingQuotaHours float64 `json:"remaining_quota_hours"`
	TotalQuotaHours     float64 `json:"total_quota_hours"`
	// QuotaUnit is 'jam' or 'pertemuan'. Sent because this page does NOT go
	// through ApiService and has no catalogue of its own to derive it from —
	// and telling a sewing student they have "8 jam" left is exactly the kind
	// of fabricated number this page is built to avoid.
	QuotaUnit  string            `json:"quota_unit"`
	IsActive   bool              `json:"is_active"`
	NextLesson *publicNextLesson `json:"next_lesson"`
	Sessions   []publicSession   `json:"sessions"`

	// MeetingNumber is which meeting the NEXT session will be, so the student
	// can see "Pertemuan ke-4" alongside their remaining quota.
	MeetingNumber int `json:"meeting_number"`
	// UpcomingMaterials is the read-ahead list ("preread sisa") — the
	// curriculum items past the next meeting. Empty for personalized courses,
	// which have no curriculum at all.
	UpcomingMaterials []publicMaterial     `json:"upcoming_materials"`
	ActiveSession     *publicActiveSession `json:"active_session"`
	// CanStartSession drives the "Mulai sesi" button. The server re-checks on
	// the write; this only keeps the page from offering an action it knows
	// will fail.
	CanStartSession bool `json:"can_start_session"`
}

type publicStudentGated struct {
	NameMasked string `json:"name_masked"`
	Gate       string `json:"gate"`
}

// attemptRecord is one key's counter within the current window.
type attemptRecord struct {
	count  int
	window time.Time
}

// attemptLimiter is a per-key fixed-window counter that throttles the public
// gate endpoints — keyed by student token (unlock) or client IP (login) — and
// sweeps expired entries so its map cannot grow without bound.
type attemptLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	max     int
	entries map[string]attemptRecord
}

func newAttemptLimiter(window time.Duration, max int) *attemptLimiter {
	return &attemptLimiter{window: window, max: max, entries: map[string]attemptRecord{}}
}

// exceeded records one attempt for key and reports whether its count now exceeds
// max within the current window.
func (a *attemptLimiter) exceeded(key string) bool {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	rec := a.entries[key]
	if now.Sub(rec.window) >= a.window {
		rec.count, rec.window = 0, now
	}
	rec.count++
	a.entries[key] = rec
	// Opportunistic sweep so the map cannot grow without bound (mirrors
	// utils.RateLimit); the previous per-token map was never swept.
	if len(a.entries) > 10000 {
		for k, v := range a.entries {
			if now.Sub(v.window) >= a.window {
				delete(a.entries, k)
			}
		}
	}
	return rec.count > a.max
}

// blocked reports whether key is already over the cap in the current window,
// WITHOUT recording an attempt.
//
// Paired with fail() so only FAILURES spend the budget. Charging successes too
// would lock out the shared carrier-NAT and school-Wi-Fi IPs that Indonesian
// students overwhelmingly arrive on — the very reason main.go raised the
// group-wide budget — while doing nothing extra against enumeration, since a
// successful login is not a guess.
func (a *attemptLimiter) blocked(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	rec := a.entries[key]
	if time.Since(rec.window) >= a.window {
		return false
	}
	return rec.count >= a.max
}

// fail records one failed attempt against key.
func (a *attemptLimiter) fail(key string) {
	a.exceeded(key)
}

// unlockLimiter caps last-4 gate guesses per student token (10^4 possibilities
// means an unthrottled gate is no gate at all). loginLimiter caps WhatsApp-number
// login attempts per client IP.
var (
	unlockLimiter = newAttemptLimiter(time.Hour, maxUnlockPerHour)
	loginLimiter  = newAttemptLimiter(loginWindow, maxLoginAttempts)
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

// whatsAppLookupVariants returns the canonical stored forms of a phone number
// so a login lookup matches both admin-created students (stored "62...", via
// normalizeWhatsApp) and seeded students (stored "0..."). International form
// first, then the local zero form.
func whatsAppLookupVariants(raw string) []string {
	intl := normalizeWhatsApp(raw) // "62..."
	local := intl
	if strings.HasPrefix(intl, "62") {
		local = "0" + intl[2:]
	}
	return []string{intl, local}
}

func findStudentByToken(token string) (models.Student, bool) {
	student, err := lookupStudentByToken(token)
	return student, err == nil
}

// lookupStudentByToken tells "no such page" (gorm.ErrRecordNotFound) apart
// from a failed read.
func lookupStudentByToken(token string) (models.Student, error) {
	var student models.Student
	if token == "" {
		return student, gorm.ErrRecordNotFound
	}
	err := database.DB.Where("public_token = ?", token).First(&student).Error
	return student, err
}

// studentForToken resolves the page token, answering the request itself when
// it cannot: 404 for a token that belongs to nobody, 503 for a failed read.
//
// Both used to be the 404. The page reads a 404 as a retired link: it tells
// the student to ask the office for a new one and deletes the copy it keeps
// for offline use, the QR included. A database blip did all of that to every
// student who opened their page during it.
func studentForToken(c *gin.Context, token string) (models.Student, bool) {
	student, err := lookupStudentByToken(token)
	switch {
	case err == nil:
		return student, true
	case errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Halaman ini tidak ditemukan. Periksa lagi tautan yang kami kirim lewat WhatsApp."})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": studentPageUnavailable})
	}
	return student, false
}

const studentPageUnavailable = "Halaman belum bisa dimuat. Coba lagi sebentar lagi."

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
	student, ok := studentForToken(c, token)
	if !ok {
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
		QuotaUnit:           QuotaUnitFor(student),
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
	// Completed sessions only, newest first, capped — an unauthenticated
	// endpoint must not return unbounded rows.
	var sessions []models.StudentSession
	database.DB.Where("student_id = ? AND check_out_time IS NOT NULL", student.ID).
		Order("check_in_time DESC").Limit(sessionHistoryCap).Find(&sessions)

	// The meeting number for the NEXT session. Counted over all closed
	// sessions, not len(sessions), because the history above is capped.
	var closedCount int64
	database.DB.Model(&models.StudentSession{}).
		Where("student_id = ? AND check_out_time IS NOT NULL", student.ID).
		Count(&closedCount)
	out.MeetingNumber = NextMeetingNumber(int(closedCount))

	curriculum := studentCurriculum(student)
	out.UpcomingMaterials = toPublicMaterials(RemainingMaterials(curriculum, out.MeetingNumber))

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var plan models.LearningPlan
	if err := database.DB.Where("student_id = ? AND status = ? AND scheduled_date >= ?",
		student.ID, "planned", today).
		Order("scheduled_date ASC").Order("start_time ASC").First(&plan).Error; err == nil {
		next := &publicNextLesson{
			ScheduledDate: plan.ScheduledDate.Format("2006-01-02"),
			StartTime:     plan.StartTime,
			EndTime:       plan.EndTime,
			MaterialNote:  plan.MaterialNote,
		}
		// The instructor's explicit choice on the plan wins; otherwise fall
		// back to whatever the curriculum says this meeting is. A personalized
		// course has no curriculum, so it lands on MaterialNote alone.
		if plan.MaterialID != nil {
			next.Material = findPublicMaterial(curriculum, *plan.MaterialID)
		}
		if next.Material == nil {
			next.Material = toPublicMaterialPtr(SelectMaterialForMeeting(curriculum, out.MeetingNumber))
		}
		out.NextLesson = next
	}

	feedback := feedbackBySession(sessions)
	for _, s := range sessions {
		item := publicSession{
			ID:            s.ID,
			MeetingNumber: s.MeetingNumber,
			CheckInTime:   s.CheckInTime.Format(time.RFC3339),
			DeductedHours: s.DeductedHours,
			Notes:         s.Notes,
			MaterialNote:  s.MaterialNote,
		}
		if s.CheckOutTime != nil {
			item.CheckOutTime = s.CheckOutTime.Format(time.RFC3339)
		}
		if s.MaterialID != nil {
			item.Material = findPublicMaterial(curriculum, *s.MaterialID)
		}
		if f, ok := feedback[s.ID]; ok {
			item.Feedback = &publicFeedback{Rating: f.Rating, Comment: f.Comment}
		}
		out.Sessions = append(out.Sessions, item)
	}

	// An open session, if any. Not scoped by instructor: a substitute may have
	// opened it, and the student still needs to see it.
	var open models.StudentSession
	if err := database.DB.Where("student_id = ? AND check_out_time IS NULL", student.ID).
		Order("check_in_time DESC").First(&open).Error; err == nil {
		out.ActiveSession = &publicActiveSession{
			ID:            open.ID,
			MeetingNumber: open.MeetingNumber,
			CheckInTime:   open.CheckInTime.Format(time.RFC3339),
			Source:        open.Source,
		}
	}
	out.CanStartSession = CanStudentOpenSession(
		student.IsActive, student.RemainingQuotaHours, out.ActiveSession != nil) == nil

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
	if unlockLimiter.exceeded(token) {
		c.JSON(http.StatusTooManyRequests,
			gin.H{"error": "Terlalu banyak percobaan. Coba lagi dalam satu jam."})
		return
	}

	var in unlockInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Masukkan 4 angka terakhir nomor WhatsApp Anda."})
		return
	}

	student, ok := studentForToken(c, token)
	if !ok {
		return
	}

	wa := student.WhatsApp
	if len(wa) < 4 || strings.TrimSpace(in.Last4) != wa[len(wa)-4:] {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Angka belum cocok. Periksa lagi 4 angka terakhir nomor WhatsApp Anda."})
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

type studentLoginInput struct {
	WhatsApp string `json:"whatsapp"`
}

// studentLoginChoice is one option returned when a WhatsApp number matches more
// than one student, so the SPA can let the visitor pick which page to open.
type studentLoginChoice struct {
	NameMasked string `json:"name_masked"`
	Token      string `json:"token"`
}

// PublicStudentLogin resolves a student by their WhatsApp number and, on a
// match, issues the same signed unlock cookie the last-4 gate sets, then returns
// the student's page token so the SPA can route to /s/<token> already unlocked.
//
// Knowing the full WhatsApp number is the credential here — a deliberate product
// choice. The /api/public group's IP rate limiter throttles number-guessing, and
// the response is a uniform generic error so it cannot confirm which numbers
// belong to a student.
func PublicStudentLogin(c *gin.Context) {
	// Throttle per IP before any lookup, so one client cannot enumerate the
	// number space even within the group's per-minute budget. Only failed
	// attempts are charged (see attemptLimiter.blocked) — a school or carrier
	// NAT puts many legitimate students behind one address, and billing their
	// successful logins would lock the group out.
	ip := c.ClientIP()
	if loginLimiter.blocked(ip) {
		c.JSON(http.StatusTooManyRequests,
			gin.H{"error": "Terlalu banyak percobaan. Coba lagi beberapa saat lagi."})
		return
	}

	var in studentLoginInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Masukkan nomor WhatsApp Anda."})
		return
	}

	// Require enough digits to be a real number before touching the DB, so a
	// blank or garbage value cannot scan for the degenerate normalized form.
	digits := 0
	for _, r := range in.WhatsApp {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if digits < 8 {
		loginLimiter.fail(ip)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nomor WhatsApp ini belum terdaftar. Periksa lagi nomornya, atau hubungi kantor YPA Handayani."})
		return
	}

	// Column is whats_app — GORM's snake_case mapping of Student.WhatsApp. Fetch
	// all matches (not First): one WhatsApp number can belong to more than one
	// student, e.g. a parent's number registered for two children.
	var students []models.Student
	if err := database.DB.
		Where("whats_app IN ? AND public_token IS NOT NULL", whatsAppLookupVariants(in.WhatsApp)).
		Find(&students).Error; err != nil {
		// A failed read is not a wrong guess. It used to be answered "not
		// found" and charged to the IP, so an outage told every student
		// their number was unknown and spent the shared budget of a whole
		// school's or carrier's NAT, locking it out after the database
		// was back.
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": studentPageUnavailable})
		return
	}
	if len(students) == 0 {
		loginLimiter.fail(ip)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nomor WhatsApp ini belum terdaftar. Periksa lagi nomornya, atau hubungi kantor YPA Handayani."})
		return
	}

	// Ambiguous number: auto-routing to one child would silently lock the other
	// out, so return the masked names + tokens and let the SPA show a chooser. No
	// unlock cookie is set here — the chosen /s/<token> page still gates on the
	// last-4, the correct posture when the number alone can't identify a person.
	if len(students) > 1 {
		choices := make([]studentLoginChoice, 0, len(students))
		for _, s := range students {
			choices = append(choices, studentLoginChoice{
				NameMasked: utils.MaskName(s.Name),
				Token:      *s.PublicToken,
			})
		}
		c.JSON(http.StatusOK, gin.H{"students": choices})
		return
	}

	token := *students[0].PublicToken

	// Exactly one match: issue the same signed, path-scoped unlock cookie
	// PublicStudentUnlock sets, so the page at /s/<token> loads already unlocked.
	exp := time.Now().Add(unlockTTL)
	value := exp.UTC().Format(time.RFC3339) + "." + unlockSignature(token, exp.Unix())
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(unlockCookieName, value, int(unlockTTL.Seconds()),
		"/api/public/students/"+token, "", cookieSecure(), true)

	c.JSON(http.StatusOK, gin.H{"token": token})
}

// PublicStudentQR renders the student's scan code as a PNG.
//
// Encodes the bare 8-char code, not a URL: fewer modules means it scans faster
// off a phone screen held at an angle through a car window.
func PublicStudentQR(c *gin.Context) {
	student, ok := studentForToken(c, c.Param("token"))
	if !ok {
		return
	}
	if student.QRCode == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Halaman ini tidak ditemukan. Periksa lagi tautan yang kami kirim lewat WhatsApp."})
		return
	}
	png, err := qrcode.Encode(*student.QRCode, qrcode.Medium, 512)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "QR belum bisa dibuat. Coba lagi."})
		return
	}
	// qr_code is permanent, so this is safely cacheable — which is also what
	// lets a student screenshot it once and rely on it offline forever.
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, "image/png", png)
}
