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

// SendStudentLink delivers the page link over WhatsApp.
//
// Callers must treat a failure as non-fatal: the student row is the source of
// truth and the link is re-sendable, so failing registration over a WhatsApp
// hiccup would be worse than a missing message.
func SendStudentLink(student models.Student) error {
	if student.PublicToken == nil || student.WhatsApp == "" {
		return nil
	}
	text := "Halo " + student.Name + "! Ini halaman belajar Anda di YPA Handayani:\n" +
		StudentPageURL(*student.PublicToken) +
		"\n\nBuka halaman ini dan tunjukkan QR-nya ke instruktur setiap sesi. " +
		"Simpan tangkapan layar QR agar tetap bisa dipakai tanpa internet."
	// Through SendAndLog, so a resent link appears in the message log with the
	// student's name attached like every other message.
	_, err := SendAndLog(student.WhatsApp+"@c.us", text, ContextStudentLink, &student.ID)
	return err
}

// DefaultWelcomeTemplate is what a fresh install sends until a manager edits it
// at /dashboard/pengaturan. Indonesian, the product's default language.
const DefaultWelcomeTemplate = `Selamat datang siswa baru {nama} di YPA Handayani Kendari pada kursus {kursus}.
Saya {instruktur}, yang akan membantu Anda selama program kursus.

Melalui akun ini Anda akan menerima notifikasi seperti pengingat jadwal kelas, catatan dari instruktur, dan informasi lainnya yang dapat Anda tanyakan.

Halaman belajar Anda:
{link}

Tunjukkan QR di halaman itu ke instruktur setiap sesi, dan simpan tangkapan layarnya agar tetap bisa dipakai tanpa internet.

Semoga sukses selama pembelajaran. Jika ada yang ingin ditanyakan, hubungi saya ya.`

// WelcomeTemplate returns the manager-authored template, or the default.
func WelcomeTemplate() string {
	var setting models.SystemSettings
	if err := database.DB.Where("setting_key = ?", models.SettingWhatsAppWelcomeTemplate).
		First(&setting).Error; err != nil || strings.TrimSpace(setting.SettingValue) == "" {
		return DefaultWelcomeTemplate
	}
	return setting.SettingValue
}

// SendStudentWelcome greets a newly registered student over WhatsApp and hands
// them their page link in the same message.
//
// One message, not two: the welcome carries {link} itself, because two
// WhatsApps back to back on signup reads as spam. Resends keep using the terse
// SendStudentLink text — a resend means "I lost the link", not "greet me again".
//
// Failure is non-fatal for the caller, matching SendStudentLink: the student row
// is the source of truth and the link is re-sendable, so losing a WhatsApp must
// never fail registration.
func SendStudentWelcome(student models.Student) error {
	if student.PublicToken == nil || student.WhatsApp == "" {
		return nil
	}

	vars := WelcomeVars{
		Nama: student.Name,
		Link: StudentPageURL(*student.PublicToken),
	}

	var instructor models.User
	if err := database.DB.Select("full_name, username").
		Where("id = ?", student.InstructorID).First(&instructor).Error; err == nil {
		vars.Instruktur = instructor.FullName
		if vars.Instruktur == "" {
			vars.Instruktur = instructor.Username
		}
	}

	// Course is optional — a student may have none, and the personalized
	// courses still have a name. Left empty rather than guessed.
	if student.CourseID != nil {
		var course models.Course
		if err := database.DB.First(&course, *student.CourseID).Error; err == nil {
			vars.Kursus = strings.TrimSpace(course.Category + " " + course.Specifics)
		}
	}

	_, err := SendAndLog(student.WhatsApp+"@c.us",
		RenderWelcomeTemplate(WelcomeTemplate(), vars), ContextWelcome, &student.ID)
	return err
}

type studentLinkResponse struct {
	URL    string `json:"url"`
	QRCode string `json:"qr_code"`
}

// loadStudentForLink fetches a student and backfills tokens if missing, so
// rows created before this feature (or outside the API) still yield a link.
func loadStudentForLink(c *gin.Context) (models.Student, bool) {
	var student models.Student
	if err := database.DB.First(&student, c.Param("id")).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan"})
		return student, false
	}
	if student.PublicToken == nil || student.QRCode == nil {
		if err := AssignStudentTokens(&student); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat token murid"})
			return student, false
		}
		if err := database.DB.Save(&student).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan token murid"})
			return student, false
		}
	}
	return student, true
}

// AdminGetStudentLink returns the link and code so an admin can copy it, print
// it, or read the code out over the phone.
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
		c.JSON(http.StatusBadGateway, gin.H{"error": "Gagal mengirim WhatsApp: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Tautan berhasil dikirim ulang"})
}

// AdminRotateStudentToken regenerates the PAGE token only.
//
// The QR code survives, so a leaked link costs nothing to fix: no reprint, no
// new habit, no rescan. That separation is the whole reason the two values are
// distinct columns.
func AdminRotateStudentToken(c *gin.Context) {
	var student models.Student
	if err := database.DB.First(&student, c.Param("id")).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan"})
		return
	}
	tok, err := utils.NewPublicToken()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat token"})
		return
	}
	student.PublicToken = &tok
	// Fills qr_code only if it was somehow absent; an existing one is kept.
	if err := AssignStudentTokens(&student); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat token"})
		return
	}
	if err := database.DB.Save(&student).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan token"})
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
