package handlers

// Course catalog CRUD (PRD Epic 2). Migrated from the FastAPI service.
// Public (no auth) reads, bare JSON bodies — matches the Angular ApiService
// contract, not this service's gin.H{"data":...} envelope convention.

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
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
// MySQL (backend/app/routers/rag.py) and never passes through this handler.
//
// A zero value means a legacy row whose free text nobody has re-entered; the
// caller keeps whatever was submitted rather than overwriting it with "0 jam".
func renderCourseDuration(value int, unit string) string {
	if value <= 0 {
		return ""
	}
	if NormalizeQuotaUnit(unit) == models.QuotaUnitMeetings {
		return fmt.Sprintf("%d Pertemuan", value)
	}
	return fmt.Sprintf("%d Jam", value)
}

// applyCourseDuration fills Duration from DurationValue using the category's
// unit, leaving a legacy row's text alone when no number was supplied.
func applyCourseDuration(course *models.Course) {
	var cat models.CourseCategory
	database.DB.Select("quota_unit").
		Where("name = ?", course.Category).Limit(1).Find(&cat)
	if rendered := renderCourseDuration(course.DurationValue, cat.QuotaUnit); rendered != "" {
		course.Duration = rendered
	}
}

func ListCourses(c *gin.Context) {
	courses := make([]models.Course, 0)
	if err := database.DB.Order("category, id").Find(&courses).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list courses"})
		return
	}
	c.JSON(http.StatusOK, courses)
}

func CreateCourse(c *gin.Context) {
	var course models.Course
	if err := c.ShouldBindJSON(&course); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	course.ID = 0
	// The image is set by its own upload endpoint, which needs a course id.
	// Accepting it here would let a client point a course at any stored file.
	course.ImageName = ""
	course.Category = strings.TrimSpace(course.Category)
	applyCourseDuration(&course)
	if err := database.DB.Create(&course).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create course"})
		return
	}
	c.JSON(http.StatusCreated, course)
}

func UpdateCourse(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	var course models.Course
	if err := c.ShouldBindJSON(&course); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var existing models.Course
	if err := database.DB.Where("id = ?", id).Limit(1).Find(&existing).Error; err != nil || existing.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Course not found"})
		return
	}

	course.ID = id
	// Carried over rather than taken from the body: the upload endpoint owns
	// this column, so a form submit must not be able to reassign or clear it.
	course.ImageName = existing.ImageName
	course.Category = strings.TrimSpace(course.Category)
	applyCourseDuration(&course)
	if err := database.DB.Save(&course).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update course"})
		return
	}
	c.JSON(http.StatusOK, course)
}

func DeleteCourse(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	var course models.Course
	database.DB.Where("id = ?", id).Limit(1).Find(&course)
	if err := database.DB.Delete(&models.Course{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete course"})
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
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	var course models.Course
	if err := database.DB.Where("id = ?", id).Limit(1).Find(&course).Error; err != nil || course.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kursus tidak ditemukan"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBytes)
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih gambar yang akan diunggah (maksimal 10 MB)"})
		return
	}

	storedName, mimeType, err := storeUpload(fh)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// Checked after storing because the type is sniffed from the written
	// content, not from the request. The stray file is removed on rejection.
	if !courseImageTypes[mimeType] {
		os.Remove(filepath.Join(uploadDir(), storedName))
		c.JSON(http.StatusBadRequest, gin.H{"error": "Gunakan gambar PNG, JPG atau WebP"})
		return
	}

	previous := course.ImageName
	if err := database.DB.Model(&models.Course{}).Where("id = ?", course.ID).
		Update("image_name", storedName).Error; err != nil {
		os.Remove(filepath.Join(uploadDir(), storedName))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan gambar"})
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
