package handlers

// CRM students CRUD (admin tooling). Manager-only (gated at the route).
// Migrated from the FastAPI service. Bare JSON bodies.

import (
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
		return "Nomor telepon terlalu panjang"
	case utf8.RuneCountInString(s.CourseName) > 128:
		return "Nama kursus terlalu panjang (maksimal 128 karakter)"
	case s.Status != "" && !crmStatuses[s.Status]:
		return "Status tidak valid"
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list students"})
		return
	}
	c.JSON(http.StatusOK, students)
}

func CreateStudentCrm(c *gin.Context) {
	var student models.StudentCrm
	if err := c.ShouldBindJSON(&student); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create student"})
		return
	}
	c.JSON(http.StatusCreated, student)
}

func UpdateStudentCrm(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	var student models.StudentCrm
	if err := c.ShouldBindJSON(&student); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if msg := cleanCrmInput(&student); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	student.ID = id
	var count int64
	database.DB.Model(&models.StudentCrm{}).Where("id = ?", id).Count(&count)
	if count == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Student not found"})
		return
	}
	// Update the 7 writable columns; never touch created_at or source. A blank
	// status leaves the card in its column rather than storing an empty one.
	updates := map[string]interface{}{
		"name":           student.Name,
		"phone":          student.Phone,
		"course_id":      student.CourseID,
		"course_name":    student.CourseName,
		"status":         student.Status,
		"progress_score": student.ProgressScore,
		"notes":          student.Notes,
	}
	if student.Status == "" {
		delete(updates, "status")
	}
	if err := database.DB.Model(&models.StudentCrm{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update student"})
		return
	}
	c.JSON(http.StatusOK, student)
}

func DeleteStudentCrm(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	res := database.DB.Delete(&models.StudentCrm{}, id)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete student"})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Student not found"})
		return
	}
	c.Status(http.StatusNoContent)
}
