package handlers

// The student's own write surface: opening a session, rating a finished one,
// and reading pre-read files.
//
// Every handler here is gated by the same signed unlock cookie the page itself
// uses, and every one of them re-derives the student from the URL token rather
// than trusting an id in the body. A cookie proves WHO the reader is; it does
// not decide WHAT they may touch.
//
// Split out of publicstudent.go, which already owns the gate, the limiter and
// the page payload, to keep either file readable.

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ==================== CURRICULUM HELPERS ====================

// studentCurriculum loads the ordered, active curriculum for a student's
// course. Returns nothing when the student has no course, or the course has no
// curriculum — the personalized courses (driving, the children's class), where
// the instructor's per-lesson note is the material instead.
func studentCurriculum(student models.Student) []models.CourseMaterial {
	return studentCurriculumIn(database.DB, student)
}

// studentCurriculumIn is studentCurriculum read through db, for a caller
// holding a transaction (withStudentLock).
func studentCurriculumIn(db *gorm.DB, student models.Student) []models.CourseMaterial {
	if student.CourseID == nil {
		return nil
	}
	var materials []models.CourseMaterial
	db.Preload("Files").
		Where("course_id = ? AND is_active = ?", *student.CourseID, true).
		Order("sort_order ASC").Find(&materials)
	return materials
}

func toPublicMaterial(m models.CourseMaterial) publicMaterial {
	files := make([]publicMaterialFile, 0, len(m.Files))
	for _, f := range m.Files {
		files = append(files, publicMaterialFile{
			ID:           f.ID,
			OriginalName: f.OriginalName,
			MimeType:     f.MimeType,
			SizeBytes:    f.SizeBytes,
		})
	}
	return publicMaterial{
		ID:          m.ID,
		SortOrder:   m.SortOrder,
		Title:       m.Title,
		Description: m.Description,
		Files:       files,
	}
}

func toPublicMaterialPtr(m *models.CourseMaterial) *publicMaterial {
	if m == nil {
		return nil
	}
	out := toPublicMaterial(*m)
	return &out
}

func toPublicMaterials(materials []models.CourseMaterial) []publicMaterial {
	out := make([]publicMaterial, 0, len(materials))
	for _, m := range materials {
		out = append(out, toPublicMaterial(m))
	}
	return out
}

// findPublicMaterial looks an id up within the student's OWN curriculum, so a
// session or plan pointing at another course's material renders as nothing
// rather than leaking it.
func findPublicMaterial(curriculum []models.CourseMaterial, id uint) *publicMaterial {
	for i := range curriculum {
		if curriculum[i].ID == id {
			return toPublicMaterialPtr(&curriculum[i])
		}
	}
	return nil
}

// feedbackBySession indexes the student's own ratings by session id.
func feedbackBySession(sessions []models.StudentSession) map[uint]models.SessionFeedback {
	out := map[uint]models.SessionFeedback{}
	if len(sessions) == 0 {
		return out
	}
	ids := make([]uint, 0, len(sessions))
	for _, s := range sessions {
		ids = append(ids, s.ID)
	}
	var rows []models.SessionFeedback
	database.DB.Where("student_session_id IN ?", ids).Find(&rows)
	for _, r := range rows {
		out[r.StudentSessionID] = r
	}
	return out
}

// unlockedStudent resolves the token and enforces the gate, answering the
// request itself on failure. Every write below starts here.
func unlockedStudent(c *gin.Context) (models.Student, bool) {
	token := c.Param("token")
	student, ok := studentForToken(c, token)
	if !ok {
		return student, false
	}
	if !isUnlocked(c, token) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Sesi Anda sudah berakhir. Buka ulang halaman ini."})
		return student, false
	}
	return student, true
}

// ==================== STUDENT-OPENED SESSION ====================

// PublicStudentStartSession lets a student open their own session (release note
// 2, "mandiri dari siswa sendiri").
//
// NO QUOTA MOVES HERE. Check-out is what deducts, and check-out stays
// instructor-only — a student can record that a lesson began, never what it
// cost them.
func PublicStudentStartSession(c *gin.Context) {
	student, ok := unlockedStudent(c)
	if !ok {
		return
	}

	// Checked and inserted under the student's row lock, on a fresh read. The
	// open-session check used to be a plain read before the insert, and the
	// only unique index is per instructor: a student tapping "Mulai sesi"
	// while a substitute scanned them both found nothing open and both
	// inserted, under two instructors. Both sessions were later closed and the
	// lesson was deducted twice. The fresh read also stops an archive or a
	// reassignment made since the page loaded from being ignored.
	var session models.StudentSession
	err := withStudentLock(student.ID, func(tx *gorm.DB, fresh models.Student) error {
		student = fresh
		var openCount int64
		if err := tx.Model(&models.StudentSession{}).
			Where("student_id = ? AND check_out_time IS NULL", fresh.ID).
			Count(&openCount).Error; err != nil {
			return err
		}
		if err := CanStudentOpenSession(fresh.IsActive, fresh.RemainingQuotaHours, openCount > 0); err != nil {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return errBookingRefused
		}

		var closedCount int64
		if err := tx.Model(&models.StudentSession{}).
			Where("student_id = ? AND check_out_time IS NOT NULL", fresh.ID).
			Count(&closedCount).Error; err != nil {
			return err
		}
		meeting := NextMeetingNumber(int(closedCount))

		session = models.StudentSession{
			StudentID: fresh.ID,
			// Attributed to the assigned instructor: they are who is expected
			// to turn up. If a substitute actually teaches, EndStudentSession's
			// claim path rewrites this to whoever closes it.
			InstructorID:         fresh.InstructorID,
			AssignedInstructorID: &fresh.InstructorID,
			CheckInTime:          time.Now(),
			MeetingNumber:        meeting,
			Source:               "student",
		}
		applyPlannedMaterial(tx, &session, fresh, meeting)
		return tx.Create(&session).Error
	})
	if errors.Is(err, errBookingRefused) {
		return
	}
	if err != nil {
		// The assigned instructor is already teaching someone else. That is a
		// real, explainable state, not a server fault — say so in words the
		// student can act on.
		if isDuplicateKey(err, "uniq_open_session_per_instructor") {
			c.JSON(http.StatusConflict, gin.H{
				"error": "Instruktur Anda sedang mengajar murid lain. Coba lagi setelah sesi itu selesai."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sesi belum bisa dimulai. Coba lagi."})
		return
	}

	// Close out today's lesson, mirroring StartStudentSession.
	completeTodaysLesson(student.ID)

	NotifySessionOpened(student, session)
	c.JSON(http.StatusCreated, buildPublicStudentPage(student))
}

// applyPlannedMaterial copies what was planned onto a session at check-in, so
// history records what was actually taught even if the plan is edited later.
//
// Shared by the student-opened and instructor-opened paths so the two cannot
// disagree about which material a meeting carried.
func applyPlannedMaterial(db *gorm.DB, session *models.StudentSession, student models.Student, meeting int) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	var plan models.LearningPlan
	if err := db.Where(
		"student_id = ? AND scheduled_date >= ? AND scheduled_date < ? AND status = ?",
		student.ID, today, today.AddDate(0, 0, 1), "planned").
		Order("start_time ASC").First(&plan).Error; err == nil {
		session.MaterialID = plan.MaterialID
		session.MaterialNote = plan.MaterialNote
		// The lesson completeTodaysLesson is about to complete: its
		// reservation moves onto the session until check-out deducts it.
		session.ReservedQuota = PlanCommitmentFor(QuotaUnitIn(db, student), plan.StartTime, plan.EndTime)
	}

	// No explicit choice on the plan: fall back to the curriculum position.
	// Leaves both empty for a personalized course with no note, which is a
	// legitimate state, not an error.
	if session.MaterialID == nil {
		if m := SelectMaterialForMeeting(studentCurriculumIn(db, student), meeting); m != nil {
			session.MaterialID = &m.ID
		}
	}
}

// withStudentLock runs fn in a transaction that holds the student's row lock
// (FOR UPDATE on Postgres), passing the student as read under it.
//
// Every path that opens a session for a student goes through here, and so does
// moveStudentTx's read: that is what makes "no open session" still true when
// the insert lands, as nothing else stops two open sessions for one student.
// fn must use tx for every query; database.DB would wait on the transaction.
func withStudentLock(studentID uint, fn func(tx *gorm.DB, fresh models.Student) error) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		q := tx
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var fresh models.Student
		if err := q.First(&fresh, studentID).Error; err != nil {
			return err
		}
		return fn(tx, fresh)
	})
}

// ==================== FEEDBACK ====================

// feedbackBodyLimit bounds the feedback request body.
const feedbackBodyLimit = 16 << 10

type studentFeedbackInput struct {
	Rating  int    `json:"rating"`
	Comment string `json:"comment"`
}

// PublicStudentSubmitFeedback records the student's 1-5 rating and comments for
// one finished session (release note 7).
//
// Submit-once: a repeat is a 409, not a silent overwrite, so a rating cannot be
// revised after the instructor has already seen it.
func PublicStudentSubmitFeedback(c *gin.Context) {
	student, ok := unlockedStudent(c)
	if !ok {
		return
	}

	// A 1000-character comment is at most 4 KB of UTF-8; anything far larger
	// is not a rating, and is refused before it is buffered.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, feedbackBodyLimit)
	var in studentFeedbackInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih penilaian dari 1 sampai 5."})
		return
	}
	if err := ValidateRating(in.Rating); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	in.Comment = strings.TrimSpace(in.Comment)
	if err := ValidateFeedbackComment(in.Comment); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Scoped to THIS student: the session id comes from the client, so it is
	// never trusted on its own.
	var session models.StudentSession
	if err := database.DB.Where("id = ? AND student_id = ?", c.Param("id"), student.ID).
		First(&session).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if session.CheckOutTime == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi ini belum selesai. Anda bisa memberi penilaian setelah sesi ditutup."})
		return
	}

	feedback := models.SessionFeedback{
		StudentSessionID: session.ID,
		StudentID:        student.ID,
		Rating:           in.Rating,
		Comment:          in.Comment,
	}
	// The unique index on student_session_id is the authority; a pre-check
	// would race two rapid submissions past each other.
	res := database.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&feedback)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Penilaian belum tersimpan. Coba lagi."})
		return
	}
	// RowsAffected, not feedback.ID == 0: the id GORM leaves after a
	// DoNothing insert is not promised, and a discarded second rating must
	// never be reported to the student as saved.
	if res.RowsAffected == 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Anda sudah memberi penilaian untuk sesi ini."})
		return
	}

	// Tell the instructor their student rated the lesson.
	NotifyFeedbackToInstructor(session, student, in.Rating, in.Comment)
	c.JSON(http.StatusCreated, buildPublicStudentPage(student))
}

// ==================== PRE-READ FILES ====================

// PublicStudentMaterialFile streams a pre-read file to a gated student.
//
// The unlock cookie establishes WHO is reading; this handler establishes WHAT
// they may read, by requiring the file's material to belong to the student's
// own course. Without that second check a student could walk file ids straight
// into another course's material.
func PublicStudentMaterialFile(c *gin.Context) {
	student, ok := unlockedStudent(c)
	if !ok {
		return
	}
	if student.CourseID == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Berkas tidak ditemukan. Mungkin sudah dihapus."})
		return
	}

	file, ok := findMaterialFile(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Berkas tidak ditemukan. Mungkin sudah dihapus."})
		return
	}

	var material models.CourseMaterial
	if err := database.DB.First(&material, file.MaterialID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Berkas tidak ditemukan. Mungkin sudah dihapus."})
		return
	}
	// Same generic 404 as a missing file, so this cannot be used to probe which
	// file ids exist in other courses.
	if material.CourseID != *student.CourseID || !material.IsActive {
		c.JSON(http.StatusNotFound, gin.H{"error": "Berkas tidak ditemukan. Mungkin sudah dihapus."})
		return
	}

	streamMaterialFile(c, file)
}

// ==================== STAFF-SIDE FEEDBACK READ ====================

// feedbackRow is one rating as staff see it: attributed, with the student and
// session it belongs to.
type feedbackRow struct {
	ID            uint    `json:"id"`
	SessionID     uint    `json:"session_id"`
	StudentID     uint    `json:"student_id"`
	StudentName   string  `json:"student_name"`
	InstructorID  uint    `json:"instructor_id"`
	MeetingNumber int     `json:"meeting_number"`
	Rating        int     `json:"rating"`
	Comment       string  `json:"comment"`
	CreatedAt     string  `json:"created_at"`
	DeductedHours float64 `json:"deducted_hours"`
}

// ListSessionFeedback returns student ratings. Managers see all of them;
// instructors see only their own sessions' — attributed either way, which is
// the agreed visibility model.
func ListSessionFeedback(c *gin.Context) {
	role, _ := c.Get("role")
	userID := c.MustGet("userID").(uint)

	query := database.DB.Table("session_feedback AS f").
		Select(`f.id, f.student_session_id AS session_id, f.student_id, f.rating,
			f.comment, f.created_at, s.instructor_id, s.meeting_number,
			s.deducted_hours, st.name AS student_name`).
		Joins("JOIN student_sessions s ON s.id = f.student_session_id").
		Joins("JOIN students st ON st.id = f.student_id").
		Order("f.created_at DESC").
		Limit(200)

	if role != "manager" {
		query = query.Where("s.instructor_id = ?", userID)
	}

	rows := make([]feedbackRow, 0)
	if err := query.Scan(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Penilaian belum bisa dimuat. Coba lagi."})
		return
	}

	// Average over what the caller can actually see, so an instructor's figure
	// matches the rows beneath it.
	total := 0
	for _, r := range rows {
		total += r.Rating
	}
	average := 0.0
	if len(rows) > 0 {
		average = roundTo2(float64(total) / float64(len(rows)))
	}

	c.JSON(http.StatusOK, gin.H{"data": rows, "average": average, "count": len(rows)})
}
