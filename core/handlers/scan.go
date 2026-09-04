package handlers

// GET /api/instructor/scan/:code — resolve a scanned or typed code to a
// confirmation payload, CREATING NOTHING.
//
// The scan is a lookup, not a write. A scan that opened a session directly
// would turn every misfire — wrong QR in frame, double tap, a card left in
// view — into a real quota-affecting record needing admin cleanup.

import (
	"net/http"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
)

type scanStudent struct {
	ID                  uint    `json:"id"`
	Name                string  `json:"name"`
	RemainingQuotaHours float64 `json:"remaining_quota_hours"`
	IsActive            bool    `json:"is_active"`
}

type scanInstructor struct {
	ID       uint   `json:"id"`
	FullName string `json:"full_name"`
}

type scanPlan struct {
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

type scanActiveSession struct {
	ID          uint   `json:"id"`
	StudentName string `json:"student_name"`
}

type scanResponse struct {
	Student            scanStudent        `json:"student"`
	AssignedInstructor scanInstructor     `json:"assigned_instructor"`
	IsSubstitute       bool               `json:"is_substitute"`
	TodayPlan          *scanPlan          `json:"today_plan"`
	Blockers           []string           `json:"blockers"`
	ActiveSession      *scanActiveSession `json:"active_session"`
}

func ResolveScan(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)
	code := utils.NormalizeQRCode(c.Param("code"))

	var student models.Student
	// Looked up regardless of assignment: a substitute covering illness must
	// not be blocked at the roadside. The substitute flag below is how the
	// exception stays reviewable.
	if err := database.DB.Where("qr_code = ?", code).First(&student).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kode murid tidak ditemukan"})
		return
	}

	var openSession models.StudentSession
	hasOpen := database.DB.Where("instructor_id = ? AND check_out_time IS NULL", instructorID).
		Order("check_in_time DESC").First(&openSession).Error == nil

	out := scanResponse{
		Student: scanStudent{
			ID:                  student.ID,
			Name:                student.Name,
			RemainingQuotaHours: student.RemainingQuotaHours,
			IsActive:            student.IsActive,
		},
		IsSubstitute: student.InstructorID != instructorID,
		Blockers:     ScanBlockers(student.IsActive, student.RemainingQuotaHours, hasOpen),
	}

	var assigned models.User
	if err := database.DB.Select("id, full_name, username").
		Where("id = ?", student.InstructorID).First(&assigned).Error; err == nil {
		name := assigned.FullName
		if name == "" {
			name = assigned.Username
		}
		out.AssignedInstructor = scanInstructor{ID: assigned.ID, FullName: name}
	}

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var plan models.LearningPlan
	if err := database.DB.Where(
		"student_id = ? AND scheduled_date >= ? AND scheduled_date < ? AND status = ?",
		student.ID, today, today.AddDate(0, 0, 1), "planned").
		Order("start_time ASC").First(&plan).Error; err == nil {
		out.TodayPlan = &scanPlan{StartTime: plan.StartTime, EndTime: plan.EndTime}
	}

	if hasOpen {
		var openStudent models.Student
		name := ""
		if err := database.DB.Select("name").Where("id = ?", openSession.StudentID).
			First(&openStudent).Error; err == nil {
			name = openStudent.Name
		}
		out.ActiveSession = &scanActiveSession{ID: openSession.ID, StudentName: name}
	}

	c.JSON(http.StatusOK, out)
}
