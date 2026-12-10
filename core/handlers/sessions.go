package handlers

// Training sessions CRUD (admin tooling). Migrated from the FastAPI service.
// GET is any-authenticated; writes are manager-only (gated at the route).
//
// The four ai_* columns are OWNED by the Python /analyze endpoint. This service
// never writes them: create leaves them NULL, update touches only the 12
// non-AI columns. On read they surface as a nested aiAnalysis object (or null),
// matching the Angular Session interface and the old Pydantic wire shape.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

type aiAnalysis struct {
	Strengths            []string `json:"strengths"`
	Weaknesses           []string `json:"weaknesses"`
	RecommendedNextFocus string   `json:"recommendedNextFocus"`
	UpsellRecommendation *string  `json:"upsellRecommendation"`
}

type sessionResponse struct {
	ID             uint        `json:"id"`
	StudentID      int         `json:"studentId"`
	StudentName    string      `json:"studentName"`
	InstructorID   int         `json:"instructorId"`
	InstructorName string      `json:"instructorName"`
	CourseID       int         `json:"courseId"`
	CourseName     string      `json:"courseName"`
	StartTime      string      `json:"startTime"`
	EndTime        string      `json:"endTime"`
	Status         string      `json:"status"`
	SessionNumber  int         `json:"sessionNumber"`
	TotalSessions  int         `json:"totalSessions"`
	RawNotes       *string     `json:"rawNotes"`
	AiAnalysis     *aiAnalysis `json:"aiAnalysis"`
}

// sessionInput captures a write payload. aiAnalysis is accepted only so the
// create/update response can echo it back (as the Python endpoints did); it is
// never persisted here.
type sessionInput struct {
	StudentID      int         `json:"studentId"`
	StudentName    string      `json:"studentName"`
	InstructorID   int         `json:"instructorId"`
	InstructorName string      `json:"instructorName"`
	CourseID       int         `json:"courseId"`
	CourseName     string      `json:"courseName"`
	StartTime      string      `json:"startTime"`
	EndTime        string      `json:"endTime"`
	Status         string      `json:"status"`
	SessionNumber  int         `json:"sessionNumber"`
	TotalSessions  int         `json:"totalSessions"`
	RawNotes       *string     `json:"rawNotes"`
	AiAnalysis     *aiAnalysis `json:"aiAnalysis"`
}

// parseJSONStrings unmarshals a JSON array column into a []string, always
// returning a non-nil slice (so empty serializes as [] not null), mirroring
// the Python _as_list helper.
func parseJSONStrings(v *string) []string {
	out := []string{}
	if v == nil || *v == "" {
		return out
	}
	_ = json.Unmarshal([]byte(*v), &out)
	if out == nil {
		out = []string{}
	}
	return out
}

// toSessionResponse builds the wire object, including the nested aiAnalysis
// exactly as _row_to_session did: present iff the analysis has real content;
// strengths/weaknesses always arrays; upsell passed through (null stays null).
// Note the emptiness test uses the *parsed* arrays — a stored empty array is
// the JSON string "[]", which is non-empty as a raw string, so testing the raw
// column would wrongly treat an empty analysis as present.
func toSessionResponse(s models.Session) sessionResponse {
	var analysis *aiAnalysis
	focus := ""
	if s.AINextFocus != nil {
		focus = *s.AINextFocus
	}
	strengths := parseJSONStrings(s.AIStrengths)
	weaknesses := parseJSONStrings(s.AIWeaknesses)
	// An upsell-only analysis is still real content — include it in the gate so
	// it is not silently dropped to a null aiAnalysis.
	if focus != "" || len(strengths) > 0 || len(weaknesses) > 0 || (s.AIUpsell != nil && *s.AIUpsell != "") {
		analysis = &aiAnalysis{
			Strengths:            strengths,
			Weaknesses:           weaknesses,
			RecommendedNextFocus: focus,
			UpsellRecommendation: s.AIUpsell,
		}
	}
	return sessionResponse{
		ID:             s.ID,
		StudentID:      s.StudentID,
		StudentName:    s.StudentName,
		InstructorID:   s.InstructorID,
		InstructorName: s.InstructorName,
		CourseID:       s.CourseID,
		CourseName:     s.CourseName,
		StartTime:      s.StartTime,
		EndTime:        s.EndTime,
		Status:         s.Status,
		SessionNumber:  s.SessionNumber,
		TotalSessions:  s.TotalSessions,
		RawNotes:       s.RawNotes,
		AiAnalysis:     analysis,
	}
}

// inputToResponse echoes a write payload back as the response (matching the
// Python create/update, which returned the bound object without re-reading).
func inputToResponse(id uint, in sessionInput) sessionResponse {
	return sessionResponse{
		ID:             id,
		StudentID:      in.StudentID,
		StudentName:    in.StudentName,
		InstructorID:   in.InstructorID,
		InstructorName: in.InstructorName,
		CourseID:       in.CourseID,
		CourseName:     in.CourseName,
		StartTime:      in.StartTime,
		EndTime:        in.EndTime,
		Status:         in.Status,
		SessionNumber:  in.SessionNumber,
		TotalSessions:  in.TotalSessions,
		RawNotes:       in.RawNotes,
		AiAnalysis:     in.AiAnalysis,
	}
}

// applyDefaults mirrors the Pydantic field defaults for omitted values.
func (in *sessionInput) applyDefaults() {
	if in.Status == "" {
		in.Status = "scheduled"
	}
	if in.SessionNumber == 0 {
		in.SessionNumber = 1
	}
	if in.TotalSessions == 0 {
		in.TotalSessions = 10
	}
}

// sessionStatuses are the three the dashboard offers; the AI service sets
// "completed".
var sessionStatuses = map[string]bool{"scheduled": true, "completed": true, "cancelled": true}

// sessionTimeLayouts are the forms the dashboard and older clients send.
var sessionTimeLayouts = []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"}

func parseSessionTime(s string) (time.Time, bool) {
	for _, layout := range sessionTimeLayouts {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// validateSessionInput checks a write after defaults are applied. Every
// column is written on update, so a body missing its times used to blank
// them (and fail on Postgres as a bare 500), and an unknown status was
// stored and shown in no group on the sessions screen.
func validateSessionInput(in sessionInput) string {
	start, okStart := parseSessionTime(in.StartTime)
	end, okEnd := parseSessionTime(in.EndTime)
	switch {
	case !okStart || !okEnd:
		return "Isi tanggal dan jam untuk waktu mulai dan waktu selesai."
	case !end.After(start):
		return "Waktu selesai harus setelah waktu mulai"
	case !sessionStatuses[in.Status]:
		return "Status sesi tidak dikenal. Pilih status yang tersedia."
	case in.SessionNumber < 1 || in.TotalSessions < 1:
		return "Nomor sesi dan jumlah sesi minimal 1"
	}
	for _, name := range []string{in.StudentName, in.InstructorName} {
		if utf8.RuneCountInString(name) > 128 {
			return "Nama terlalu panjang (maksimal 128 karakter)"
		}
	}
	if utf8.RuneCountInString(in.CourseName) > maxCourseNameRunes {
		return fmt.Sprintf("Nama kursus terlalu panjang (maksimal %d karakter)", maxCourseNameRunes)
	}
	return ""
}

var sessionWriteColumns = []string{
	"student_id", "student_name", "instructor_id", "instructor_name",
	"course_id", "course_name", "start_time", "end_time", "status",
	"session_number", "total_sessions", "raw_notes",
}

func ListSessions(c *gin.Context) {
	var rows []models.Session
	if err := database.DB.Model(&models.Session{}).
		Select("id, student_id, student_name, instructor_id, instructor_name, course_id, course_name, " +
			"to_char(start_time, 'YYYY-MM-DD\"T\"HH24:MI:SS') AS start_time, " +
			"to_char(end_time, 'YYYY-MM-DD\"T\"HH24:MI:SS') AS end_time, " +
			"status, session_number, total_sessions, raw_notes, " +
			"ai_strengths, ai_weaknesses, ai_recommended_next_focus, ai_upsell_recommendation").
		Order("sessions.start_time").
		Find(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Daftar sesi tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	out := make([]sessionResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, toSessionResponse(r))
	}
	c.JSON(http.StatusOK, out)
}

func CreateSession(c *gin.Context) {
	var in sessionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	in.applyDefaults()
	if msg := validateSessionInput(in); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	row := models.Session{
		StudentID:      in.StudentID,
		StudentName:    in.StudentName,
		InstructorID:   in.InstructorID,
		InstructorName: in.InstructorName,
		CourseID:       in.CourseID,
		CourseName:     in.CourseName,
		StartTime:      in.StartTime,
		EndTime:        in.EndTime,
		Status:         in.Status,
		SessionNumber:  in.SessionNumber,
		TotalSessions:  in.TotalSessions,
		RawNotes:       in.RawNotes,
	}
	// Insert only the non-AI columns; ai_* default to NULL.
	if err := database.DB.Select(sessionWriteColumns).Create(&row).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sesi belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, inputToResponse(row.ID, in))
}

func UpdateSession(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var in sessionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	in.applyDefaults()
	var count int64
	database.DB.Model(&models.Session{}).Where("id = ?", id).Count(&count)
	if count == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if msg := validateSessionInput(in); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	// Update only the non-AI columns — the ai_* columns are owned by the
	// Python /analyze endpoint and must be preserved.
	updates := map[string]interface{}{
		"student_id":      in.StudentID,
		"student_name":    in.StudentName,
		"instructor_id":   in.InstructorID,
		"instructor_name": in.InstructorName,
		"course_id":       in.CourseID,
		"course_name":     in.CourseName,
		"start_time":      in.StartTime,
		"end_time":        in.EndTime,
		"status":          in.Status,
		"session_number":  in.SessionNumber,
		"total_sessions":  in.TotalSessions,
	}
	// raw_notes only when the body carries it. /analyze writes the
	// instructor's notes, and an edit of the time or status from the
	// dashboard (which never sends them) used to null them out.
	if in.RawNotes != nil {
		updates["raw_notes"] = in.RawNotes
	}
	if err := database.DB.Model(&models.Session{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan sesi belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, inputToResponse(id, in))
}

func DeleteSession(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	res := database.DB.Delete(&models.Session{}, id)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sesi belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	c.Status(http.StatusNoContent)
}
