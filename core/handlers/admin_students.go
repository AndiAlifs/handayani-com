package handlers

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ==================== INPUT STRUCTS ====================

type AdminCreateStudentInput struct {
	Name            string  `json:"name" binding:"required"`
	InstructorID    uint    `json:"instructor_id" binding:"required"`
	TotalQuotaHours float64 `json:"total_quota_hours" binding:"required,gt=0"`
	WhatsApp        string  `json:"whatsapp" binding:"required"`
	Gender          string  `json:"gender" binding:"required"`
	MeetingPoint    string  `json:"meeting_point"`
	// Optional: resolves which curriculum and pre-read files apply. A student
	// with no course simply gets neither.
	CourseID *uint `json:"course_id"`

	InitialScheduleDate string `json:"initial_schedule_date"`
	InitialStartTime    string `json:"initial_start_time"`
	InitialEndTime      string `json:"initial_end_time"`
}

type AdminUpdateStudentInput struct {
	Name         string  `json:"name"`
	WhatsApp     string  `json:"whatsapp"`
	Gender       string  `json:"gender"`
	// A pointer so that "not sent" is not read as "clear it": a screen that
	// edits only the name used to wipe the student's pick-up point.
	MeetingPoint *string `json:"meeting_point"`
	InstructorID uint    `json:"instructor_id"`
	CourseID     *uint   `json:"course_id"`
}

type AdminReassignStudentInput struct {
	InstructorID uint `json:"instructor_id" binding:"required"`
}

type AdminCreateLearningPlanInput struct {
	StudentID     uint   `json:"student_id" binding:"required"`
	ScheduledDate string `json:"scheduled_date" binding:"required"`
	StartTime     string `json:"start_time" binding:"required"`
	EndTime       string `json:"end_time" binding:"required"`
	Status        string `json:"status"`
}

type AdminBulkCreateLearningPlanInput struct {
	StudentID  uint   `json:"student_id" binding:"required"`
	DaysOfWeek []int  `json:"days_of_week" binding:"required,min=1"`
	StartTime  string `json:"start_time" binding:"required"`
	EndTime    string `json:"end_time" binding:"required"`
	FromDate   string `json:"from_date" binding:"required"`
	ToDate     string `json:"to_date" binding:"required"`
	Force      bool   `json:"force"`
}

// ==================== STUDENT HANDLERS ====================

func AdminCreateStudent(c *gin.Context) {
	var input AdminCreateStudentInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	if input.Gender != "male" && input.Gender != "female" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih jenis kelamin: laki-laki atau perempuan."})
		return
	}

	start, end := input.InitialStartTime, input.InitialEndTime
	// The first lesson is all three fields or none. A date without its times
	// (or times without a date) used to be ignored, creating the student with
	// no lesson while the caller believed one was booked.
	if given := boolCount(input.InitialScheduleDate != "", start != "", end != ""); given != 0 && given != 3 {
		c.JSON(http.StatusBadRequest, gin.H{"error": initialLessonIncompleteText})
		return
	}

	phone, ok := studentPhone(input.WhatsApp)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": studentPhoneInvalidText})
		return
	}
	// 0 is "no course", the same as on update; stored as NULL.
	if input.CourseID != nil && *input.CourseID == 0 {
		input.CourseID = nil
	}
	if input.CourseID != nil && !respondIfCourseMissing(c, *input.CourseID) {
		return
	}

	var instructor models.User
	if err := database.DB.Where("id = ? AND role = ?", input.InstructorID, "instructor").First(&instructor).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Instruktur tidak ditemukan. Muat ulang halaman, lalu pilih instruktur lagi."})
		return
	}

	student := models.Student{
		Name:                input.Name,
		InstructorID:        input.InstructorID,
		TotalQuotaHours:     roundTo2(input.TotalQuotaHours),
		RemainingQuotaHours: roundTo2(input.TotalQuotaHours),
		WhatsApp:            phone,
		Gender:              input.Gender,
		MeetingPoint:        input.MeetingPoint,
		CourseID:            input.CourseID,
		IsActive:            true,
	}

	// The optional first lesson gets the checks every other booking path
	// applies — the times, an end after the start, a cost within the quota —
	// before anything is written. A date that does not parse is an error now,
	// not a lesson silently dropped.
	var initialDate *time.Time
	if input.InitialScheduleDate != "" {
		d, err := parseLessonDate(input.InitialScheduleDate)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal jadwal pertama tidak terbaca. Pilih tanggalnya lagi."})
			return
		}
		if _, err := time.Parse("15:04", start); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jam mulai jadwal pertama tidak terbaca. Pilih jamnya lagi."})
			return
		}
		if _, err := time.Parse("15:04", end); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jam selesai jadwal pertama tidak terbaca. Pilih jamnya lagi."})
			return
		}
		if planDurationHours(start, end) <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jam selesai jadwal pertama harus setelah jam mulainya."})
			return
		}
		// A new student has their whole quota free, in their course's unit.
		if cost := PlanCommitmentFor(QuotaUnitFor(student), start, end); cost > student.TotalQuotaHours+1e-9 {
			c.JSON(http.StatusConflict, gin.H{
				"error":           "Kuota murid tidak cukup untuk jadwal pertama ini. Perpendek jadwalnya atau tambah kuota murid.",
				"available_hours": student.TotalQuotaHours,
				"requested_hours": cost,
			})
			return
		}
		initialDate = &d
	}

	if err := AssignStudentTokens(&student); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Murid belum tersimpan karena kode QR-nya tidak bisa dibuat. Coba lagi sebentar lagi."})
		return
	}

	// The student and their first lesson are written together under the
	// instructor's lock, after the clash check: a booking made meanwhile
	// cannot take the slot, and a clash refuses the whole request instead of
	// leaving a student without the lesson the manager asked for.
	if err := withInstructorLock(input.InstructorID, func(tx *gorm.DB) error {
		if initialDate != nil && respondIfLessonClash(c, tx, 0, input.InstructorID, *initialDate, start, end, 0) {
			return errBookingRefused
		}
		if err := tx.Create(&student).Error; err != nil {
			return err
		}
		if initialDate == nil {
			return nil
		}
		return tx.Create(&models.LearningPlan{
			InstructorID:  input.InstructorID,
			StudentID:     student.ID,
			ScheduledDate: *initialDate,
			StartTime:     start,
			EndTime:       end,
			Status:        "planned",
		}).Error
	}); err != nil {
		respondBookingFailure(c, err, "Murid belum tersimpan. Coba lagi sebentar lagi.")
		return
	}

	// Welcome + link in ONE message, after the commit. Non-fatal by design:
	// the student row is the source of truth and the link is re-sendable via
	// /students/:id/resend-link, so a WhatsApp hiccup must not fail signup.
	if err := SendStudentWelcome(student); err != nil {
		log.Printf("create student: WhatsApp welcome send failed for student %d: %v", student.ID, err)
	}

	database.DB.Preload("Instructor").First(&student, student.ID)
	c.JSON(http.StatusCreated, gin.H{"message": "Murid sudah ditambahkan.", "data": student})
}

func AdminGetStudents(c *gin.Context) {
	instructorFilter := c.Query("instructor_id")
	isActiveFilter := c.Query("is_active")
	search := c.Query("q")

	query := database.DB.Preload("Instructor")

	if instructorFilter != "" {
		query = query.Where("instructor_id = ?", instructorFilter)
	}
	if isActiveFilter == "true" {
		query = query.Where("is_active = ?", true)
	} else if isActiveFilter == "false" {
		query = query.Where("is_active = ?", false)
	}
	if search != "" {
		like := "%" + search + "%"
		// whats_app is GORM's column for Student.WhatsApp; "whatsapp" (the
		// json tag) does not exist, and made every search a 500. LOWER on
		// both sides: MySQL's collation ignored case and Postgres's LIKE does
		// not, and ILIKE would not run on the sqlite test database.
		query = query.Where("LOWER(name) LIKE LOWER(?) OR whats_app LIKE ?", like, like)
	}

	var students []models.Student
	if err := query.Order("created_at DESC").Find(&students).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data murid tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": students})
}

func AdminUpdateStudent(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}

	var input AdminUpdateStudentInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var student models.Student
	if err := database.DB.First(&student, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	if input.Name != "" {
		student.Name = input.Name
	}
	if input.WhatsApp != "" {
		// Checked only when it changes, so a student saved before this rule
		// can still have their name or pick-up point edited.
		if phone := normalizeWhatsApp(input.WhatsApp); phone != student.WhatsApp {
			if _, ok := studentPhone(input.WhatsApp); !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": studentPhoneInvalidText})
				return
			}
			student.WhatsApp = phone
		}
	}
	if input.Gender == "male" || input.Gender == "female" {
		student.Gender = input.Gender
	}
	if input.MeetingPoint != nil {
		student.MeetingPoint = *input.MeetingPoint
	}

	instructorChanged := false
	var previousInstructor uint
	if input.InstructorID != 0 {
		var instructor models.User
		if err := database.DB.Where("id = ? AND role = ?", input.InstructorID, "instructor").First(&instructor).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Instruktur tidak ditemukan. Muat ulang halaman, lalu pilih instruktur lagi."})
			return
		}
		if input.InstructorID != student.InstructorID {
			// The same rules as AdminReassignStudent, because the murid edit
			// form changes the instructor through here. It used to swap the
			// instructor and leave every booked lesson with the old one. The
			// open-session check runs under the lock, in moveStudentTx.
			previousInstructor = student.InstructorID
			student.InstructorID = input.InstructorID
			instructorChanged = true
		}
	}

	// Only touched when the caller sent the field, so a partial update from a
	// screen that does not know about courses cannot silently unassign one.
	// 0 is the explicit "no course": JSON null decodes to a nil pointer, which
	// is indistinguishable from the field being absent.
	if input.CourseID != nil {
		before := QuotaUnitFor(student)
		changed := student.CourseID == nil || *student.CourseID != *input.CourseID
		if *input.CourseID != 0 && changed && !respondIfCourseMissing(c, *input.CourseID) {
			return
		}
		if *input.CourseID == 0 {
			student.CourseID = nil
		} else {
			student.CourseID = input.CourseID
		}
		// The balance is denominated in the old course's unit, so moving an
		// enrolled student across units would silently turn 12 jam into 12
		// pertemuan — the reinterpretation UpdateCourseCategory refuses for a
		// whole category. Same rule here, same exemption for archived students.
		if student.IsActive && QuotaUnitFor(student) != before {
			c.JSON(http.StatusConflict, gin.H{
				"error": "Kursus baru memakai satuan kuota yang berbeda (jam atau pertemuan), jadi sisa kuota " +
					"murid ini akan terbaca salah. Nonaktifkan murid dulu, lalu ubah kursusnya. Setelah itu, " +
					"pilih Aktifkan dan isi sisa kuota dalam satuan kursus yang baru.",
			})
			return
		}
	}

	// A new instructor takes the student's upcoming lessons, so they must fit
	// that instructor's calendar: checked and moved under the locks of both
	// instructors, so a booking that read the student before the move waits
	// for it and then sees the change.
	var locks []uint
	if instructorChanged {
		locks = []uint{previousInstructor, student.InstructorID}
	}
	if err := withInstructorLocks(locks, func(tx *gorm.DB) error {
		if instructorChanged {
			if err := moveStudentTx(c, tx, student.ID, previousInstructor, student.InstructorID); err != nil {
				return err
			}
		}
		// The profile columns only. A full-row Save from the copy read at the
		// top would also write back the balance as it was then, erasing a
		// deduction made by a session that closed while this request ran.
		// instructor_id and course_id are written only when this request
		// changes them: written back from that copy, they would undo a move
		// or a course change saved while the form was open.
		updates := map[string]interface{}{
			"name":          student.Name,
			"whats_app":     student.WhatsApp,
			"gender":        student.Gender,
			"meeting_point": student.MeetingPoint,
		}
		if input.CourseID != nil {
			updates["course_id"] = student.CourseID
		}
		return tx.Model(&models.Student{}).Where("id = ?", student.ID).Updates(updates).Error
	}); err != nil {
		respondBookingFailure(c, err, "Perubahan data murid belum tersimpan. Coba lagi sebentar lagi.")
		return
	}

	database.DB.Preload("Instructor").First(&student, student.ID)
	c.JSON(http.StatusOK, gin.H{"message": "Data murid sudah diperbarui.", "data": student})
}

// studentPhoneInvalidText is the refusal for a number no one can reach.
const studentPhoneInvalidText = "Nomor WhatsApp tidak valid. Gunakan nomor HP Indonesia, misalnya 0812 3456 7890."

// studentPhone normalizes a student's WhatsApp number and reports whether it
// is an Indonesian mobile number, the rule the landing sign-up form applies.
// The number is the student's login and the last four digits unlock their
// page, so one that is not a phone number locks them out for good.
func studentPhone(raw string) (string, bool) {
	phone := normalizeWhatsApp(raw)
	return phone, leadPhonePattern.MatchString(phone)
}

// respondIfCourseMissing answers 400 and returns false when no course has id.
// course_id is a soft reference with no database constraint, so an id the
// form held while the course was deleted would otherwise be stored as is.
func respondIfCourseMissing(c *gin.Context, id uint) bool {
	var n int64
	if err := database.DB.Model(&models.Course{}).Where("id = ?", id).Count(&n).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kursus tidak bisa diperiksa saat ini. Coba lagi sebentar lagi."})
		return false
	}
	if n == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kursus tidak ditemukan. Muat ulang halaman, lalu pilih kursus lagi."})
		return false
	}
	return true
}

// boolCount is how many of bs are true.
func boolCount(bs ...bool) int {
	n := 0
	for _, b := range bs {
		if b {
			n++
		}
	}
	return n
}

// hasOpenSessionIn reports whether the student has a session checked in and
// not yet checked out, read through db. Such a session belongs to the
// instructor who opened it, so the student cannot change instructor until it
// is closed.
func hasOpenSessionIn(db *gorm.DB, studentID uint) (bool, error) {
	var open int64
	err := db.Model(&models.StudentSession{}).
		Where("student_id = ? AND check_out_time IS NULL", studentID).
		Count(&open).Error
	return open > 0, err
}

// moveStudentTx moves a student from instructor from to instructor to, with
// their upcoming lessons. Call it under withInstructorLocks of both, with the
// lock's transaction; a refusal is written to c and returned as
// errBookingRefused.
//
// Everything is decided on a fresh read made under the locks. The handler's
// own read came before them, so a move committed in between would mean the
// lock held is the wrong old instructor's, and a lesson booked on the
// instructor in between could be carried to the new one unchecked. The
// student row is read FOR UPDATE, which also holds off a session opening for
// them (its insert must lock the same row) until the move commits.
func moveStudentTx(c *gin.Context, tx *gorm.DB, studentID, from, to uint) error {
	var fresh models.Student
	q := tx.Select("id", "instructor_id")
	if tx.Dialector.Name() == "postgres" {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&fresh, studentID).Error; err != nil {
		return err
	}
	if fresh.InstructorID != from {
		c.JSON(http.StatusConflict, gin.H{"error": instructorChangedText})
		return errBookingRefused
	}
	open, err := hasOpenSessionIn(tx, studentID)
	if err != nil {
		return err
	}
	if open {
		c.JSON(http.StatusConflict, gin.H{"error": "Murid ini masih dalam sesi yang sedang berjalan. Selesaikan sesi itu dulu, lalu coba lagi."})
		return errBookingRefused
	}
	if respondIfInstructorMoveClashes(c, tx, studentID, to) {
		return errBookingRefused
	}
	if err := tx.Model(&models.Student{}).Where("id = ?", studentID).
		Update("instructor_id", to).Error; err != nil {
		return err
	}
	return moveFuturePlansTx(tx, studentID, to)
}

// moveFuturePlansTx hands a student's upcoming planned lessons to their new
// instructor. Past lessons keep the instructor who taught them.
func moveFuturePlansTx(tx *gorm.DB, studentID, instructorID uint) error {
	return upcomingLessonsQuery(tx, studentID).Update("instructor_id", instructorID).Error
}

func AdminAdjustStudentQuota(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}

	var input AdjustQuotaInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var student models.Student
	if err := database.DB.First(&student, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	student.RemainingQuotaHours = roundTo2(*input.RemainingQuotaHours)
	if student.RemainingQuotaHours > student.TotalQuotaHours {
		student.TotalQuotaHours = student.RemainingQuotaHours
	}
	// Just the quota columns, and is_active only when this reactivates. A
	// full-row save from the read above put back whatever it had read: a
	// reassignment committed meanwhile lost its new instructor while its
	// lessons had already moved, and an archive or a course change was undone
	// the same way.
	updates := map[string]interface{}{
		"remaining_quota_hours": student.RemainingQuotaHours,
		"total_quota_hours":     student.TotalQuotaHours,
	}
	if student.RemainingQuotaHours > 0 && !student.IsActive {
		updates["is_active"] = true
	}

	if err := database.DB.Model(&models.Student{}).Where("id = ?", student.ID).
		Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kuota murid belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	database.DB.First(&student, student.ID)

	c.JSON(http.StatusOK, gin.H{"message": "Kuota murid sudah diperbarui.", "data": student})
}

func AdminArchiveStudent(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}

	var student models.Student
	if err := database.DB.First(&student, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// One way only. It used to toggle, and reactivating here brought the old
	// balance back untouched — the gap that let archive → change course →
	// unarchive turn 12 jam into 12 pertemuan, which AdminUpdateStudent refuses
	// for an active student. The way back is AdminAdjustStudentQuota, where the
	// balance is entered again in the course's current unit.
	if !student.IsActive {
		c.JSON(http.StatusConflict, gin.H{
			"error": "Murid ini sudah nonaktif. Untuk mengaktifkannya lagi, pilih Aktifkan lalu isi sisa kuotanya.",
		})
		return
	}

	// Just the flag: a full-row save from this earlier read would overwrite a
	// quota deduction made by a session closing in the meantime.
	if err := database.DB.Model(&models.Student{}).Where("id = ?", student.ID).
		Update("is_active", false).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Murid belum dinonaktifkan. Coba lagi sebentar lagi."})
		return
	}
	student.IsActive = false

	c.JSON(http.StatusOK, gin.H{"message": "Murid sudah dinonaktifkan.", "data": student})
}

func AdminReassignStudent(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}

	var input AdminReassignStudentInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var instructor models.User
	if err := database.DB.Where("id = ? AND role = ?", input.InstructorID, "instructor").First(&instructor).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Instruktur tidak ditemukan. Muat ulang halaman, lalu pilih instruktur lagi."})
		return
	}

	var student models.Student
	if err := database.DB.First(&student, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Already theirs: nothing to move. (This used to re-save the student and
	// "move" their lessons to the instructor they already had.)
	if input.InstructorID != student.InstructorID {
		from := student.InstructorID
		if err := withInstructorLocks([]uint{from, input.InstructorID}, func(tx *gorm.DB) error {
			// Just the instructor and the lessons, for the same reason as
			// AdminUpdateStudent: a full-row save could undo a quota deduction
			// made meanwhile.
			return moveStudentTx(c, tx, student.ID, from, input.InstructorID)
		}); err != nil {
			respondBookingFailure(c, err, "Murid belum dipindahkan. Coba lagi sebentar lagi.")
			return
		}
	}

	database.DB.Preload("Instructor").First(&student, student.ID)
	c.JSON(http.StatusOK, gin.H{"message": "Murid sudah dipindahkan ke instruktur baru.", "data": student})
}

func AdminGetStudentSessions(c *gin.Context) {
	studentID, ok := idParam(c)
	if !ok {
		return
	}

	var student models.Student
	if err := database.DB.First(&student, studentID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var sessions []models.StudentSession
	if err := database.DB.
		Preload("Student").
		Where("student_id = ?", studentID).
		Order("check_in_time DESC").
		Find(&sessions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Riwayat sesi tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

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

// ==================== LEARNING PLAN HANDLERS ====================

func AdminCreateLearningPlan(c *gin.Context) {
	var input AdminCreateLearningPlanInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var student models.Student
	if err := database.DB.First(&student, input.StudentID).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	scheduledDate, err := parseLessonDate(input.ScheduledDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal jadwal tidak terbaca. Pilih tanggalnya lagi."})
		return
	}
	if _, err := time.Parse("15:04", input.StartTime); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Jam mulai tidak terbaca. Pilih jamnya lagi."})
		return
	}
	if _, err := time.Parse("15:04", input.EndTime); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Jam selesai tidak terbaca. Pilih jamnya lagi."})
		return
	}

	status := input.Status
	if status == "" {
		status = "planned"
	}
	if status != "planned" && status != "completed" && status != "cancelled" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Status jadwal tidak dikenal. Pilih status yang tersedia."})
		return
	}

	if status == "planned" {
		// Pure checks first: an inverted time range or an archived student is
		// refused without taking the instructor's lock.
		if planDurationHours(input.StartTime, input.EndTime) <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jam selesai harus setelah jam mulai"})
			return
		}
		// An archived student cannot open a session, so a lesson booked for
		// them would only ever turn into a missed one.
		if !student.IsActive {
			c.JSON(http.StatusConflict, gin.H{"error": archivedStudentText})
			return
		}
	}

	plan := models.LearningPlan{
		InstructorID:  student.InstructorID,
		StudentID:     input.StudentID,
		ScheduledDate: scheduledDate,
		StartTime:     input.StartTime,
		EndTime:       input.EndTime,
		Status:        status,
	}

	// The quota and clash checks and the insert run under the instructor's
	// lock, so a booking made at the same moment cannot slip in between.
	lockedInstructor := student.InstructorID
	if err := withInstructorLock(lockedInstructor, func(tx *gorm.DB) error {
		// Re-read under the lock: a session closed meanwhile changes the
		// balance the quota check needs, and a move to another instructor
		// changes whose calendar this lesson would go on.
		if err := tx.First(&student, student.ID).Error; err != nil {
			return err
		}
		if student.InstructorID != lockedInstructor {
			c.JSON(http.StatusConflict, gin.H{"error": instructorChangedText})
			return errBookingRefused
		}
		if status != "planned" {
			return tx.Create(&plan).Error
		}
		// Again on the fresh copy: archived while this request waited.
		if !student.IsActive {
			c.JSON(http.StatusConflict, gin.H{"error": archivedStudentText})
			return errBookingRefused
		}
		// This handler once performed NO quota check, so a student could be
		// booked for any number of lessons regardless of the hours they had
		// paid for. Reserve against availableQuotaHoursFor, which already
		// excludes lessons on the calendar, not against remaining_quota_hours.
		available, err := availableQuotaHoursIn(tx, student)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Sisa kuota murid tidak bisa dihitung saat ini. Coba lagi sebentar lagi."})
			return errBookingRefused
		}
		// availableQuotaHoursIn answers in the student's quota unit, so the
		// lesson is costed in that unit too: its length under 'jam', one
		// meeting under 'pertemuan'. Comparing clock hours against a meetings
		// balance refused a 2-hour class to a student with a meeting left.
		cost := PlanCommitmentFor(QuotaUnitIn(tx, student), input.StartTime, input.EndTime)
		if cost > available {
			c.JSON(http.StatusConflict, gin.H{
				"error":           "Kuota murid tidak cukup untuk jadwal ini. Perpendek jadwalnya atau tambah kuota murid.",
				"available_hours": available,
				"requested_hours": cost,
			})
			return errBookingRefused
		}
		if respondIfLessonClash(c, tx, student.ID, student.InstructorID, scheduledDate, input.StartTime, input.EndTime, 0) {
			return errBookingRefused
		}
		return tx.Create(&plan).Error
	}); err != nil {
		respondBookingFailure(c, err, "Jadwal belajar belum tersimpan. Coba lagi sebentar lagi.")
		return
	}

	database.DB.Preload("Student").First(&plan, plan.ID)
	c.JSON(http.StatusCreated, gin.H{"message": "Jadwal belajar sudah dibuat.", "data": plan})
}

func AdminGetLearningPlans(c *gin.Context) {
	instructorFilter := c.Query("instructor_id")
	studentFilter := c.Query("student_id")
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

	query := database.DB.Preload("Student").
		Where("scheduled_date >= ? AND scheduled_date < ?", startDate, endDate)

	if instructorFilter != "" {
		query = query.Where("instructor_id = ?", instructorFilter)
	}
	if studentFilter != "" {
		query = query.Where("student_id = ?", studentFilter)
	}

	var plans []models.LearningPlan
	if err := query.Order("scheduled_date ASC").Order("start_time ASC").Find(&plans).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Jadwal belajar tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": plans})
}

func AdminUpdateLearningPlan(c *gin.Context) {
	planID, ok := idParam(c)
	if !ok {
		return
	}

	var found models.LearningPlan
	if err := database.DB.First(&found, planID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Jadwal tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var input UpdateLearningPlanInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	// Formats first: pure, so a malformed request never takes the lock.
	var newDate *time.Time
	if input.ScheduledDate != "" {
		d, err := parseLessonDate(input.ScheduledDate)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal jadwal tidak terbaca. Pilih tanggalnya lagi."})
			return
		}
		newDate = &d
	}
	if input.StartTime != "" {
		if _, err := time.Parse("15:04", input.StartTime); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jam mulai tidak terbaca. Pilih jamnya lagi."})
			return
		}
	}
	if input.EndTime != "" {
		if _, err := time.Parse("15:04", input.EndTime); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jam selesai tidak terbaca. Pilih jamnya lagi."})
			return
		}
	}
	if input.Status != "" && input.Status != "planned" && input.Status != "completed" && input.Status != "cancelled" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Status jadwal tidak dikenal. Pilih status yang tersedia."})
		return
	}

	today := time.Now().Format("2006-01-02")
	reserves := func(p models.LearningPlan) bool {
		return p.Status == "planned" && p.ScheduledDate.Format("2006-01-02") >= today
	}

	// The student's current instructor is locked too. A lesson still to come
	// belongs on their calendar, and a missed lesson from before a move still
	// carries the old instructor: rescheduling it hands it over (below), and
	// that must serialise with the student's other bookings, which take the
	// current instructor's lock.
	var owner models.Student
	if err := database.DB.Select("id", "instructor_id").First(&owner, found.StudentID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var plan models.LearningPlan
	if err := withInstructorLocks([]uint{found.InstructorID, owner.InstructorID}, func(tx *gorm.DB) error {
		// Re-read under the lock and apply the edit to that copy. The copy
		// read above may be stale — material planned by the instructor, a
		// reminder sent, a move to another instructor — and writing it back
		// would undo whichever happened meanwhile.
		if err := tx.First(&plan, found.ID).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Jadwal tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
			return errBookingRefused
		}
		if plan.InstructorID != found.InstructorID {
			c.JSON(http.StatusConflict, gin.H{"error": "Jadwal ini baru saja dipindah ke instruktur lain. Muat ulang halaman, lalu coba lagi."})
			return errBookingRefused
		}
		// What the lesson reserved before this edit, freed again in the
		// quota check below.
		before := plan
		if newDate != nil {
			plan.ScheduledDate = *newDate
		}
		if input.StartTime != "" {
			plan.StartTime = input.StartTime
		}
		if input.EndTime != "" {
			plan.EndTime = input.EndTime
		}
		if input.Status != "" {
			plan.Status = input.Status
		}

		// An edit can lengthen a lesson, move it to a later date, or turn a
		// cancelled one back to planned — each reserves quota, and this
		// handler used to check none of it. Same rules as create: the end
		// must follow the start, and a lesson still to come must fit in what
		// the student can book, counting the lesson's own previous
		// reservation as freed.
		if planDurationHours(plan.StartTime, plan.EndTime) <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jam selesai harus setelah jam mulai"})
			return errBookingRefused
		}
		if reserves(plan) {
			var student models.Student
			if err := tx.First(&student, plan.StudentID).Error; err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
				return errBookingRefused
			}
			if !student.IsActive {
				c.JSON(http.StatusConflict, gin.H{"error": archivedStudentText})
				return errBookingRefused
			}
			if student.InstructorID != owner.InstructorID {
				c.JSON(http.StatusConflict, gin.H{"error": instructorChangedText})
				return errBookingRefused
			}
			// A lesson still to come is taught by the student's instructor,
			// as moveFuturePlansTx keeps it when they move. A missed lesson
			// from before a move is not moved, so rescheduling one would
			// otherwise book a teacher the student no longer has.
			plan.InstructorID = student.InstructorID
			unit := QuotaUnitIn(tx, student)
			available, err := availableQuotaHoursIn(tx, student)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Sisa kuota murid tidak bisa dihitung saat ini. Coba lagi sebentar lagi."})
				return errBookingRefused
			}
			freed := 0.0
			if reserves(before) {
				freed = PlanCommitmentFor(unit, before.StartTime, before.EndTime)
			}
			cost := PlanCommitmentFor(unit, plan.StartTime, plan.EndTime)
			if cost > available+freed+1e-9 {
				c.JSON(http.StatusConflict, gin.H{
					"error":           "Kuota murid tidak cukup untuk jadwal ini. Perpendek jadwalnya atau tambah kuota murid.",
					"available_hours": roundTo2(available + freed),
					"requested_hours": cost,
				})
				return errBookingRefused
			}
		}
		// A planned lesson must not sit on top of another of the student's
		// that day, nor of its instructor's with someone else; the lesson
		// being edited is excluded from the comparison.
		if plan.Status == "planned" &&
			respondIfLessonClash(c, tx, plan.StudentID, plan.InstructorID, plan.ScheduledDate, plan.StartTime, plan.EndTime, plan.ID) {
			return errBookingRefused
		}

		// The columns this form edits, nothing else — plus the instructor
		// when a rescheduled lesson was handed to the student's current one.
		updates := map[string]interface{}{
			"scheduled_date": plan.ScheduledDate,
			"start_time":     plan.StartTime,
			"end_time":       plan.EndTime,
			"status":         plan.Status,
		}
		if plan.InstructorID != before.InstructorID {
			updates["instructor_id"] = plan.InstructorID
		}
		if lessonOwesReminder(before, plan) {
			updates["reminder_sent"] = false
		}
		return tx.Model(&models.LearningPlan{}).Where("id = ?", plan.ID).Updates(updates).Error
	}); err != nil {
		respondBookingFailure(c, err, "Perubahan jadwal belum tersimpan. Coba lagi sebentar lagi.")
		return
	}

	database.DB.Preload("Student").First(&plan, plan.ID)
	c.JSON(http.StatusOK, gin.H{"message": "Jadwal sudah diperbarui.", "data": plan})
}

func AdminDeleteLearningPlan(c *gin.Context) {
	planID, ok := idParam(c)
	if !ok {
		return
	}

	var plan models.LearningPlan
	if err := database.DB.First(&plan, planID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Jadwal tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	if err := database.DB.Delete(&plan).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Jadwal belum terhapus. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Jadwal sudah dihapus."})
}

func AdminBulkCreateLearningPlan(c *gin.Context) {
	var input AdminBulkCreateLearningPlanInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var student models.Student
	if err := database.DB.First(&student, input.StudentID).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	// As in AdminCreateLearningPlan: an archived student cannot open a
	// session, so every lesson booked here would end up missed.
	if !student.IsActive {
		c.JSON(http.StatusConflict, gin.H{"error": archivedStudentText})
		return
	}

	daySet := make(map[int]bool)
	for _, d := range input.DaysOfWeek {
		if d < 1 || d > 7 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Hari tidak dikenal. Pilih hari Senin sampai Minggu."})
			return
		}
		daySet[d] = true
	}

	startT, err := time.Parse("15:04", input.StartTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Jam mulai tidak terbaca. Pilih jamnya lagi."})
		return
	}
	endT, err := time.Parse("15:04", input.EndTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Jam selesai tidak terbaca. Pilih jamnya lagi."})
		return
	}
	sessionDurationHours := endT.Sub(startT).Hours()
	if sessionDurationHours <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Jam selesai harus setelah jam mulai"})
		return
	}

	fromDate, err := parseLessonDate(input.FromDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal mulai tidak terbaca. Pilih tanggalnya lagi."})
		return
	}
	toDate, err := parseLessonDate(input.ToDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal akhir tidak terbaca. Pilih tanggalnya lagi."})
		return
	}
	// A series that starts in the past books lessons that already went by:
	// each reserves quota and sits on the calendar as "planned" forever,
	// since no session will ever complete it.
	now := time.Now()
	if fromDate.Before(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal mulai tidak boleh sebelum hari ini."})
		return
	}
	if toDate.Before(fromDate) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal akhir tidak boleh sebelum tanggal mulai."})
		return
	}
	if toDate.Sub(fromDate) > 365*2*24*time.Hour {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Rentang tanggal paling lama 2 tahun. Pilih tanggal akhir yang lebih dekat."})
		return
	}

	var (
		conflictDates           []string
		instructorConflictDates []string
		quotaLimited, created   int
	)
	// The clash scan, the quota trim and the inserts run under the
	// instructor's lock, as on a single booking.
	lockedInstructor := student.InstructorID
	if err := withInstructorLock(lockedInstructor, func(tx *gorm.DB) error {
		// Re-read under the lock, as on a single booking: the balance for the
		// quota trim, and the instructor the lessons go to.
		if err := tx.First(&student, student.ID).Error; err != nil {
			return err
		}
		if student.InstructorID != lockedInstructor {
			c.JSON(http.StatusConflict, gin.H{"error": instructorChangedText})
			return errBookingRefused
		}
		if !student.IsActive {
			c.JSON(http.StatusConflict, gin.H{"error": archivedStudentText})
			return errBookingRefused
		}
		// The lessons in range that can block a date: the student's and the
		// instructor's with other students, by day. Through the END of toDate
		// (exclusive next midnight), and without cancelled lessons: a
		// cancelled slot is free again, and counting it used to make that
		// date impossible to rebook here.
		existing, err := slotLessons(tx, student.ID, student.InstructorID, fromDate, toDate.AddDate(0, 0, 1))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Jadwal yang sudah ada tidak bisa diperiksa saat ini. Coba lagi sebentar lagi."})
			return errBookingRefused
		}
		existingByDay := make(map[string][]models.LearningPlan)
		for _, e := range existing {
			day := lessonDay(e)
			existingByDay[day] = append(existingByDay[day], e)
		}

		// conflictDates are every date skipped; instructorConflictDates the
		// ones where only the instructor is busy (with another student), so
		// the screen can say why.
		conflictDates, instructorConflictDates = []string{}, []string{}
		var createDates []time.Time
		for current := fromDate; !current.After(toDate); current = current.AddDate(0, 0, 1) {
			ourDay := int(current.Weekday())
			if ourDay == 0 {
				ourDay = 7
			}
			if !daySet[ourDay] {
				continue
			}
			day := current.Format("2006-01-02")
			if clash, ok := findLessonClash(student.ID, input.StartTime, input.EndTime, existingByDay[day], 0); ok {
				conflictDates = append(conflictDates, day)
				if !clash.SameStudent {
					instructorConflictDates = append(instructorConflictDates, day)
				}
			} else {
				createDates = append(createDates, current)
			}
		}

		if len(conflictDates) > 0 && !input.Force {
			c.JSON(http.StatusConflict, gin.H{
				"error":                fmt.Sprintf("%d tanggal bentrok dengan jadwal yang sudah ada.", len(conflictDates)),
				"conflicts":            conflictDates,
				"instructor_conflicts": instructorConflictDates,
				"would_create":         len(createDates),
			})
			return errBookingRefused
		}

		// Limit sessions to what the student can still be scheduled for.
		//
		// This used to divide remaining_quota_hours by the lesson length,
		// ignoring lessons already on the calendar — so calling this twice
		// over different date ranges booked more hours than the student had
		// paid for. Reserve against availableQuotaHoursFor instead, which
		// subtracts existing future plans.
		availableHours, err := availableQuotaHoursIn(tx, student)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Sisa kuota murid tidak bisa dihitung saat ini. Coba lagi sebentar lagi."})
			return errBookingRefused
		}
		if availableHours > 0 {
			// Per-lesson cost in the student's unit, matching the single-create
			// check above. Dividing a meetings balance by clock hours capped a
			// student with 8 meetings left at 4 two-hour classes.
			perLesson := PlanCommitmentFor(QuotaUnitIn(tx, student), input.StartTime, input.EndTime)
			maxByQuota := lessonsThatFit(availableHours, perLesson)
			if maxByQuota < len(createDates) {
				quotaLimited = len(createDates) - maxByQuota
				createDates = createDates[:maxByQuota]
			}
		} else {
			quotaLimited = len(createDates)
			createDates = nil
		}

		for _, date := range createDates {
			plan := models.LearningPlan{
				InstructorID:  student.InstructorID,
				StudentID:     input.StudentID,
				ScheduledDate: time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location()),
				StartTime:     input.StartTime,
				EndTime:       input.EndTime,
				Status:        "planned",
			}
			if err := tx.Create(&plan).Error; err != nil {
				return err
			}
			created++
		}
		return nil
	}); err != nil {
		respondBookingFailure(c, err, "Jadwal berulang belum tersimpan. Coba lagi sebentar lagi.")
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message":            "Jadwal berulang sudah dibuat.",
		"created":            created,
		"skipped":            len(conflictDates),
		"skipped_instructor": len(instructorConflictDates),
		"quota_limited":      quotaLimited,
	})
}

// ==================== INSTRUCTOR HANDLERS ====================

func AdminListInstructors(c *gin.Context) {
	var instructors []models.User
	// Preload Office so the office name surfaces (the RAG knowledge-sync renders
	// it into each instructor's KB chunk).
	if err := database.DB.Preload("Office").Where("role = ?", "instructor").Order("full_name ASC").Find(&instructors).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data instruktur tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	// course_ids lets the murid form narrow the instructor picker to whoever
	// actually teaches the chosen course. Embedded here rather than making the
	// screen call /api/instructors as well: it already reads this endpoint,
	// and two roster requests could disagree with each other mid-edit.
	//
	// An instructor with no mapping yet gets an empty list, which the frontend
	// reads as "not restricted to any course" rather than "teaches nothing" —
	// otherwise enabling this feature would empty every picker until somebody
	// mapped all the courses by hand.
	byInstructor := map[uint][]uint{}
	if len(instructors) > 0 {
		ids := make([]uint, 0, len(instructors))
		for _, u := range instructors {
			ids = append(ids, u.ID)
		}
		mappings := make([]models.InstructorCourse, 0)
		database.DB.Where("instructor_id IN ?", ids).Find(&mappings)
		for _, m := range mappings {
			byInstructor[m.InstructorID] = append(byInstructor[m.InstructorID], m.CourseID)
		}
	}

	// is_public mirrors the landing page's rule (loadInstructors): no profile
	// row means public. The RAG sync reads this endpoint and must leave out an
	// instructor a manager has hidden, or the public knowledge base and the
	// chatbot would name someone the landing page deliberately does not.
	public := map[uint]bool{}
	if len(instructors) > 0 {
		ids := make([]uint, 0, len(instructors))
		for _, u := range instructors {
			ids = append(ids, u.ID)
		}
		profiles := make([]models.InstructorProfile, 0)
		database.DB.Where("user_id IN ?", ids).Find(&profiles)
		for _, p := range profiles {
			public[p.UserID] = p.IsPublic
		}
	}

	type instructorRow struct {
		models.User
		CourseIDs []uint `json:"course_ids"`
		IsPublic  bool   `json:"is_public"`
	}
	rows := make([]instructorRow, 0, len(instructors))
	for _, u := range instructors {
		list := byInstructor[u.ID]
		if list == nil {
			list = []uint{}
		}
		isPublic, hasProfile := public[u.ID]
		if !hasProfile {
			isPublic = true
		}
		rows = append(rows, instructorRow{User: u, CourseIDs: list, IsPublic: isPublic})
	}
	c.JSON(http.StatusOK, gin.H{"data": rows})
}

type InstructorLoadRow struct {
	InstructorID      uint    `json:"instructor_id"`
	FullName          string  `json:"full_name"`
	Username          string  `json:"username"`
	ActiveStudents    int64   `json:"active_students"`
	TotalQuotaHours   float64 `json:"total_quota_hours"`
	RemQuotaHours     float64 `json:"remaining_quota_hours"`
	SessionsThisMonth int64   `json:"sessions_this_month"`
}

func AdminGetInstructorLoad(c *gin.Context) {
	var instructors []models.User
	if err := database.DB.Where("role = ?", "instructor").Order("full_name ASC").Find(&instructors).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data instruktur tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	monthEnd := monthStart.AddDate(0, 1, 0)

	result := make([]InstructorLoadRow, 0, len(instructors))
	for _, inst := range instructors {
		row := InstructorLoadRow{
			InstructorID: inst.ID,
			FullName:     inst.FullName,
			Username:     inst.Username,
		}

		database.DB.Model(&models.Student{}).
			Where("instructor_id = ? AND is_active = ?", inst.ID, true).
			Count(&row.ActiveStudents)

		type quotaResult struct {
			TotalQuota float64
			RemQuota   float64
		}
		var qr quotaResult
		database.DB.Model(&models.Student{}).
			Select("COALESCE(SUM(total_quota_hours),0) as total_quota, COALESCE(SUM(remaining_quota_hours),0) as rem_quota").
			Where("instructor_id = ?", inst.ID).
			Scan(&qr)
		row.TotalQuotaHours = roundTo2(qr.TotalQuota)
		row.RemQuotaHours = roundTo2(qr.RemQuota)

		database.DB.Model(&models.StudentSession{}).
			Where("instructor_id = ? AND check_in_time >= ? AND check_in_time < ? AND check_out_time IS NOT NULL", inst.ID, monthStart, monthEnd).
			Count(&row.SessionsThisMonth)

		result = append(result, row)
	}

	c.JSON(http.StatusOK, gin.H{"data": result})
}

// ==================== EXCEL EXPORT ====================

var indonesianDays = map[string]string{
	"Monday": "Senin", "Tuesday": "Selasa", "Wednesday": "Rabu",
	"Thursday": "Kamis", "Friday": "Jumat", "Saturday": "Sabtu", "Sunday": "Minggu",
}

func AdminExportStudentRoster(c *gin.Context) {
	var students []models.Student
	if err := database.DB.Preload("Instructor").Order("instructor_id ASC, name ASC").Find(&students).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data murid tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	f := excelize.NewFile()
	sheet := "Roster Murid"
	f.NewSheet(sheet)
	f.DeleteSheet("Sheet1")

	boldStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Size: 11},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"#D9E1F2"}, Pattern: 1},
	})
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#BDD7EE"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center"},
	})
	subtotalStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Italic: true},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"#EBF3FB"}, Pattern: 1},
	})

	// Quota columns carry their unit: a sewing student's "10" is meetings, and
	// headed "Total Jam" it read as hours. Resolved for the whole roster in two
	// queries rather than QuotaUnitFor's two per student.
	cols := []string{"Nama Murid", "WhatsApp", "Gender", "Meeting Point", "Total Kuota", "Sisa Kuota", "Satuan", "Status", "Terdaftar"}
	colWidths := []float64{30, 20, 12, 25, 12, 12, 12, 12, 22}

	unitByCategory := quotaUnitByCategory()
	categoryByCourse := map[uint]string{}
	var courseRows []models.Course
	database.DB.Select("id, category").Find(&courseRows)
	for _, cr := range courseRows {
		categoryByCourse[cr.ID] = cr.Category
	}
	unitOf := func(s models.Student) string {
		if s.CourseID == nil || *s.CourseID == 0 {
			return models.QuotaUnitHours
		}
		return NormalizeQuotaUnit(unitByCategory[categoryByCourse[*s.CourseID]])
	}
	// A group can mix hours and meetings, which cannot be added together, so a
	// subtotal is written per unit: "24 jam + 10 pertemuan".
	sumText := func(sums map[string]float64) string {
		parts := []string{}
		for _, unit := range []string{models.QuotaUnitHours, models.QuotaUnitMeetings} {
			if v, ok := sums[unit]; ok {
				parts = append(parts, hoursText(roundTo2(v))+" "+unit)
			}
		}
		return strings.Join(parts, " + ")
	}

	row := 1

	type group struct {
		instructorName string
		students       []models.Student
	}
	groups := []group{}
	groupIdx := map[uint]int{}

	for _, s := range students {
		name := s.Instructor.FullName
		if name == "" {
			name = s.Instructor.Username
		}
		if idx, ok := groupIdx[s.InstructorID]; ok {
			groups[idx].students = append(groups[idx].students, s)
		} else {
			groupIdx[s.InstructorID] = len(groups)
			groups = append(groups, group{instructorName: name, students: []models.Student{s}})
		}
	}

	for _, g := range groups {
		// Instructor header row
		cell, _ := excelize.CoordinatesToCellName(1, row)
		f.SetCellValue(sheet, cell, "Instruktur: "+g.instructorName)
		endCell, _ := excelize.CoordinatesToCellName(len(cols), row)
		f.MergeCell(sheet, cell, endCell)
		f.SetCellStyle(sheet, cell, endCell, boldStyle)
		row++

		// Column header row
		for ci, h := range cols {
			c2, _ := excelize.CoordinatesToCellName(ci+1, row)
			f.SetCellValue(sheet, c2, h)
			f.SetCellStyle(sheet, c2, c2, headerStyle)
		}
		row++

		sumTotal := map[string]float64{}
		sumRem := map[string]float64{}
		for _, s := range g.students {
			status := "Alumni"
			if s.IsActive {
				status = "Aktif"
			}
			gender := "Laki-laki"
			if s.Gender == "female" {
				gender = "Perempuan"
			}
			dayName := indonesianDays[s.CreatedAt.Weekday().String()]
			createdStr := fmt.Sprintf("%s, %02d/%02d/%04d", dayName, s.CreatedAt.Day(), int(s.CreatedAt.Month()), s.CreatedAt.Year())

			unit := unitOf(s)
			vals := []interface{}{s.Name, s.WhatsApp, gender, s.MeetingPoint, s.TotalQuotaHours, s.RemainingQuotaHours, unit, status, createdStr}
			for ci, v := range vals {
				c2, _ := excelize.CoordinatesToCellName(ci+1, row)
				f.SetCellValue(sheet, c2, v)
			}
			sumTotal[unit] += s.TotalQuotaHours
			sumRem[unit] += s.RemainingQuotaHours
			row++
		}

		// Subtotal row
		subtotalVals := []interface{}{"Subtotal", "", "", "", sumText(sumTotal), sumText(sumRem), "", "", ""}
		for ci, v := range subtotalVals {
			c2, _ := excelize.CoordinatesToCellName(ci+1, row)
			f.SetCellValue(sheet, c2, v)
			f.SetCellStyle(sheet, c2, c2, subtotalStyle)
		}
		row += 2 // blank row between groups
	}

	for ci, w := range colWidths {
		col, _ := excelize.ColumnNumberToName(ci + 1)
		f.SetColWidth(sheet, col, col, w)
	}

	filename := fmt.Sprintf("student-roster-%s.xlsx", time.Now().Format("2006-01-02"))
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Header("Cache-Control", "no-cache")

	if err := f.Write(c.Writer); err != nil {
		// Header already sent; nothing further to do
		_ = err
	}
}

// AdminForceCloseSession closes a stuck open session with zero deduction.
// An instructor blocked by an orphaned open session cannot teach at all, and
// recovery otherwise depends on a UI happening to pass session_id — too
// fragile for a state that costs someone their whole day.
func AdminForceCloseSession(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}

	var session models.StudentSession
	if err := database.DB.First(&session, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Sesi tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if session.CheckOutTime != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi ini sudah selesai."})
		return
	}

	now := time.Now()
	session.CheckOutTime = &now
	// Zero deduction: nobody can attest to what was actually taught, so taking
	// the student's paid hours on an administrative cleanup would be wrong.
	session.DeductedHours = 0
	session.Notes = strings.TrimSpace(session.Notes + " [ditutup paksa oleh admin]")

	// Only while still open, as the instructor's close does. A full-row save
	// from the read above overwrote a close that landed in between: the
	// student was charged, and the session then said 0 hours deducted.
	res := database.DB.Model(&models.StudentSession{}).
		Where("id = ? AND check_out_time IS NULL", session.ID).
		Updates(map[string]interface{}{
			"check_out_time": now,
			"deducted_hours": 0,
			"notes":          session.Notes,
		})
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sesi belum ditutup. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Instruktur baru saja menutup sesi ini. Muat ulang halaman."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Sesi sudah ditutup.", "data": session})
}
