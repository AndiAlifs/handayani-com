package handlers

// CRM students CRUD (admin tooling). Manager-only (gated at the route).
// Migrated from the FastAPI service. Bare JSON bodies.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

// crmStatuses are the three columns of the CRM board. Anything else was stored
// and then shown on no column at all.
var crmStatuses = map[string]bool{"lead": true, "active": true, "completed": true}

// cleanCrmInput trims and checks a CRM card, and puts its number in the one
// form the rest of the system uses. Returns an Indonesian message on failure.
//
// The number is normalised as admin-created students are. Stored as typed
// ("0812-3456-7890", "+62 812 …"), it matched none of the lookup variants, so
// the landing-page sign-up did not find the open lead, opened a second card
// and greeted the person again, and their inbound messages showed as unknown.
//
// The lengths are the columns' (0001_baseline.sql): longer values failed on
// Postgres as a bare 500.
// maxCourseNameRunes is students_crm.course_name and sessions.course_name
// (0003_course_name_width.sql). Both hold a course's "Category — Specifics"
// label, which runs to 322 characters at the courses columns' widths, so a
// smaller limit would refuse a course the course screen accepted.
const maxCourseNameRunes = 330

func cleanCrmInput(s *models.StudentCrm) string {
	s.Name = strings.TrimSpace(s.Name)
	s.CourseName = strings.TrimSpace(s.CourseName)
	s.Status = strings.TrimSpace(s.Status)
	s.Phone = strings.TrimSpace(s.Phone)
	if s.Phone != "" && digitsOnly(s.Phone) != "" {
		s.Phone = normalizeWhatsApp(s.Phone)
	}
	switch {
	case s.Name == "":
		return "Nama wajib diisi"
	case utf8.RuneCountInString(s.Name) > 128:
		return "Nama terlalu panjang (maksimal 128 karakter)"
	case utf8.RuneCountInString(s.Phone) > 32:
		return "Nomor telepon terlalu panjang. Periksa lagi nomornya."
	case utf8.RuneCountInString(s.CourseName) > maxCourseNameRunes:
		return fmt.Sprintf("Nama kursus terlalu panjang (maksimal %d karakter)", maxCourseNameRunes)
	case s.Status != "" && !crmStatuses[s.Status]:
		return "Status tidak dikenal. Pilih status yang tersedia."
	case s.ProgressScore < 0 || s.ProgressScore > 100:
		return "Progres harus antara 0 dan 100"
	}
	return ""
}

func ListStudentsCrm(c *gin.Context) {
	students := make([]models.StudentCrm, 0)
	// Project created_at as a date string to match the Python wire format.
	// Ordered by the real column (qualified, since the projection reuses its
	// name), so leads from the same day still come newest first.
	if err := database.DB.Model(&models.StudentCrm{}).
		Select("id, name, phone, course_id, course_name, status, progress_score, notes, source, " +
			"to_char(created_at, 'YYYY-MM-DD') AS created_at").
		Order("students_crm.created_at DESC, id DESC").
		Find(&students).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data murid tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, students)
}

func CreateStudentCrm(c *gin.Context) {
	var student models.StudentCrm
	if err := c.ShouldBindJSON(&student); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	if msg := cleanCrmInput(&student); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	if student.Status == "" {
		student.Status = "lead" // mirror the Pydantic default
	}
	student.ID = 0
	student.CreatedAt = nil // let the DB default fill created_at
	// Staff add leads by hand here; only the public sign-up writes "website".
	student.Source = models.LeadSourceManual
	// Select only the writable columns so GORM doesn't try to insert created_at.
	if err := database.DB.Select(
		"name", "phone", "course_id", "course_name", "status", "progress_score", "notes", "source",
	).Create(&student).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data murid belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, student)
}

func UpdateStudentCrm(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Data murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	raw, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": requestUnreadableText})
		return
	}
	var student models.StudentCrm
	if err := json.Unmarshal(raw, &student); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	var sent map[string]json.RawMessage
	_ = json.Unmarshal(raw, &sent)

	var current models.StudentCrm
	if err := database.DB.Model(&models.StudentCrm{}).
		Select("id, name, phone, course_id, course_name, status, progress_score, notes, source").
		Where("id = ?", id).Limit(1).Find(&current).Error; err != nil || current.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Data murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Only the columns the request names are written; the rest keep what is
	// stored. A follow-up that sent the whole card as the board had loaded it
	// erased the line a repeat website sign-up had appended to the notes in
	// the meantime, and the course it had filled in.
	columns := []struct {
		key, column string
		keep        func()
		value       func() interface{}
	}{
		{"name", "name", func() { student.Name = current.Name }, func() interface{} { return student.Name }},
		{"phone", "phone", func() { student.Phone = current.Phone }, func() interface{} { return student.Phone }},
		{"courseId", "course_id", func() { student.CourseID = current.CourseID }, func() interface{} { return student.CourseID }},
		{"courseName", "course_name", func() { student.CourseName = current.CourseName }, func() interface{} { return student.CourseName }},
		{"status", "status", func() { student.Status = current.Status }, func() interface{} { return student.Status }},
		{"progressScore", "progress_score", func() { student.ProgressScore = current.ProgressScore }, func() interface{} { return student.ProgressScore }},
		{"notes", "notes", func() { student.Notes = current.Notes }, func() interface{} { return student.Notes }},
	}
	for _, col := range columns {
		if _, ok := sent[col.key]; !ok {
			col.keep()
		}
	}
	if msg := cleanCrmInput(&student); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	student.ID = id
	student.Source = current.Source
	// Never created_at or source. A blank status leaves the card in its
	// column rather than storing an empty one.
	updates := map[string]interface{}{}
	for _, col := range columns {
		if _, ok := sent[col.key]; ok {
			updates[col.column] = col.value()
		}
	}
	if student.Status == "" {
		delete(updates, "status")
		student.Status = current.Status
	}
	if len(updates) == 0 {
		c.JSON(http.StatusOK, student)
		return
	}
	if err := database.DB.Model(&models.StudentCrm{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan data murid belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, student)
}

func DeleteStudentCrm(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Data murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	res := database.DB.Delete(&models.StudentCrm{}, id)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data murid belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Data murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	c.Status(http.StatusNoContent)
}
