package handlers

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AdjustQuotaInput struct {
	// Pointer so an explicit 0 is accepted: on a plain float64 the `required`
	// rule rejects the zero value, making it impossible to zero out a quota.
	RemainingQuotaHours *float64 `json:"remaining_quota_hours" binding:"required,gte=0"`
}

type UpdateLearningPlanInput struct {
	ScheduledDate string `json:"scheduled_date"`
	StartTime     string `json:"start_time"`
	EndTime       string `json:"end_time"`
	Status        string `json:"status"`
}

type StartStudentSessionInput struct {
	// Exactly one of StudentID / QRCode identifies the student; validated in
	// the handler, not by binding tags, so the error can say which is missing.
	StudentID uint   `json:"student_id"`
	QRCode    string `json:"qr_code"`
	// No `required` on the coordinates: the validator rejects a literal 0 on a
	// float64, so a phone with location denied could never start a session at
	// all. 0/0 means "no GPS", matching ClockIn.
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	// ConfirmSubstitute must be true to open a session for a student assigned
	// to another instructor, so the warning cannot be bypassed — including via
	// the student_id picker path.
	ConfirmSubstitute bool `json:"confirm_substitute"`
}

// errSessionAlreadyClosed marks a session another request closed first, so the
// handler answers 409 rather than a generic 500.
var errSessionAlreadyClosed = errors.New("sesi sudah diselesaikan")

type EndStudentSessionInput struct {
	SessionID          *uint      `json:"session_id"`
	StudentID          *uint      `json:"student_id"`
	Notes              string     `json:"notes"`
	CustomCheckInTime  *time.Time `json:"custom_check_in_time"`
	CustomCheckOutTime *time.Time `json:"custom_check_out_time"`
}

// ==================== STUDENT READ ====================

func GetStudents(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)
	activeFilter := c.DefaultQuery("active", "all")

	query := database.DB.Where("instructor_id = ?", instructorID)

	if activeFilter == "true" {
		query = query.Where("is_active = ?", true)
	} else if activeFilter == "false" {
		query = query.Where("is_active = ?", false)
	}

	var students []models.Student
	if err := query.Order("created_at DESC").Find(&students).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data murid tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": students})
}

// ==================== STUDENT SESSIONS ====================

func GetStudentSessions(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)
	studentID := c.Param("id")

	// Verify student belongs to this instructor
	var student models.Student
	if err := database.DB.Where("id = ? AND instructor_id = ?", studentID, instructorID).First(&student).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var sessions []models.StudentSession
	if err := database.DB.
		Preload("Student").
		Where("student_id = ? AND instructor_id = ?", studentID, instructorID).
		Order("check_in_time DESC").
		Find(&sessions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Riwayat sesi tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	// Compute summary
	var totalSessions int
	var totalHours float64
	for _, s := range sessions {
		if s.CheckOutTime != nil {
			totalSessions++
			totalHours += s.DeductedHours
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"data":           sessions,
		"student":        student,
		"total_sessions": totalSessions,
		"total_hours":    roundTo2(totalHours),
	})
}

func StartStudentSession(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)

	var input StartStudentSessionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	// Exactly one identifier. The picker path (student_id) is kept so the
	// scanner is never the only way in — cameras fail.
	var student models.Student
	switch {
	case input.QRCode != "" && input.StudentID != 0:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih murid dengan memindai QR atau dari daftar, salah satu saja."})
		return
	case input.QRCode != "":
		code := utils.NormalizeQRCode(input.QRCode)
		if err := database.DB.Where("qr_code = ?", code).First(&student).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Kode QR murid tidak dikenali. Pindai lagi, atau pilih murid dari daftar."})
			return
		}
	case input.StudentID != 0:
		if err := database.DB.Where("id = ?", input.StudentID).First(&student).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
			return
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pindai QR murid atau pilih murid dari daftar."})
		return
	}

	// Everything from here to the insert is decided on the student as read
	// under their row lock (withStudentLock). The open-session check was a
	// plain read before the insert, and the only unique index is per
	// instructor: a substitute scanning a student while the student opened
	// the lesson from their own page both found nothing open, both inserted,
	// and the lesson was later deducted twice. The fresh read also means a
	// reassignment or an archive made since the scan is not ignored.
	var session models.StudentSession
	var adopt *models.StudentSession
	err := withStudentLock(student.ID, func(tx *gorm.DB, fresh models.Student) error {
		student = fresh

		// Cross-instructor starts are allowed — a substitute must be able to
		// teach — but only with explicit confirmation, so the warning the UI
		// shows cannot be bypassed. This covers the picker path too:
		// student_id must not become a way around the confirmation.
		if fresh.InstructorID != instructorID && !input.ConfirmSubstitute {
			c.JSON(http.StatusConflict, gin.H{
				"error":                  "Murid ini terdaftar pada instruktur lain.",
				"requires_confirmation":  true,
				"assigned_instructor_id": fresh.InstructorID,
			})
			return errBookingRefused
		}

		if !fresh.IsActive {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Murid ini sudah nonaktif, jadi sesi baru tidak bisa dibuka. Minta manajer mengaktifkannya lagi."})
			return errBookingRefused
		}

		if fresh.RemainingQuotaHours <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Kuota murid ini sudah habis, jadi sesi baru tidak bisa dibuka. Minta manajer menambah kuotanya."})
			return errBookingRefused
		}

		// A friendly pre-check for the common case. It is NOT the guarantee:
		// two rapid requests from one instructor both counted zero and both
		// inserted, leaving an orphaned open session. The
		// uniq_open_session_per_instructor index is the authority; the
		// duplicate-key path below is what actually enforces it.
		var activeCount int64
		if err := tx.Model(&models.StudentSession{}).
			Where("instructor_id = ? AND check_out_time IS NULL", instructorID).
			Count(&activeCount).Error; err != nil {
			return err
		}
		if activeCount > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Anda masih punya sesi yang sedang berjalan. Selesaikan sesi itu dulu."})
			return errBookingRefused
		}

		// The student may already be in a lesson. A student-opened session is
		// taken over instead — the same adoption EndStudentSession's claim
		// path makes — and any other open session refuses the start. The
		// adoption runs after the lock is released: it is a conditional
		// update of its own.
		var studentOpen models.StudentSession
		if err := tx.Where("student_id = ? AND check_out_time IS NULL", fresh.ID).
			Order("check_in_time DESC").Limit(1).Find(&studentOpen).Error; err != nil {
			return err
		}
		if studentOpen.ID != 0 {
			adopt = &studentOpen
			return nil
		}

		// Meeting number is assigned here and persisted, so what the student
		// sees as "Pertemuan ke-N" never renumbers when an old session is
		// later corrected. Counted over closed sessions only — an open one is
		// this one.
		var closedCount int64
		if err := tx.Model(&models.StudentSession{}).
			Where("student_id = ? AND check_out_time IS NOT NULL", fresh.ID).
			Count(&closedCount).Error; err != nil {
			return err
		}
		meeting := NextMeetingNumber(int(closedCount))

		session = models.StudentSession{
			StudentID:            fresh.ID,
			InstructorID:         instructorID,
			AssignedInstructorID: &fresh.InstructorID,
			CheckInTime:          time.Now(),
			Latitude:             input.Latitude,
			Longitude:            input.Longitude,
			MeetingNumber:        meeting,
			Source:               "instructor",
		}
		// Copies what the plan (or the curriculum position) says is being
		// taught, so the session records the material the student already
		// pre-read.
		applyPlannedMaterial(tx, &session, fresh, meeting)
		return tx.Create(&session).Error
	})
	if errors.Is(err, errBookingRefused) {
		return
	}
	if err != nil {
		// The unique index rejected a concurrent second open session. Report
		// the same message as the pre-check so the two paths agree.
		if isDuplicateKey(err, "uniq_open_session_per_instructor") {
			c.JSON(http.StatusConflict, gin.H{"error": "Anda masih punya sesi yang sedang berjalan. Selesaikan sesi itu dulu."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sesi belum dimulai. Coba lagi sebentar lagi."})
		return
	}
	if adopt != nil {
		adoptStudentOpenedSession(c, instructorID, *adopt)
		return
	}

	// Not scoped by instructor_id: a substitute's session must still complete
	// the plan, which is filed against the assigned instructor.
	completeTodaysLesson(student.ID)

	database.DB.Preload("Student").First(&session, session.ID)
	// Best-effort: the lesson is open whether or not WhatsApp is reachable.
	NotifySessionOpened(student, session)
	c.JSON(http.StatusCreated, gin.H{"message": "Sesi murid sudah dimulai.", "data": session})
}

// adoptStudentOpenedSession answers a start for a student who already has an
// open session. One the student opened from their page is handed to the
// calling instructor, who then closes it as their own; one an instructor
// opened is refused, since a colleague's own lesson is not theirs to take.
func adoptStudentOpenedSession(c *gin.Context, instructorID uint, open models.StudentSession) {
	busy := "Murid ini sedang dalam sesi bersama instruktur lain. Tunggu sampai sesi itu selesai, lalu coba lagi."
	if open.Source != "student" {
		c.JSON(http.StatusConflict, gin.H{"error": busy})
		return
	}
	res := database.DB.Model(&models.StudentSession{}).
		Where("id = ? AND check_out_time IS NULL AND source = ?", open.ID, "student").
		Update("instructor_id", instructorID)
	if res.Error != nil {
		if isDuplicateKey(res.Error, "uniq_open_session_per_instructor") {
			c.JSON(http.StatusConflict, gin.H{"error": "Anda masih punya sesi yang sedang berjalan. Selesaikan sesi itu dulu."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sesi belum dimulai. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		// Closed or taken over between the read and this update.
		c.JSON(http.StatusConflict, gin.H{"error": busy})
		return
	}
	var session models.StudentSession
	database.DB.Preload("Student").First(&session, open.ID)
	c.JSON(http.StatusOK, gin.H{"message": "Anda melanjutkan sesi yang dibuka murid.", "data": session})
}

// completeTodaysLesson marks the student's earliest planned lesson today as
// taught: the one applyPlannedMaterial took the material from. It used to
// complete every planned lesson of the day, so a student booked morning and
// afternoon lost the afternoon one, its reminder and its reservation, the
// moment the morning lesson started.
func completeTodaysLesson(studentID uint) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var plan models.LearningPlan
	if err := database.DB.Select("id").
		Where("student_id = ? AND scheduled_date >= ? AND scheduled_date < ? AND status = ?",
			studentID, today, today.AddDate(0, 0, 1), "planned").
		Order("start_time ASC").Limit(1).Find(&plan).Error; err != nil || plan.ID == 0 {
		return
	}
	database.DB.Model(&models.LearningPlan{}).
		Where("id = ? AND status = ?", plan.ID, "planned").
		Update("status", "completed")
}

func EndStudentSession(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)

	var input EndStudentSessionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var session models.StudentSession
	sessionQuery := database.DB.Where("instructor_id = ? AND check_out_time IS NULL", instructorID)
	if input.SessionID != nil {
		sessionQuery = sessionQuery.Where("id = ?", *input.SessionID)
	}
	if input.StudentID != nil {
		sessionQuery = sessionQuery.Where("student_id = ?", *input.StudentID)
	}
	err := sessionQuery.Order("check_in_time DESC").First(&session).Error

	// Claim path. A student-opened session is filed against their ASSIGNED
	// instructor, so a substitute who actually turns up owns no session and
	// could never close it — the lesson would hang open and the quota never
	// deduct. Let them adopt it, which is exactly the exception
	// confirm_substitute already covers on the start path.
	// Restricted to source='student': an instructor still cannot reach into a
	// colleague's own open session.
	// A claim REQUIRES an explicit target. Without one the filter below would be
	// just "any open student-opened session", and First() would hand this
	// instructor the newest one belonging to anybody — closing a stranger's
	// lesson, deducting that student's quota and writing these notes onto it.
	// The frontend posts only {notes} when it has no active session, so that
	// was reachable by tapping "Selesai" on an empty screen.
	claimed := false
	if err != nil && (input.SessionID != nil || input.StudentID != nil) {
		var orphan models.StudentSession
		claimQuery := database.DB.Where("check_out_time IS NULL AND source = ?", "student")
		if input.SessionID != nil {
			claimQuery = claimQuery.Where("id = ?", *input.SessionID)
		}
		if input.StudentID != nil {
			claimQuery = claimQuery.Where("student_id = ?", *input.StudentID)
		}
		if claimQuery.Order("check_in_time DESC").First(&orphan).Error == nil {
			session, err, claimed = orphan, nil, true
		}
	}
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Tidak ada sesi yang sedang berjalan. Muat ulang halaman."})
		return
	}

	checkOut := time.Now()
	if input.CustomCheckOutTime != nil {
		checkOut = *input.CustomCheckOutTime
	}
	checkIn := session.CheckInTime
	if input.CustomCheckInTime != nil {
		checkIn = *input.CustomCheckInTime
	}

	// Existence check for a clean 404 before any write; the authoritative
	// remaining-quota read happens under a row lock inside the transaction below.
	// Not scoped by instructor_id — with substitutes the student is not
	// necessarily assigned to the caller, and the session row above is already
	// scoped to them.
	var student models.Student
	if err := database.DB.Where("id = ?", session.StudentID).First(&student).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Only validate when the instructor supplied a custom time. A server-clocked
	// session that happens to exceed 12h (a forgotten check-out) must still be
	// closable — it is capped by quota below, not rejected.
	if input.CustomCheckInTime != nil || input.CustomCheckOutTime != nil {
		if err := ValidateSessionTimes(checkIn, checkOut, time.Now()); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	// Resolved outside the transaction on purpose: it reads two other tables,
	// and holding a row lock while doing so buys nothing — the unit is fixed
	// for as long as anyone is enrolled (UpdateCourseCategory refuses to change
	// it while a category has active students), so it cannot shift underneath
	// this handler.
	unit := QuotaUnitFor(student)

	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		// Lock the student row inside the transaction and recompute the deduction
		// from the locked remaining quota. Two concurrent session-ends for the
		// same student are possible — a substitute can hold a parallel open
		// session, the unique index being per-instructor — and reading the quota
		// outside the transaction (as before) let the later write clobber the
		// other's deduction. SELECT ... FOR UPDATE serialises them.
		var locked models.Student
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", session.StudentID).First(&locked).Error; err != nil {
			return err
		}
		deducted := DeductionFor(unit, checkIn, checkOut, locked.RemainingQuotaHours)

		// Conditional on the session still being open, because the read that
		// found it happened OUTSIDE this transaction. A double-submitted
		// request — the instructor tapping "Selesai" twice on a slow
		// connection — arrives here with the same session, and an
		// unconditional Save would deduct the quota a second time for one
		// lesson. RowsAffected == 0 means another request closed it first.
		// Column-scoped so only the fields this handler owns are written.
		sessionUpdates := map[string]interface{}{
			"check_out_time": checkOut,
			"deducted_hours": deducted,
			"notes":          input.Notes,
		}
		if input.CustomCheckInTime != nil {
			sessionUpdates["check_in_time"] = checkIn
		}
		// Record who actually taught it. assigned_instructor_id is untouched,
		// so the substitution stays visible rather than being rewritten away.
		if claimed {
			sessionUpdates["instructor_id"] = instructorID
		}
		res := tx.Model(&models.StudentSession{}).
			Where("id = ? AND check_out_time IS NULL", session.ID).
			Updates(sessionUpdates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errSessionAlreadyClosed
		}

		remaining := roundTo2(locked.RemainingQuotaHours - deducted)
		if remaining < 0 {
			remaining = 0
		}
		// Column-scoped update (not a full-row Save) so only the two fields this
		// handler owns are written, and a concurrent change to another column is
		// not overwritten by a stale snapshot.
		updates := map[string]interface{}{"remaining_quota_hours": remaining}
		if remaining <= 0 {
			updates["is_active"] = false // auto-archive when quota is depleted
		}
		return tx.Model(&models.Student{}).Where("id = ?", locked.ID).Updates(updates).Error
	}); err != nil {
		// A lost double-submit is not a server fault: the session really is
		// closed, and the first request already reported the deduction.
		if errors.Is(err, errSessionAlreadyClosed) {
			c.JSON(http.StatusConflict, gin.H{"error": "Sesi ini sudah selesai."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sesi belum bisa diselesaikan. Coba lagi sebentar lagi."})
		return
	}

	database.DB.Preload("Student").First(&session, session.ID)
	// Re-read the student so {sisa_kuota} is the balance AFTER the deduction —
	// the number they actually have left, not what they had before the lesson.
	var settled models.Student
	if database.DB.First(&settled, session.StudentID).Error == nil {
		NotifySessionClosed(settled, session)
	}
	c.JSON(http.StatusOK, gin.H{"message": "Sesi murid sudah selesai.", "data": session})
}

func GetActiveStudentSession(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)

	var session models.StudentSession
	err := database.DB.
		Preload("Student").
		Where("instructor_id = ? AND check_out_time IS NULL", instructorID).
		Order("check_in_time DESC").
		First(&session).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusOK, gin.H{"data": nil})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sesi yang sedang berjalan tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	activeHours := roundTo2(time.Since(session.CheckInTime).Hours())
	c.JSON(http.StatusOK, gin.H{"data": session, "active_hours": activeHours})
}

// ==================== LEARNING PLANS ====================

// calendarPeriod is the default window of the lesson calendars, from local
// midnight with the end exclusive: the week from Monday ("week" — a Sunday
// ends its week rather than starting the next) or otherwise the calendar
// month. Shared by the instructor's and the manager's calendar.
func calendarPeriod(period string, now time.Time) (time.Time, time.Time) {
	if period == "week" {
		weekdayOffset := int(now.Weekday())
		if weekdayOffset == 0 {
			weekdayOffset = 7
		}
		start := time.Date(now.Year(), now.Month(), now.Day()-weekdayOffset+1, 0, 0, 0, 0, now.Location())
		return start, start.AddDate(0, 0, 7)
	}
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return start, start.AddDate(0, 1, 0)
}

func GetLearningPlans(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)
	startDate, endDate := calendarPeriod(c.DefaultQuery("period", "month"), time.Now())

	if q := c.Query("start_date"); q != "" {
		if parsed, err := parseLessonDate(q); err == nil {
			startDate = parsed
		}
	}
	if q := c.Query("end_date"); q != "" {
		if parsed, err := parseLessonDate(q); err == nil {
			endDate = parsed.Add(24 * time.Hour)
		}
	}

	var plans []models.LearningPlan
	if err := database.DB.
		Preload("Student").
		Where("instructor_id = ? AND scheduled_date >= ? AND scheduled_date < ?", instructorID, startDate, endDate).
		Order("scheduled_date ASC").
		Order("start_time ASC").
		Find(&plans).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Jadwal belajar tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": plans})
}

type InstructorUpdatePlanInput struct {
	// Status is no longer required: the instructor may now update a plan to set
	// its material without cancelling it.
	Status string `json:"status"`
	// What will be taught. Set here, BEFORE the lesson, so the student can
	// pre-read it — that is the whole point of hanging material on the plan.
	// MaterialNote covers courses with no curriculum.
	MaterialID   *uint   `json:"material_id"`
	MaterialNote *string `json:"material_note"`
}

func UpdateLearningPlan(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)
	planID := c.Param("id")

	var plan models.LearningPlan
	if err := database.DB.Where("id = ? AND instructor_id = ?", planID, instructorID).First(&plan).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Jadwal tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var input InstructorUpdatePlanInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	// Status is still restricted to 'cancelled' — 'completed' is set only by
	// opening a session, so an instructor cannot mark a lesson taught without
	// one. Omitting status now means "material only".
	// Only the columns this request changes. A full-row Save from the read
	// above wrote back the date, times, instructor and reminder flag as they
	// were then, undoing a manager's reschedule or a reassignment that moved
	// this lesson to another instructor in the meantime.
	updates := map[string]interface{}{}
	if input.Status != "" {
		if input.Status != "cancelled" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Instruktur hanya bisa membatalkan jadwal. Jadwal tercatat selesai otomatis saat sesinya dibuka."})
			return
		}
		// A lesson already taught stays taught: cancelling it would erase
		// from the calendar a lesson the student was charged for.
		if plan.Status != "planned" {
			c.JSON(http.StatusConflict, gin.H{"error": "Jadwal ini sudah selesai atau sudah dibatalkan, jadi tidak bisa dibatalkan lagi."})
			return
		}
		updates["status"] = input.Status
	}
	// The material must be one of the student's own course's active
	// materials. Any id used to be stored: another course's material (whose
	// title then went into the student's reminder and onto the session the
	// lesson opens), or one that does not exist. 0 clears it.
	if input.MaterialID != nil {
		if *input.MaterialID == 0 {
			updates["material_id"] = nil
		} else {
			var student models.Student
			database.DB.Select("id, course_id").Where("id = ?", plan.StudentID).Limit(1).Find(&student)
			inCurriculum := false
			for _, m := range studentCurriculum(student) {
				if m.ID == *input.MaterialID {
					inCurriculum = true
					break
				}
			}
			if !inCurriculum {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Materi ini bukan bagian dari kursus murid ini. Pilih materi lain."})
				return
			}
			updates["material_id"] = *input.MaterialID
		}
	}
	// material_note is varchar(500): longer failed on Postgres as a bare 500.
	if input.MaterialNote != nil {
		note := strings.TrimSpace(*input.MaterialNote)
		if utf8.RuneCountInString(note) > 500 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Catatan materi paling banyak 500 karakter."})
			return
		}
		updates["material_note"] = note
	}
	if len(updates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Belum ada perubahan untuk disimpan."})
		return
	}

	// Still this instructor's, and for a cancel still planned, at the moment
	// of writing.
	q := database.DB.Model(&models.LearningPlan{}).Where("id = ? AND instructor_id = ?", plan.ID, instructorID)
	if _, cancelling := updates["status"]; cancelling {
		q = q.Where("status = ?", "planned")
	}
	res := q.Updates(updates)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan jadwal belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Jadwal ini baru saja berubah. Muat ulang halaman, lalu coba lagi."})
		return
	}

	database.DB.Preload("Student").First(&plan, plan.ID)
	c.JSON(http.StatusOK, gin.H{"message": "Jadwal sudah diperbarui.", "data": plan})
}

// ==================== QUOTA PRESETS ====================

func GetQuotaPresets(c *gin.Context) {
	var setting models.SystemSettings
	if err := database.DB.Where("setting_key = ?", models.SettingQuotaPresetOptions).First(&setting).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"presets": []string{"8", "10"}})
		return
	}

	presets := strings.Split(setting.SettingValue, ",")
	for i := range presets {
		presets[i] = strings.TrimSpace(presets[i])
	}

	c.JSON(http.StatusOK, gin.H{"presets": presets})
}

// ==================== HELPERS ====================

func roundTo2(value float64) float64 {
	return math.Round(value*100) / 100
}

// normalizeWhatsApp converts a phone number to WAHA's expected international
// form (62...). It strips to digits first, which also handles punctuation like
// "(0812) 3456-7890", then removes an international dialling prefix BEFORE the
// local-zero rule — "0062..." is +62..., and reading its leading zero as a
// local prefix used to produce "620062...", silently breaking delivery.
func normalizeWhatsApp(phone string) string {
	var digits strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()

	d = strings.TrimPrefix(d, "00")

	switch {
	case strings.HasPrefix(d, "62"):
		// already country-coded
	case strings.HasPrefix(d, "0"):
		d = "62" + d[1:]
	default:
		d = "62" + d
	}
	// "+62 0812…" — the country code AND the trunk zero, a common way to
	// write an Indonesian number. No number continues 62 with 0, so the zero
	// is always the trunk prefix and must go, or the chat id is undeliverable.
	if strings.HasPrefix(d, "620") {
		d = "62" + d[3:]
	}
	return d
}
