package handlers

// The landing page's sign-up form.
//
// An interested visitor leaves a name, a WhatsApp number and the course they
// want. That becomes a lead in CRM, and Yani greets them on WhatsApp
// (the lead_welcome notification, off until a manager enables it). Staff take
// it from there in CRM.
//
// This is the only anonymous write that makes the system message a phone
// number somebody typed, so most of what is here is about that: a number can
// be anyone's, a name ends up inside the message, and a script can submit as
// fast as it likes. Each guard below answers one of those.

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	// leadNameMax keeps the name a name. It is substituted into the greeting.
	leadNameMax = 60
	// maxLeadSignupsPerHour caps successful sign-ups per client IP. Only
	// successes spend it, so a visitor fixing a typo is never locked out, and
	// it is well above what one shared carrier-NAT address sends in an hour.
	maxLeadSignupsPerHour = 10
	// leadBodyLimit bounds the request body; the real payload is ~150 bytes.
	leadBodyLimit = 4 << 10
)

var leadSignupLimiter = newAttemptLimiter(time.Hour, maxLeadSignupsPerHour)

// leadSignupMu makes "is this IP over its budget, is there an open lead for
// this number, write" one step. Checked and written separately, parallel
// requests all passed the budget check and all found no open lead, so one
// script could greet the same stranger once per request. The gateway runs as
// one process, and sign-ups are rare enough that one lock for all of them
// costs nothing; the greeting is sent after it is released.
var leadSignupMu sync.Mutex

const leadSaveFailedText = "Pendaftaran belum tersimpan. Coba lagi, atau hubungi kami lewat WhatsApp."
const leadRateLimitText = "Terlalu banyak pendaftaran dari jaringan ini. Coba lagi nanti, atau hubungi kami lewat WhatsApp."

// leadNamePattern allows letters (any script, with combining marks), spaces
// and the punctuation real names use. No digits, slashes or colons: the name
// is echoed into a WhatsApp message to a number the submitter chose, and
// letting it carry a URL would turn the greeting into a free spam relay.
var leadNamePattern = regexp.MustCompile(`^[\p{L}\p{M} .,'\-]+$`)

// leadPhonePattern is an Indonesian mobile number after normalizeWhatsApp:
// 62, then 8, then 7–11 more digits (0812-345-678 up to 0812-3456-78901).
var leadPhonePattern = regexp.MustCompile(`^628[0-9]{7,11}$`)

type publicLeadInput struct {
	Name     string `json:"name"`
	WhatsApp string `json:"whatsapp"`
	// CourseID 0 means "not sure yet": a prospect who wants advice is still a
	// lead worth having.
	CourseID int `json:"courseId"`
	// Website is a honeypot. The form hides it from people; a bot that fills
	// every field fills this one too.
	Website string `json:"website"`
}

// validateLeadInput cleans and checks the name and number, returning an
// Indonesian message on failure. The form applies the same rules first.
func validateLeadInput(name, whatsapp string) (cleanName, phone, msg string) {
	cleanName = strings.Join(strings.Fields(name), " ")
	switch n := utf8.RuneCountInString(cleanName); {
	case n == 0:
		return "", "", "Isi nama Anda."
	case n < 2:
		return "", "", "Nama terlalu pendek."
	case n > leadNameMax:
		return "", "", fmt.Sprintf("Nama paling banyak %d huruf.", leadNameMax)
	case !leadNamePattern.MatchString(cleanName):
		return "", "", "Nama hanya boleh berisi huruf, spasi, titik, koma, tanda petik dan tanda hubung."
	}

	if digitsOnly(whatsapp) == "" {
		return "", "", "Isi nomor WhatsApp Anda."
	}
	phone = normalizeWhatsApp(whatsapp)
	if !leadPhonePattern.MatchString(phone) {
		return "", "", "Nomor WhatsApp belum sesuai. Gunakan nomor HP Indonesia, misalnya 0812 3456 7890."
	}
	return cleanName, phone, ""
}

// leadCourseLabel is how CRM names a course: "Category — Specifics", the same
// label the CRM screen writes when staff pick one.
func leadCourseLabel(c models.Course) string {
	parts := make([]string, 0, 2)
	for _, p := range []string{c.Category, c.Specifics} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " — ")
}

// leadSignupNote is the line a sign-up writes into the card's notes, stamped
// with when it happened so staff can see how long a lead has been waiting.
func leadSignupNote(at time.Time, repeat bool, courseName string) string {
	stamp := at.Format("02/01/2006 15:04")
	if !repeat {
		return fmt.Sprintf("[%s] Mendaftar lewat formulir website.", stamp)
	}
	if courseName == "" {
		courseName = "belum dipilih"
	}
	return fmt.Sprintf("[%s] Mendaftar lagi lewat formulir website — kursus: %s.", stamp, courseName)
}

// appendLeadNote adds a line under whatever staff have already written.
func appendLeadNote(existing, line string) string {
	if strings.TrimSpace(existing) == "" {
		return line
	}
	return strings.TrimRight(existing, "\n") + "\n" + line
}

// PublicCreateLead handles POST /api/public/leads.
//
// Always 201 with the same shape on success, whether it made a new lead or
// added to an existing one, so the response does not tell an anonymous caller
// whether a number is already in CRM.
func PublicCreateLead(c *gin.Context) {
	ip := c.ClientIP()
	// Cheap early answer for an IP already over budget; the authoritative
	// check is repeated under leadSignupMu.
	if leadSignupLimiter.blocked(ip) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": leadRateLimitText})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, leadBodyLimit)
	var in publicLeadInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": requestUnreadableText})
		return
	}

	// A filled honeypot gets the success a person would, so the bot learns
	// nothing, and nothing is written or sent.
	if strings.TrimSpace(in.Website) != "" {
		log.Printf("[leads] honeypot filled from %s; ignored", ip)
		c.JSON(http.StatusCreated, gin.H{"ok": true, "messageQueued": false})
		return
	}

	name, phone, msg := validateLeadInput(in.Name, in.WhatsApp)
	if msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	// The course name is looked up, never taken from the client: it lands in
	// CRM and in the greeting.
	courseID, courseName := 0, ""
	if in.CourseID < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kursus ini tidak ditemukan. Muat ulang halaman, lalu pilih kursus lagi."})
		return
	}
	if in.CourseID > 0 {
		var course models.Course
		if err := database.DB.First(&course, in.CourseID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Kursus ini tidak ditemukan. Muat ulang halaman, lalu pilih kursus lagi."})
				return
			}
			// A failed read is not a withdrawn course: telling the visitor
			// their course is gone sends them to pick another or give up.
			log.Printf("[leads] looking up course %d failed: %v", in.CourseID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": leadSaveFailedText})
			return
		}
		courseID, courseName = int(course.ID), leadCourseLabel(course)
	}

	lead, created, status := saveLeadSignup(ip, name, phone, courseID, courseName, time.Now())
	switch status {
	case http.StatusTooManyRequests:
		c.JSON(status, gin.H{"error": leadRateLimitText})
		return
	case http.StatusInternalServerError:
		c.JSON(status, gin.H{"error": leadSaveFailedText})
		return
	}
	if !created {
		// A repeat sign-up added to the card staff already have, and is not
		// greeted again.
		c.JSON(http.StatusCreated, gin.H{"ok": true, "messageQueued": false})
		return
	}

	// Best-effort, like every notification: the lead is saved whether or not
	// WhatsApp is up, and a failed send shows in the message log.
	queued := NotifyLeadSignup(lead)
	c.JSON(http.StatusCreated, gin.H{"ok": true, "messageQueued": queued})
}

// saveLeadSignup is the part of a sign-up that must happen one at a time:
// the IP's budget, the open-lead lookup, and the write. It returns the lead,
// whether it is new (and so owed a greeting), and 0 on success or the HTTP
// status to answer with.
func saveLeadSignup(ip, name, phone string, courseID int, courseName string, now time.Time) (models.StudentCrm, bool, int) {
	leadSignupMu.Lock()
	defer leadSignupMu.Unlock()

	if leadSignupLimiter.blocked(ip) {
		return models.StudentCrm{}, false, http.StatusTooManyRequests
	}

	// One open lead per number. Signing up again adds a line to the card
	// staff are already working instead of a second card, and does not
	// greet again: that is what stops this form being used to message the
	// same stranger over and over.
	var existing models.StudentCrm
	err := database.DB.Where("phone IN ? AND status = ?", whatsAppLookupVariants(phone), "lead").
		Order("id DESC").First(&existing).Error
	switch {
	case err == nil:
		// Appended in SQL rather than from existing.Notes: staff editing the
		// card are outside leadSignupMu, and writing back the notes read
		// above erased whatever they had saved in between.
		line := leadSignupNote(now, true, courseName)
		updates := map[string]interface{}{
			"notes": gorm.Expr("CASE WHEN TRIM(notes) = '' THEN ? ELSE RTRIM(notes, ?) || ? || ? END", line, "\n", "\n", line),
		}
		// Fill the course in if staff had none, but never overwrite one
		// they set.
		if existing.CourseID == 0 && courseID != 0 {
			updates["course_id"], updates["course_name"] = courseID, courseName
		}
		if err := database.DB.Model(&models.StudentCrm{}).Where("id = ?", existing.ID).
			Updates(updates).Error; err != nil {
			log.Printf("[leads] updating lead %d failed: %v", existing.ID, err)
			return models.StudentCrm{}, false, http.StatusInternalServerError
		}
		_ = leadSignupLimiter.exceeded(ip) // spend one sign-up from this IP's budget
		return existing, false, 0
	case !errors.Is(err, gorm.ErrRecordNotFound):
		// Not "no open lead": a lookup that failed. Creating a card here
		// would duplicate one that may exist and greet the number again.
		log.Printf("[leads] looking up an open lead failed: %v", err)
		return models.StudentCrm{}, false, http.StatusInternalServerError
	}

	lead := models.StudentCrm{
		Name:       name,
		Phone:      phone,
		CourseID:   courseID,
		CourseName: courseName,
		Status:     "lead",
		Notes:      leadSignupNote(now, false, ""),
		Source:     models.LeadSourceWebsite,
	}
	if err := database.DB.Select(
		"name", "phone", "course_id", "course_name", "status", "progress_score", "notes", "source",
	).Create(&lead).Error; err != nil {
		log.Printf("[leads] creating lead failed: %v", err)
		return models.StudentCrm{}, false, http.StatusInternalServerError
	}
	_ = leadSignupLimiter.exceeded(ip) // spend one sign-up from this IP's budget
	return lead, true, 0
}
