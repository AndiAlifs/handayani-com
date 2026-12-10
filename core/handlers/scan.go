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

// scanMaterial is what this meeting will teach, shown BEFORE the session opens
// (release note 4: "materi sebelum mulai sesi, bukan setelah selesai").
// Title is empty for a personalized course, where Note carries the plan instead.
type scanMaterial struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Note        string `json:"note"`
}

type scanResponse struct {
	Student            scanStudent        `json:"student"`
	AssignedInstructor scanInstructor     `json:"assigned_instructor"`
	IsSubstitute       bool               `json:"is_substitute"`
	TodayPlan          *scanPlan          `json:"today_plan"`
	Blockers           []string           `json:"blockers"`
	ActiveSession      *scanActiveSession `json:"active_session"`
	// MeetingNumber is which meeting starting now would be, so the instructor
	// and the student's page agree before anything is recorded.
	MeetingNumber int           `json:"meeting_number"`
	Material      *scanMaterial `json:"material"`
}

func ResolveScan(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)
	code := utils.NormalizeQRCode(c.Param("code"))

	var student models.Student
	// Looked up regardless of assignment: a substitute covering illness must
	// not be blocked at the roadside. The substitute flag below is how the
	// exception stays reviewable.
	if err := database.DB.Where("qr_code = ?", code).First(&student).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kode murid tidak ditemukan. Pindai ulang QR-nya atau pilih murid dari daftar."})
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

	// Which meeting this would be, matching what the student's page shows.
	var closedCount int64
	database.DB.Model(&models.StudentSession{}).
		Where("student_id = ? AND check_out_time IS NOT NULL", student.ID).
		Count(&closedCount)
	out.MeetingNumber = NextMeetingNumber(int(closedCount))

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var plan models.LearningPlan
	var planNote string
	var planMaterialID *uint
	if err := database.DB.Where(
		"student_id = ? AND scheduled_date >= ? AND scheduled_date < ? AND status = ?",
		student.ID, today, today.AddDate(0, 0, 1), "planned").
		Order("start_time ASC").First(&plan).Error; err == nil {
		out.TodayPlan = &scanPlan{StartTime: plan.StartTime, EndTime: plan.EndTime}
		planNote, planMaterialID = plan.MaterialNote, plan.MaterialID
	}

	// Resolve the same way StartStudentSession will: the plan's explicit choice
	// wins, otherwise the curriculum position, otherwise the free-text note.
	// Showing it here is the point — the instructor sees the topic before
	// opening the session, not after closing it.
	curriculum := studentCurriculum(student)
	var chosen *models.CourseMaterial
	if planMaterialID != nil {
		for i := range curriculum {
			if curriculum[i].ID == *planMaterialID {
				chosen = &curriculum[i]
				break
			}
		}
	}
	if chosen == nil {
		chosen = SelectMaterialForMeeting(curriculum, out.MeetingNumber)
	}
	if chosen != nil {
		out.Material = &scanMaterial{Title: chosen.Title, Description: chosen.Description, Note: planNote}
	} else if planNote != "" {
		out.Material = &scanMaterial{Note: planNote}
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
