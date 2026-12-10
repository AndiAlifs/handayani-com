package handlers

// Student page link issuance: generate the two values, compose the URL, and
// deliver it over WhatsApp.

import (
	"log"
	"net/http"
	"os"
	"strings"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
)

// StudentPageURL composes the student's public page link. PUBLIC_BASE_URL must
// be the HTTPS origin serving BOTH the SPA route /s/:token and /api/public/* —
// it is what lands in the student's WhatsApp.
func StudentPageURL(token string) string {
	base := strings.TrimRight(os.Getenv("PUBLIC_BASE_URL"), "/")
	return base + "/s/" + token
}

// AssignStudentTokens fills both values on a student that lacks them.
//
// QRCode is generated once and NEVER rotated — screenshots and printouts
// depend on it. Both branches are guarded so re-running this is safe.
func AssignStudentTokens(student *models.Student) error {
	if student.PublicToken == nil || *student.PublicToken == "" {
		tok, err := utils.NewPublicToken()
		if err != nil {
			return err
		}
		student.PublicToken = &tok
	}
	if student.QRCode == nil || *student.QRCode == "" {
		code, err := utils.NewQRCode()
		if err != nil {
			return err
		}
		student.QRCode = &code
	}
	return nil
}

// SendStudentLink and SendStudentWelcome now delegate to the notification
// catalogue (handlers/notifications.go), which owns the wording, the on/off
// switch and the QR attachment. They stay as named functions because the
// admin handlers read as intent this way, and because delivery must remain
// non-fatal: the student row is the source of truth and the link is
// re-sendable, so a WhatsApp hiccup must never fail registration.
func SendStudentLink(student models.Student) error {
	if student.PublicToken == nil || student.WhatsApp == "" {
		return nil
	}
	NotifyStudentLinkResend(student)
	return nil
}

func SendStudentWelcome(student models.Student) error {
	if student.PublicToken == nil || student.WhatsApp == "" {
		return nil
	}
	NotifyStudentWelcome(student)
	return nil
}

type studentLinkResponse struct {
	URL    string `json:"url"`
	QRCode string `json:"qr_code"`
}

// loadStudentForLink fetches a student and backfills tokens if missing, so
// rows created before this feature (or outside the API) still yield a link.
func loadStudentForLink(c *gin.Context) (models.Student, bool) {
	var student models.Student
	if err := firstByIDParam(c, &student).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return student, false
	}
	if student.PublicToken == nil || student.QRCode == nil {
		if err := AssignStudentTokens(&student); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Tautan murid belum bisa dibuat. Coba lagi sebentar lagi."})
			return student, false
		}
		if err := saveStudentTokens(student); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Tautan murid belum tersimpan. Coba lagi sebentar lagi."})
			return student, false
		}
	}
	return student, true
}

// AdminGetStudentLink returns the link and code so an admin can copy it, print
// it, or read the code out over the phone.
// saveStudentTokens writes only the two token columns. A full-row Save from
// the copy the handler read put back that copy's balance, instructor and
// active flag: a lesson closed while a manager rotated a link was taught for
// free, and a reassignment or archive made meanwhile was undone.
func saveStudentTokens(student models.Student) error {
	return database.DB.Model(&models.Student{}).Where("id = ?", student.ID).
		Updates(map[string]interface{}{
			"public_token": student.PublicToken,
			"qr_code":      student.QRCode,
		}).Error
}

func AdminGetStudentLink(c *gin.Context) {
	student, ok := loadStudentForLink(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, studentLinkResponse{
		URL:    StudentPageURL(*student.PublicToken),
		QRCode: *student.QRCode,
	})
}

// AdminResendStudentLink re-delivers the link: lost chat, new phone.
func AdminResendStudentLink(c *gin.Context) {
	student, ok := loadStudentForLink(c)
	if !ok {
		return
	}
	if err := SendStudentLink(student); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Pesan WhatsApp belum terkirim: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Tautan sudah dikirim ulang."})
}

// AdminRotateStudentToken regenerates the PAGE token only.
//
// The QR code survives, so a leaked link costs nothing to fix: no reprint, no
// new habit, no rescan. That separation is the whole reason the two values are
// distinct columns.
func AdminRotateStudentToken(c *gin.Context) {
	var student models.Student
	if err := firstByIDParam(c, &student).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	tok, err := utils.NewPublicToken()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Tautan baru belum bisa dibuat. Coba lagi sebentar lagi."})
		return
	}
	student.PublicToken = &tok
	// Fills qr_code only if it was somehow absent; an existing one is kept.
	if err := AssignStudentTokens(&student); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Tautan baru belum bisa dibuat. Coba lagi sebentar lagi."})
		return
	}
	if err := saveStudentTokens(student); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Tautan baru belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if err := SendStudentLink(student); err != nil {
		log.Printf("rotate-token: WhatsApp send failed for student %d: %v", student.ID, err)
	}
	c.JSON(http.StatusOK, studentLinkResponse{
		URL:    StudentPageURL(tok),
		QRCode: *student.QRCode,
	})
}
