package handlers

// Course category master (item 1 of the 2026-09-08 work order).
//
// The landing page used to derive a category's icon, tagline and image from
// three hardcoded maps keyed by the category name, so a category added through
// the admin panel rendered with a book icon, a generic tagline and a photograph
// of a car. This table is what those maps read now.
//
// Bare JSON bodies and camelCase, matching the courses/mechanisms handlers this
// sits beside rather than this service's gin.H{"data":...} convention.

import (
	"encoding/json"
	"net/http"
	"strings"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	categoryNameLimit    = 64
	categoryTaglineLimit = 160
	maxHoursPerMeeting   = 12.0
)

// allowedCategoryIcons mirrors IconName in the Angular icon component. A
// category whose icon is not in the set renders as nothing at all, so it is
// validated here rather than discovered on the landing page.
var allowedCategoryIcons = map[string]bool{
	"car": true, "scissors": true, "laptop": true, "languages": true,
	"book": true, "award": true, "users": true, "sparkles": true,
	"star": true, "shield-check": true, "clock": true, "calendar": true,
}

// DefaultCourseCategories are the five categories the catalogue shipped with,
// carrying exactly the icons, taglines and images that were hardcoded in
// course-pricing.component.ts before this table existed — so seeding reproduces
// the current landing page rather than changing it.
//
// Mengemudi is the only 'jam' category: a driving lesson bills the clock,
// everything else bills the session. It is still SOLD in meetings ("10
// Pertemuan"); HoursPerMeeting turns those into the hours quota, one each.
func DefaultCourseCategories() []models.CourseCategory {
	return []models.CourseCategory{
		{
			Name: "Mengemudi", NameEn: "Driving", Icon: "car",
			Tagline:   "Bebas ujian SIM · bimbingan sampai bisa",
			TaglineEn: "SIM test handled · guided until you can drive",
			ImageName: "manual.png", QuotaUnit: models.QuotaUnitHours, HoursPerMeeting: 1, SortOrder: 1,
		},
		{
			Name: "Menjahit", NameEn: "Sewing", Icon: "scissors",
			Tagline:   "Sertifikat kompetensi · alat disediakan",
			TaglineEn: "Competency certificate · equipment provided",
			ImageName: "sewing.png", QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 2,
		},
		{
			Name: "Komputer", NameEn: "Computer", Icon: "laptop",
			Tagline:   "Praktik langsung · materi terarah",
			TaglineEn: "Hands-on practice · structured material",
			ImageName: "computer.png", QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 3,
		},
		{
			Name: "Bahasa Inggris", NameEn: "English", Icon: "languages",
			Tagline:   "Pengajar berpengalaman · kelas kecil",
			TaglineEn: "Experienced teachers · small classes",
			ImageName: "english.png", QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 4,
		},
		{
			Name: "Bahasa Mandarin", NameEn: "Mandarin", Icon: "languages",
			Tagline:   "Pengajar berpengalaman · kelas kecil",
			TaglineEn: "Experienced teachers · small classes",
			ImageName: "mandarin.png", QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 5,
		},
		// The five categories seed/content_catalog.sql also ships courses for. Listed
		// here so a fresh install gets them as meetings-based classes; left to
		// the seeder's adoption pass they arrived as hours-based, billed their
		// students by the clock, and locked that unit at the first enrolment.
		// No bundled artwork exists for them, so they use the default image.
		{
			Name: "Tata Boga", NameEn: "Culinary", Icon: "star",
			Tagline:   "Praktik langsung di dapur · resep teruji",
			TaglineEn: "Hands-on kitchen practice · tested recipes",
			QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 6,
		},
		{
			Name: "Kecantikan", NameEn: "Beauty", Icon: "sparkles",
			Tagline:   "Praktik langsung · siap kerja",
			TaglineEn: "Hands-on practice · job-ready skills",
			QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 7,
		},
		{
			Name: "Otomotif", NameEn: "Automotive", Icon: "shield-check",
			Tagline:   "Bengkel praktik · pengajar mekanik berpengalaman",
			TaglineEn: "Workshop practice · experienced mechanics",
			QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 8,
		},
		{
			Name: "Las", NameEn: "Welding", Icon: "award",
			Tagline:   "Praktik langsung · sertifikat kompetensi",
			TaglineEn: "Hands-on practice · competency certificate",
			QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 9,
		},
		{
			Name: "Bahasa Jepang", NameEn: "Japanese", Icon: "languages",
			Tagline:   "Pengajar berpengalaman · persiapan kerja di Jepang",
			TaglineEn: "Experienced teachers · preparation for work in Japan",
			QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, SortOrder: 10,
		},
	}
}

// validateCourseCategory is pure so the rules are testable without a database.
func validateCourseCategory(cat models.CourseCategory) string {
	if strings.TrimSpace(cat.Name) == "" {
		return "Isi nama kategori."
	}
	if len([]rune(cat.Name)) > categoryNameLimit {
		return "Nama kategori paling banyak 64 karakter."
	}
	if len([]rune(cat.NameEn)) > categoryNameLimit {
		return "Nama kategori (Inggris) paling banyak 64 karakter."
	}
	if len([]rune(cat.Tagline)) > categoryTaglineLimit ||
		len([]rune(cat.TaglineEn)) > categoryTaglineLimit {
		return "Tagline paling banyak 160 karakter."
	}
	if cat.Icon != "" && !allowedCategoryIcons[cat.Icon] {
		return "Ikon tidak dikenal. Pilih ikon dari daftar."
	}
	// Rejected rather than normalized: a typo'd unit silently becoming 'jam'
	// is how a meetings-based course ends up billing by the clock.
	if cat.QuotaUnit != models.QuotaUnitHours && cat.QuotaUnit != models.QuotaUnitMeetings {
		return "Pilih satuan kuota: jam atau pertemuan."
	}
	// Only an hours-based category converts meetings into hours. Zero would
	// sell a course that grants no quota at all; the ceiling catches a typo
	// such as 60 (minutes) before it hands every new student 60x the hours.
	if cat.QuotaUnit == models.QuotaUnitHours &&
		(cat.HoursPerMeeting <= 0 || cat.HoursPerMeeting > maxHoursPerMeeting) {
		return "Jam per pertemuan harus lebih dari 0 dan paling banyak 12."
	}
	return ""
}

// ListCourseCategories is public: the landing page reads it to build its
// category tabs, icons and taglines.
//
// Returns inactive categories too, with the flag, because the admin screen uses
// the same endpoint — a retired category still has courses attached and must
// stay editable. The landing page filters on isActive.
func ListCourseCategories(c *gin.Context) {
	cats := make([]models.CourseCategory, 0)
	if err := database.DB.Order("sort_order, name").Find(&cats).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kategori tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, cats)
}

func CreateCourseCategory(c *gin.Context) {
	var cat models.CourseCategory
	if err := c.ShouldBindJSON(&cat); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	cat.ID = 0
	cat.Name = strings.TrimSpace(cat.Name)
	if cat.QuotaUnit == "" {
		cat.QuotaUnit = models.QuotaUnitHours
	}
	// Absent from the body means the shipped convention, one hour a meeting.
	if cat.HoursPerMeeting == 0 {
		cat.HoursPerMeeting = 1
	}
	if msg := validateCourseCategory(cat); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	// Names are the join key into courses.category, so a duplicate would make
	// the lookup ambiguous. The unique index is the authority; this check only
	// turns its error into a readable one.
	var existing int64
	database.DB.Model(&models.CourseCategory{}).Where("name = ?", cat.Name).Count(&existing)
	if existing > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Kategori dengan nama ini sudah ada. Pakai nama lain."})
		return
	}
	if err := database.DB.Create(&cat).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kategori belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, cat)
}

// UpdateCourseCategory edits a category, cascading a rename into
// courses.category and refusing a unit change that would reinterpret balances.
func UpdateCourseCategory(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kategori tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var current models.CourseCategory
	if err := database.DB.Where("id = ?", id).Limit(1).Find(&current).Error; err != nil || current.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kategori tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	raw, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": requestUnreadableText})
		return
	}
	var input models.CourseCategory
	if err := json.Unmarshal(raw, &input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	var sent map[string]json.RawMessage
	_ = json.Unmarshal(raw, &sent)
	keepUnsentCategoryFields(&input, current, sent)
	input.ID = current.ID
	input.Name = strings.TrimSpace(input.Name)
	if input.QuotaUnit == "" {
		input.QuotaUnit = current.QuotaUnit
	}
	if input.HoursPerMeeting == 0 {
		input.HoursPerMeeting = current.HoursPerMeeting
	}
	if input.HoursPerMeeting == 0 {
		// A row that predates the column and somehow missed its default.
		input.HoursPerMeeting = 1
	}
	if msg := validateCourseCategory(input); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	// Changing the unit would silently reinterpret every enrolled student's
	// balance — 24 hours becomes 24 meetings, with no error and no log, just
	// wrong numbers on every student page in the category. Unrecoverable
	// without knowing what the balances were beforehand, so it is refused
	// rather than warned about. Design spec §4.1.
	if input.QuotaUnit != current.QuotaUnit {
		enrolled, err := activeStudentsInCategory(current.Name)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Murid aktif di kategori ini tidak bisa diperiksa saat ini. Coba lagi sebentar lagi."})
			return
		}
		if enrolled > 0 {
			c.JSON(http.StatusConflict, gin.H{
				"error": "Satuan kuota tidak bisa diubah selama masih ada murid aktif di kategori ini. " +
					"Satuan menentukan arti sisa kuota mereka, jadi mengubahnya akan membuat sisa " +
					"kuota mereka salah dan tidak bisa dikembalikan.",
			})
			return
		}
	}

	if input.Name != current.Name {
		var clash int64
		database.DB.Model(&models.CourseCategory{}).
			Where("name = ? AND id <> ?", input.Name, current.ID).Count(&clash)
		if clash > 0 {
			c.JSON(http.StatusConflict, gin.H{"error": "Kategori dengan nama ini sudah ada. Pakai nama lain."})
			return
		}
	}

	// One transaction for the row and the cascade: courses.category holds the
	// NAME, so a rename that saved the category but not its courses would
	// orphan every course in it from its icon, tagline and quota unit.
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.CourseCategory{}).Where("id = ?", current.ID).
			Updates(map[string]interface{}{
				"name":              input.Name,
				"name_en":           input.NameEn,
				"icon":              input.Icon,
				"tagline":           input.Tagline,
				"tagline_en":        input.TaglineEn,
				"image_name":        input.ImageName,
				"quota_unit":        input.QuotaUnit,
				"hours_per_meeting": input.HoursPerMeeting,
				"sort_order":        input.SortOrder,
				"is_active":         input.IsActive,
			}).Error; err != nil {
			return err
		}
		if input.Name != current.Name {
			if err := tx.Model(&models.Course{}).
				Where("category = ?", current.Name).
				Update("category", input.Name).Error; err != nil {
				return err
			}
		}
		// Hours per meeting needs no enrolled-student guard, unlike the unit:
		// it changes how many hours a course grants from now on, while every
		// enrolled student's balance is their own copy and stays as it is.
		if input.QuotaUnit == current.QuotaUnit && input.HoursPerMeeting == current.HoursPerMeeting {
			return nil
		}
		// After the rename, so it finds the courses under their new name.
		return rerenderCategoryDurations(tx, input.Name, input.QuotaUnit, input.HoursPerMeeting)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kategori belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	database.DB.Where("id = ?", current.ID).Limit(1).Find(&input)
	c.JSON(http.StatusOK, input)
}

// keepUnsentCategoryFields fills every field the request body left out with
// the stored value, so a write that names one field changes only that one.
//
// The active/inactive switch used to send the whole row as the list had
// loaded it. If another manager had renamed the category since, the switch
// renamed it back, and the rename cascaded into every course in it, so their
// quota unit and landing-page tab went with it.
func keepUnsentCategoryFields(input *models.CourseCategory, current models.CourseCategory, sent map[string]json.RawMessage) {
	has := func(key string) bool { _, ok := sent[key]; return ok }
	if !has("name") {
		input.Name = current.Name
	}
	if !has("nameEn") {
		input.NameEn = current.NameEn
	}
	if !has("icon") {
		input.Icon = current.Icon
	}
	if !has("tagline") {
		input.Tagline = current.Tagline
	}
	if !has("taglineEn") {
		input.TaglineEn = current.TaglineEn
	}
	if !has("imageName") {
		input.ImageName = current.ImageName
	}
	if !has("quotaUnit") {
		input.QuotaUnit = current.QuotaUnit
	}
	if !has("hoursPerMeeting") {
		input.HoursPerMeeting = current.HoursPerMeeting
	}
	if !has("sortOrder") {
		input.SortOrder = current.SortOrder
	}
	if !has("isActive") {
		input.IsActive = current.IsActive
	}
}

// DeleteCourseCategory refuses while courses still reference the name.
//
// Deleting anyway would leave those courses pointing at nothing: no icon, no
// tagline, and — the part that matters — no quota unit, so their students'
// balances would silently revert to being read as hours. Retire it with
// isActive instead, which is what that flag is for.
func DeleteCourseCategory(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kategori tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var cat models.CourseCategory
	if err := database.DB.Where("id = ?", id).Limit(1).Find(&cat).Error; err != nil || cat.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kategori tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var courses int64
	if err := database.DB.Model(&models.Course{}).Where("category = ?", cat.Name).
		Count(&courses).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kursus di kategori ini tidak bisa diperiksa saat ini. Coba lagi sebentar lagi."})
		return
	}
	if courses > 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error": "Masih ada kursus di kategori ini. Pindahkan atau hapus kursusnya dulu. Agar kategori " +
				"tidak tampil, hapus centang \"Tampilkan kategori ini di landing page\".",
		})
		return
	}
	if err := database.DB.Delete(&models.CourseCategory{}, cat.ID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kategori belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	c.Status(http.StatusNoContent)
}

// activeStudentsInCategory counts active learners enrolled in any course of a
// category. Joined by name, because courses.category is a VARCHAR — there is no
// id to join along (design spec §2).
func activeStudentsInCategory(name string) (int64, error) {
	var n int64
	err := database.DB.Table("students").
		Joins("JOIN courses ON courses.id = students.course_id").
		Where("courses.category = ? AND students.is_active = ? AND students.deleted_at IS NULL",
			name, true).
		Count(&n).Error
	return n, err
}

// quotaUnitByCategory maps every category name to its unit in one query, for
// callers rendering a whole list (the course catalogue, the student roster)
// that would otherwise resolve one row at a time.
func quotaUnitByCategory() map[string]string {
	cats := make([]models.CourseCategory, 0)
	units := map[string]string{}
	if err := database.DB.Select("name, quota_unit").Find(&cats).Error; err != nil {
		return units
	}
	for _, cat := range cats {
		units[cat.Name] = NormalizeQuotaUnit(cat.QuotaUnit)
	}
	return units
}
