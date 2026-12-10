package handlers

// Course catalog CRUD (PRD Epic 2). Migrated from the FastAPI service.
// Public (no auth) reads, bare JSON bodies — matches the Angular ApiService
// contract, not this service's gin.H{"data":...} envelope convention.

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// courseImageTypes is narrower than allowedUploadTypes on purpose: a PDF is a
// legitimate pre-read handout but not a catalogue photograph, and the landing
// page renders this straight into an <img>.
var courseImageTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/webp": true,
}

// renderCourseDuration turns the numeric duration into the display string held
// in courses.duration.
//
// Pure, and the single writer of that column, which is what keeps the string
// and the number from drifting. The column stays denormalized rather than
// derived at read time because the RAG knowledge-sync reads it straight from
// the database (backend/app/routers/rag.py) and never passes through this handler.
//
// The value is the number of MEETINGS, whatever the category's unit: every
// course is sold as "N Pertemuan". An hours-based category also states the
// hours that buys — meetings × hours per meeting — because that is the quota
// its students are charged against: "10 Pertemuan (10 Jam)".
//
// A zero value means a legacy row whose free text nobody has re-entered; the
// caller keeps whatever was submitted rather than overwriting it with "0 jam".
func renderCourseDuration(meetings int, unit string, hoursPerMeeting float64) string {
	if meetings <= 0 {
		return ""
	}
	if NormalizeQuotaUnit(unit) == models.QuotaUnitMeetings {
		return fmt.Sprintf("%d Pertemuan", meetings)
	}
	if hoursPerMeeting <= 0 {
		hoursPerMeeting = 1
	}
	return fmt.Sprintf("%d Pertemuan (%s Jam)", meetings,
		durationHoursText(float64(meetings)*hoursPerMeeting))
}

// durationHoursText writes an hour count the Indonesian way without padding:
// "10", "12,5", "13,25". hoursText (notify.go) always keeps two decimals,
// which reads fine for a balance but not in a catalogue line.
func durationHoursText(h float64) string {
	s := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", h), "0"), ".")
	return strings.Replace(s, ".", ",", 1)
}

// rerenderCategoryDurations rewrites courses.duration for every course in a
// category whose unit or hours per meeting has just changed. Without it a
// switch to 'pertemuan', or from one hour a meeting to one and a half, would
// leave the old text on the landing page and in the RAG sync until each course
// was re-saved by hand. Legacy rows (duration_value 0) keep their free text,
// as they do on save.
func rerenderCategoryDurations(tx *gorm.DB, category, unit string, hoursPerMeeting float64) error {
	var courses []models.Course
	if err := tx.Select("id, duration_value").
		Where("category = ? AND duration_value > 0", category).Find(&courses).Error; err != nil {
		return err
	}
	for _, course := range courses {
		if err := tx.Model(&models.Course{}).Where("id = ?", course.ID).
			Update("duration", renderCourseDuration(course.DurationValue, unit, hoursPerMeeting)).Error; err != nil {
			return err
		}
	}
	return nil
}

// applyCourseDuration fills Duration from DurationValue using the category's
// unit, leaving a legacy row's text alone when no number was supplied.
func applyCourseDuration(course *models.Course) {
	var cat models.CourseCategory
	database.DB.Select("quota_unit, hours_per_meeting").
		Where("name = ?", course.Category).Limit(1).Find(&cat)
	if rendered := renderCourseDuration(course.DurationValue, cat.QuotaUnit, cat.HoursPerMeeting); rendered != "" {
		course.Duration = rendered
	}
}

// RenderLegacyCourseDurations brings courses written before meetings became
// the unit of sale into the current format. Called once per boot, after
// seeding, so it also renders the catalogue seed's rows (seed/content_catalog.sql
// fills duration_value from their text).
//
// It only touches text the old code could have produced from the same number:
// "10 Pertemuan" (the legacy free text the backfill read its digits from),
// "10 Jam" (the previous renderer, for an hours-based category) and "3 Bulan".
//
// Months are deliberate. The catalogue no longer sells by the month — every
// course is a number of sessions now — and the owner chose (2026-10-28) to
// keep each course's number as its session count until a manager corrects it
// on the Kursus screen: "3 Bulan" becomes "3 Pertemuan". The number is already
// in duration_value; this makes the published text say
// the same thing as the number the quota rules read.
//
// Anything else is left alone, and already-rendered rows no longer match any
// of the three shapes, which is what makes this safe to run on every boot.
func RenderLegacyCourseDurations() {
	var courses []models.Course
	if err := database.DB.Select("id, category, duration, duration_value").
		Where("duration_value > 0").Find(&courses).Error; err != nil {
		// courses is created by database/migrations/0001_baseline.sql and may be absent on a
		// partially migrated database; the catalogue still serves its stored text.
		log.Printf("Legacy course durations skipped: %v", err)
		return
	}

	cats := make([]models.CourseCategory, 0)
	if err := database.DB.Select("name, quota_unit, hours_per_meeting").Find(&cats).Error; err != nil {
		// Without the categories every course would render as hours, and the
		// rendered text no longer matches a legacy shape — so a wrong guess
		// here could never be corrected on a later boot. Try again next boot.
		log.Printf("Legacy course durations skipped (categories unreadable): %v", err)
		return
	}
	byName := make(map[string]models.CourseCategory, len(cats))
	for _, cat := range cats {
		byName[cat.Name] = cat
	}

	updated := 0
	for _, course := range courses {
		if !isLegacyDurationText(course.Duration, course.DurationValue) {
			continue
		}
		cat := byName[course.Category]
		rendered := renderCourseDuration(course.DurationValue, cat.QuotaUnit, cat.HoursPerMeeting)
		if rendered == course.Duration {
			continue
		}
		if err := database.DB.Model(&models.Course{}).Where("id = ?", course.ID).
			Update("duration", rendered).Error; err != nil {
			log.Printf("Legacy course duration %d not updated: %v", course.ID, err)
			continue
		}
		updated++
	}
	if updated > 0 {
		log.Printf("Rendered %d legacy course duration(s) as meetings", updated)
	}
}

// isLegacyDurationText reports whether text is exactly what the old code or
// the old catalogue wrote for this number: "<n> Pertemuan", "<n> Jam" or
// "<n> Bulan".
func isLegacyDurationText(text string, value int) bool {
	text = strings.TrimSpace(text)
	for _, word := range []string{"Pertemuan", "Jam", "Bulan"} {
		if strings.EqualFold(text, fmt.Sprintf("%d %s", value, word)) {
			return true
		}
	}
	return false
}

// activeStudentsOnCourse counts the active, non-deleted students enrolled in a
// course — the ones whose balance the course's unit decides.
func activeStudentsOnCourse(courseID uint) (int64, error) {
	var n int64
	err := database.DB.Table("students").
		Where("course_id = ? AND is_active = ? AND deleted_at IS NULL", courseID, true).
		Count(&n).Error
	return n, err
}

// unitOfCategory is a category's normalised quota unit; hours for a name with
// no master row, as QuotaUnitFor resolves it.
func unitOfCategory(name string) string {
	var cat models.CourseCategory
	database.DB.Select("quota_unit").Where("name = ?", name).Limit(1).Find(&cat)
	return NormalizeQuotaUnit(cat.QuotaUnit)
}

func ListCourses(c *gin.Context) {
	courses := make([]models.Course, 0)
	if err := database.DB.Order("category, id").Find(&courses).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Daftar kursus tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, courses)
}

func CreateCourse(c *gin.Context) {
	var course models.Course
	if err := c.ShouldBindJSON(&course); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	course.ID = 0
	// The image is set by its own upload endpoint, which needs a course id.
	// Accepting it here would let a client point a course at any stored file.
	course.ImageName = ""
	course.Category = strings.TrimSpace(course.Category)
	if msg := validateCourseInput(course); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	applyCourseDuration(&course)
	if err := database.DB.Create(&course).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kursus belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, course)
}

func UpdateCourse(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kursus tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var course models.Course
	if err := c.ShouldBindJSON(&course); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var existing models.Course
	if err := database.DB.Where("id = ?", id).Limit(1).Find(&existing).Error; err != nil || existing.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kursus tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	course.ID = id
	// Carried over rather than taken from the body: the upload endpoint owns
	// this column, so a form submit must not be able to reassign or clear it.
	course.ImageName = existing.ImageName
	course.Category = strings.TrimSpace(course.Category)
	if msg := validateCourseInput(course); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	// Moving the course to a category with the other unit would reinterpret
	// every enrolled student's balance — the change UpdateCourseCategory
	// refuses for a whole category and AdminUpdateStudent for one student.
	if course.Category != existing.Category &&
		unitOfCategory(course.Category) != unitOfCategory(existing.Category) {
		enrolled, err := activeStudentsOnCourse(id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data murid aktif tidak bisa diperiksa. Coba lagi sebentar lagi."})
			return
		}
		if enrolled > 0 {
			c.JSON(http.StatusConflict, gin.H{
				"error": "Kategori baru memakai satuan kuota yang berbeda (jam atau pertemuan), padahal masih ada " +
					"murid aktif di kursus ini. Sisa kuota mereka akan terbaca salah. Pindahkan atau nonaktifkan " +
					"muridnya dulu, atau pilih kategori dengan satuan yang sama.",
			})
			return
		}
	}
	applyCourseDuration(&course)
	// image_name is UploadCourseImage's column. Written back from the copy read
	// above, a photo uploaded while this form was open was replaced by the old
	// name, whose file the upload had already deleted.
	if err := database.DB.Omit("image_name").Save(&course).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan kursus belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, course)
}

func DeleteCourse(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kursus tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var course models.Course
	database.DB.Where("id = ?", id).Limit(1).Find(&course)

	// Refused while active students are enrolled: with the course gone,
	// QuotaUnitFor falls back to hours, so a meetings student would start
	// being billed by the clock. Archive or move them first.
	enrolled, err := activeStudentsOnCourse(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data murid aktif tidak bisa diperiksa. Coba lagi sebentar lagi."})
		return
	}
	if enrolled > 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error": fmt.Sprintf("Masih ada %d murid aktif di kursus ini. Pindahkan atau nonaktifkan muridnya dulu.", enrolled),
		})
		return
	}

	// The instructor mappings go with it. A leftover row would leave an
	// instructor mapped only to this course "restricted" to a course that no
	// longer exists, and the murid picker reads restricted-to-nothing as
	// "never offer them" — empty means unrestricted, not this.
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("course_id = ?", id).Delete(&models.InstructorCourse{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Course{}, id).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kursus belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	// Best-effort: an orphaned file wastes a few hundred KB, whereas failing
	// the delete over it would leave a course nobody can remove.
	if course.ImageName != "" {
		os.Remove(filepath.Join(uploadDir(), course.ImageName))
	}
	c.Status(http.StatusNoContent)
}

// UploadCourseImage replaces a course's catalogue photograph.
//
// Reuses the pre-read pipeline (storeUpload): MIME sniffed from the content
// rather than trusted from the filename, stored under a generated name with a
// mapped extension, capped before the body is read.
func UploadCourseImage(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kursus tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var course models.Course
	if err := database.DB.Where("id = ?", id).Limit(1).Find(&course).Error; err != nil || course.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kursus tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBytes)
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih gambar yang akan diunggah. Ukurannya paling besar 10 MB."})
		return
	}

	storedName, mimeType, err := storeUpload(fh)
	if err != nil {
		// Only an unsupported format is the uploader's to fix. A disk or
		// filesystem error is the server's, and its text names server paths.
		if err == errUnsupportedUpload {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gambar belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	// Checked after storing because the type is sniffed from the written
	// content, not from the request. The stray file is removed on rejection.
	if !courseImageTypes[mimeType] {
		os.Remove(filepath.Join(uploadDir(), storedName))
		c.JSON(http.StatusBadRequest, gin.H{"error": "Gunakan gambar berformat PNG, JPG, atau WebP."})
		return
	}

	previous := course.ImageName
	if err := database.DB.Model(&models.Course{}).Where("id = ?", course.ID).
		Update("image_name", storedName).Error; err != nil {
		os.Remove(filepath.Join(uploadDir(), storedName))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gambar belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	// Only after the row points at the new file, so a failed update never
	// leaves the course referencing a file that has been deleted.
	if previous != "" && previous != storedName {
		os.Remove(filepath.Join(uploadDir(), previous))
	}

	course.ImageName = storedName
	c.JSON(http.StatusOK, course)
}

// GetCourseImage streams a course's photograph. Public: it is catalogue
// artwork on the landing page, which anonymous visitors read.
//
// 404 rather than a placeholder when there is no image — the frontend already
// falls back to the category image and then to a bundled asset, and serving a
// stand-in here would hide a failed upload.
func GetCourseImage(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	var course models.Course
	if err := database.DB.Select("image_name").
		Where("id = ?", id).Limit(1).Find(&course).Error; err != nil || course.ImageName == "" {
		c.Status(http.StatusNotFound)
		return
	}
	// Base of the stored name only. It is generated server-side, but joining a
	// database string into a path without this is how a bad row becomes a
	// traversal.
	path := filepath.Join(uploadDir(), filepath.Base(course.ImageName))
	info, err := os.Stat(path)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer f.Close()

	ext := strings.ToLower(filepath.Ext(path))
	mime := "image/jpeg"
	switch ext {
	case ".png":
		mime = "image/png"
	case ".webp":
		mime = "image/webp"
	}
	// Cached: the stored name changes on every replacement, so a new upload
	// arrives under a new URL and cannot be served stale.
	c.Header("Cache-Control", "public, max-age=86400")
	c.DataFromReader(http.StatusOK, info.Size(), mime, f, nil)
}

// validateCourseInput refuses what the landing page and the chatbot's
// knowledge base would print as-is: a negative price ("Rp-500.000") or a course
// with no category, which no category tab would ever show. It also refuses
// text longer than its column (0001_baseline.sql). Postgres rejects that, and
// the screen got a bare "Failed to update course" naming no field.
func validateCourseInput(course models.Course) string {
	if course.Category == "" {
		return "Kategori wajib diisi"
	}
	if course.Price < 0 || course.RegistrationFee < 0 {
		return "Harga dan biaya pendaftaran tidak boleh negatif"
	}
	switch {
	case utf8.RuneCountInString(course.Category) > 64:
		return "Kategori terlalu panjang (maksimal 64 karakter)"
	case utf8.RuneCountInString(course.ProgramType) > 32:
		return "Jenis program terlalu panjang (maksimal 32 karakter)"
	case utf8.RuneCountInString(course.Specifics) > 255:
		return "Spesifikasi terlalu panjang (maksimal 255 karakter)"
	case utf8.RuneCountInString(course.Remarks) > 255:
		return "Keterangan terlalu panjang (maksimal 255 karakter)"
	// A duration number replaces the text with a short rendered one; without
	// one the text is stored as sent.
	case course.DurationValue <= 0 && utf8.RuneCountInString(course.Duration) > 64:
		return "Durasi terlalu panjang (maksimal 64 karakter)"
	}
	return ""
}
