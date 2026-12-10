package handlers

// Instructor-side handlers in instructor.go: the student list and history,
// opening and closing a quota session (the substitute and claim paths
// included), the active session, the calendar, material planning and the
// quota presets.

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"gorm.io/gorm"
)

func stuAs(id uint) asUser { return asUser{ID: id, Role: "instructor"} }

// stuDuplicateOpenSession makes the next student_sessions insert fail the way
// the unique index reports a second open session for one instructor.
func stuDuplicateOpenSession(t *testing.T, db *gorm.DB) {
	t.Helper()
	stuRegister(t, db, "create", false, func(tx *gorm.DB) {
		if tx.Statement.Table == "student_sessions" {
			_ = tx.AddError(errors.New("Error 1062 (23000): Duplicate entry '7' for key 'student_sessions.uniq_open_session_per_instructor'"))
		}
	})
}

func stuSeedCurriculum(t *testing.T, db *gorm.DB, courseID uint, titles ...string) []models.CourseMaterial {
	t.Helper()
	out := make([]models.CourseMaterial, 0, len(titles))
	for i, title := range titles {
		m := models.CourseMaterial{CourseID: courseID, SortOrder: i + 1, Title: title, IsActive: true}
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// ==================== GetStudents / GetStudentSessions ====================

func TestStuInstructorGetStudents(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	other := seedInstructor(t, db, "other")
	seedStudent(t, db, "Ani", ins.ID, 10)
	b := seedStudent(t, db, "Budi", ins.ID, 10)
	db.Model(&b).Update("is_active", false)
	seedStudent(t, db, "Citra", other.ID, 10)
	count := func(path string) int {
		t.Helper()
		w := callHandler(t, GetStudents, http.MethodGet, "/students", path, "", stuAs(ins.ID))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return len(decodeJSON(t, w)["data"].([]interface{}))
	}
	if count("/students") != 2 || count("/students?active=true") != 1 || count("/students?active=false") != 1 {
		t.Fatalf("filters: all %d active %d archived %d", count("/students"), count("/students?active=true"), count("/students?active=false"))
	}
	stuFailWhen(t, db, "query", stuOnTable("students"))
	if w := callHandler(t, GetStudents, http.MethodGet, "/students", "/students", "", stuAs(ins.ID)); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}

func TestStuInstructorGetStudentSessions(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	sub := seedInstructor(t, db, "sub")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	out := time.Now().Add(-time.Hour)
	stuSeedSession(t, db, s.ID, ins.ID, out.Add(-90*time.Minute), &out, 1.5)
	stuSeedSession(t, db, s.ID, ins.ID, time.Now(), nil, 0)
	stuSeedSession(t, db, s.ID, sub.ID, out.Add(-time.Hour), &out, 1) // a substitute's: not this instructor's
	get := func(as uint, id uint) *httptest.ResponseRecorder {
		return callHandler(t, GetStudentSessions, http.MethodGet, "/students/:id/sessions", fmt.Sprintf("/students/%d/sessions", id), "", stuAs(as))
	}
	if w := get(sub.ID, s.ID); w.Code != http.StatusNotFound {
		t.Fatalf("another instructor's student: %d", w.Code)
	}
	w := get(ins.ID, s.ID)
	got := decodeJSON(t, w)
	if w.Code != http.StatusOK || len(got["data"].([]interface{})) != 2 || got["total_sessions"] != 1.0 || got["total_hours"] != 1.5 {
		t.Fatalf("history: %d %v", w.Code, got)
	}
	stuFailWhen(t, db, "query", stuOnTable("student_sessions"))
	if w := get(ins.ID, s.ID); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}

// ==================== StartStudentSession ====================

func TestStuStartStudentSessionRefusals(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	other := seedInstructor(t, db, "other")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	stuGiveTokens(t, db, &s)
	theirs := seedStudent(t, db, "Budi", other.ID, 10)
	archived := seedStudent(t, db, "Citra", ins.ID, 10)
	db.Model(&archived).Update("is_active", false)
	empty := seedStudent(t, db, "Dodi", ins.ID, 10)
	db.Model(&empty).Update("remaining_quota_hours", 0)
	start := func(body string) *httptest.ResponseRecorder {
		return callHandler(t, StartStudentSession, http.MethodPost, "/sessions/start", "/sessions/start", body, stuAs(ins.ID))
	}
	cases := []struct {
		name, body string
		code       int
		want       string
	}{
		{"broken JSON", `{"student_id":"x"}`, http.StatusBadRequest, ""},
		{"both identifiers", fmt.Sprintf(`{"student_id":%d,"qr_code":"X"}`, s.ID), http.StatusBadRequest, "salah satu saja"},
		{"neither", `{}`, http.StatusBadRequest, "Pindai QR murid"},
		{"unknown code", `{"qr_code":"ZZZZ9999"}`, http.StatusNotFound, "Kode QR murid tidak dikenali"},
		{"unknown id", `{"student_id":999}`, http.StatusBadRequest, "Murid tidak ditemukan"},
		{"archived", fmt.Sprintf(`{"student_id":%d}`, archived.ID), http.StatusBadRequest, "sudah nonaktif"},
		{"no quota", fmt.Sprintf(`{"student_id":%d}`, empty.ID), http.StatusBadRequest, "Kuota murid ini sudah habis"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := start(tc.body)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("got %d %s; want %d %q", w.Code, w.Body.String(), tc.code, tc.want)
			}
		})
	}
	// Another instructor's student needs the substitute confirmation, on the
	// picker path as much as on the scanner's.
	w := start(fmt.Sprintf(`{"student_id":%d}`, theirs.ID))
	got := decodeJSON(t, w)
	if w.Code != http.StatusConflict || got["requires_confirmation"] != true || got["assigned_instructor_id"] != float64(other.ID) {
		t.Fatalf("substitute without confirmation: %d %v", w.Code, got)
	}
	// One open session per instructor.
	stuSeedSession(t, db, empty.ID, ins.ID, time.Now(), nil, 0)
	if w := start(`{"qr_code":"` + *s.QRCode + `"}`); w.Code != http.StatusBadRequest || !strings.Contains(stuErrorText(t, w), "masih punya sesi yang sedang berjalan") {
		t.Fatalf("second open session: %d %s", w.Code, w.Body.String())
	}
	var n int64
	db.Model(&models.StudentSession{}).Count(&n)
	if n != 1 {
		t.Fatalf("refused starts opened sessions: %d rows", n)
	}
}

func TestStuStartStudentSessionOpensAndCompletesTodaysLesson(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	course := stuSeedCourse(t, db, "Komputer", models.QuotaUnitMeetings)
	mats := stuSeedCurriculum(t, db, course.ID, "Pengenalan", "Mengetik", "Spreadsheet")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&s).Update("course_id", course.ID)
	stuGiveTokens(t, db, &s)
	past1, past2 := time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour)
	stuSeedSession(t, db, s.ID, ins.ID, past1.Add(-time.Hour), &past1, 1)
	stuSeedSession(t, db, s.ID, ins.ID, past2.Add(-time.Hour), &past2, 1)
	today := stuSeedPlan(t, db, s.ID, ins.ID, 0, "08:00", "09:00", "planned")
	db.Model(&today).Updates(map[string]interface{}{"material_id": mats[0].ID, "material_note": "ulang materi 1"})
	tomorrow := stuSeedPlan(t, db, s.ID, ins.ID, 1, "08:00", "09:00", "planned")
	stuEnableNotify(t, db, NotifySessionStarted)

	// A hand-typed code: lower case, with the dash people add.
	code := strings.ToLower((*s.QRCode)[:4] + "-" + (*s.QRCode)[4:])
	w := callHandler(t, StartStudentSession, http.MethodPost, "/sessions/start", "/sessions/start",
		`{"qr_code":"`+code+`","latitude":-8.5,"longitude":115.2}`, stuAs(ins.ID))
	if w.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.Where("student_id = ? AND check_out_time IS NULL", s.ID).First(&got)
	if got.MeetingNumber != 3 || got.Source != "instructor" || got.InstructorID != ins.ID ||
		got.AssignedInstructorID == nil || *got.AssignedInstructorID != ins.ID || got.Latitude != -8.5 {
		t.Fatalf("opened session: %+v", got)
	}
	// The plan's explicit material wins over the curriculum position (3).
	if got.MaterialID == nil || *got.MaterialID != mats[0].ID || got.MaterialNote != "ulang materi 1" {
		t.Fatalf("material: %v %q", got.MaterialID, got.MaterialNote)
	}
	if p := stuPlan(t, db, today.ID); p.Status != "completed" {
		t.Fatalf("today's lesson: %s", p.Status)
	}
	if p := stuPlan(t, db, tomorrow.ID); p.Status != "planned" {
		t.Fatalf("tomorrow's lesson was completed too: %s", p.Status)
	}
	if msgs := stuMessages(t, db, NotifySessionStarted); len(msgs) != 1 {
		t.Fatalf("session-started message: %+v", msgs)
	}
}

func TestStuStartStudentSessionSubstituteAndCurriculumFallback(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	sub := seedInstructor(t, db, "sub")
	course := stuSeedCourse(t, db, "Komputer", models.QuotaUnitMeetings)
	mats := stuSeedCurriculum(t, db, course.ID, "Pengenalan", "Mengetik")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&s).Update("course_id", course.ID)
	w := callHandler(t, StartStudentSession, http.MethodPost, "/sessions/start", "/sessions/start",
		fmt.Sprintf(`{"student_id":%d,"confirm_substitute":true}`, s.ID), stuAs(sub.ID))
	if w.Code != http.StatusCreated {
		t.Fatalf("substitute start: %d %s", w.Code, w.Body.String())
	}
	data := decodeJSON(t, w)["data"].(map[string]interface{})
	if data["instructor_id"] != float64(sub.ID) || data["assigned_instructor_id"] != float64(ins.ID) ||
		data["student"].(map[string]interface{})["name"] != "Ani" {
		t.Fatalf("substitute session: %v", data)
	}
	// No plan today: the first meeting draws the first curriculum item.
	if data["material_id"] != float64(mats[0].ID) || data["meeting_number"] != 1.0 {
		t.Fatalf("curriculum fallback: %v", data)
	}
}

func TestStuStartStudentSessionInsertFailures(t *testing.T) {
	setup := func(t *testing.T) (*gorm.DB, models.User, models.Student) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		return db, ins, seedStudent(t, db, "Ani", ins.ID, 10)
	}
	t.Run("concurrent second open session", func(t *testing.T) {
		db, ins, s := setup(t)
		stuDuplicateOpenSession(t, db)
		w := callHandler(t, StartStudentSession, http.MethodPost, "/s", "/s", fmt.Sprintf(`{"student_id":%d}`, s.ID), stuAs(ins.ID))
		if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "masih punya sesi yang sedang berjalan") {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("other insert failure", func(t *testing.T) {
		db, ins, s := setup(t)
		stuFailWhen(t, db, "create", stuOnTable("student_sessions"))
		w := callHandler(t, StartStudentSession, http.MethodPost, "/s", "/s", fmt.Sprintf(`{"student_id":%d}`, s.ID), stuAs(ins.ID))
		if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Sesi belum dimulai. Coba lagi sebentar lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
}

// A substitute scanning a student who opened the lesson from their own page
// takes that session over instead of opening a second one, which used to
// deduct the lesson twice.
func TestStuStartStudentSessionAdoptsAStudentOpenedSession(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	sub := seedInstructor(t, db, "sub")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	open := stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-10*time.Minute), nil, 0)
	db.Model(&open).Update("source", "student")

	w := callHandler(t, StartStudentSession, http.MethodPost, "/s", "/s",
		fmt.Sprintf(`{"student_id":%d,"confirm_substitute":true}`, s.ID), stuAs(sub.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("adopt: %d %s", w.Code, w.Body.String())
	}
	if data := decodeJSON(t, w)["data"].(map[string]interface{}); data["id"] != float64(open.ID) || data["instructor_id"] != float64(sub.ID) {
		t.Fatalf("adopted session: %v", data)
	}
	var n int64
	db.Model(&models.StudentSession{}).Where("student_id = ? AND check_out_time IS NULL", s.ID).Count(&n)
	if n != 1 {
		t.Fatalf("open sessions for the student: %d", n)
	}
}

func TestStuStartStudentSessionRefusesAColleaguesOpenSession(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	sub := seedInstructor(t, db, "sub")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	open := stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-10*time.Minute), nil, 0)

	w := callHandler(t, StartStudentSession, http.MethodPost, "/s", "/s",
		fmt.Sprintf(`{"student_id":%d,"confirm_substitute":true}`, s.ID), stuAs(sub.ID))
	if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "instruktur lain") {
		t.Fatalf("colleague's session: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.First(&got, open.ID)
	if got.InstructorID != ins.ID {
		t.Fatalf("session moved to the substitute: %+v", got)
	}
	var n int64
	db.Model(&models.StudentSession{}).Count(&n)
	if n != 1 {
		t.Fatalf("a second session was opened: %d rows", n)
	}
}

// Starting the morning lesson used to complete the afternoon one too.
func TestStuStartStudentSessionCompletesOnlyTheEarliestLesson(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	afternoon := stuSeedPlan(t, db, s.ID, ins.ID, 0, "14:00", "15:00", "planned")
	morning := stuSeedPlan(t, db, s.ID, ins.ID, 0, "08:00", "09:00", "planned")
	w := callHandler(t, StartStudentSession, http.MethodPost, "/s", "/s", fmt.Sprintf(`{"student_id":%d}`, s.ID), stuAs(ins.ID))
	if w.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	if p := stuPlan(t, db, morning.ID); p.Status != "completed" {
		t.Fatalf("morning lesson: %s", p.Status)
	}
	if p := stuPlan(t, db, afternoon.ID); p.Status != "planned" {
		t.Fatalf("afternoon lesson: %s", p.Status)
	}
}

// ==================== EndStudentSession ====================

func stuEnd(t *testing.T, as uint, body string) *httptest.ResponseRecorder {
	t.Helper()
	return callHandler(t, EndStudentSession, http.MethodPost, "/sessions/end", "/sessions/end", body, stuAs(as))
}

func TestStuEndStudentSessionDeductsHours(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	open := stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-3*time.Hour), nil, 0)
	stuEnableNotify(t, db, NotifySessionDone)

	if w := stuEnd(t, ins.ID, `{"session_id":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := stuEnd(t, ins.ID, `{"session_id":999}`); w.Code != http.StatusNotFound {
		t.Fatalf("unknown session: %d", w.Code)
	}
	base := time.Now().Truncate(time.Second)
	bad := fmt.Sprintf(`{"session_id":%d,"custom_check_in_time":%q,"custom_check_out_time":%q}`, open.ID,
		base.Format(time.RFC3339), base.Add(-time.Hour).Format(time.RFC3339))
	if w := stuEnd(t, ins.ID, bad); w.Code != http.StatusBadRequest || stuErrorText(t, w) != ErrCheckOutNotAfterCheckIn.Error() {
		t.Fatalf("inverted custom times: %d %s", w.Code, w.Body.String())
	}

	body := fmt.Sprintf(`{"session_id":%d,"notes":"parkir","custom_check_in_time":%q,"custom_check_out_time":%q}`, open.ID,
		base.Add(-2*time.Hour-time.Minute).Format(time.RFC3339), base.Add(-time.Minute).Format(time.RFC3339))
	w := stuEnd(t, ins.ID, body)
	if w.Code != http.StatusOK {
		t.Fatalf("end: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.First(&got, open.ID)
	if got.CheckOutTime == nil || got.DeductedHours != 2 || got.Notes != "parkir" ||
		!got.CheckInTime.Equal(base.Add(-2*time.Hour-time.Minute)) {
		t.Fatalf("closed session: %+v", got)
	}
	if st := stuReload(t, db, s.ID); st.RemainingQuotaHours != 8 || !st.IsActive {
		t.Fatalf("student after the lesson: %+v", st)
	}
	if msgs := stuMessages(t, db, NotifySessionDone); len(msgs) != 1 || !strings.Contains(msgs[0].Content, "Ani") {
		t.Fatalf("session-done message: %+v", msgs)
	}
	// A double-submitted close finds nothing open any more.
	if w := stuEnd(t, ins.ID, fmt.Sprintf(`{"session_id":%d}`, open.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("second close: %d", w.Code)
	}
}

// The deduction is capped at the balance, and an emptied balance archives
// the student; a meetings student pays one meeting however long it ran.
func TestStuEndStudentSessionCapsAndCountsMeetings(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	low := seedStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&low).Update("remaining_quota_hours", 0.25)
	open := stuSeedSession(t, db, low.ID, ins.ID, time.Now().Add(-time.Hour), nil, 0)
	if w := stuEnd(t, ins.ID, fmt.Sprintf(`{"student_id":%d}`, low.ID)); w.Code != http.StatusOK {
		t.Fatalf("end: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.First(&got, open.ID)
	if st := stuReload(t, db, low.ID); got.DeductedHours != 0.25 || st.RemainingQuotaHours != 0 || st.IsActive {
		t.Fatalf("capped deduction %v, student %+v", got.DeductedHours, st)
	}

	sewing := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	m := seedStudent(t, db, "Budi", ins.ID, 5)
	db.Model(&m).Update("course_id", sewing.ID)
	long := stuSeedSession(t, db, m.ID, ins.ID, time.Now().Add(-3*time.Hour), nil, 0)
	if w := stuEnd(t, ins.ID, fmt.Sprintf(`{"session_id":%d}`, long.ID)); w.Code != http.StatusOK {
		t.Fatalf("end meetings: %d %s", w.Code, w.Body.String())
	}
	var meeting models.StudentSession
	db.First(&meeting, long.ID)
	if st := stuReload(t, db, m.ID); meeting.DeductedHours != 1 || st.RemainingQuotaHours != 4 {
		t.Fatalf("meetings deduction %v, remaining %v", meeting.DeductedHours, st.RemainingQuotaHours)
	}
}

func TestStuEndStudentSessionClaimPath(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	sub := seedInstructor(t, db, "sub")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	b := seedStudent(t, db, "Budi", ins.ID, 10)
	studentOpened := stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-time.Hour), nil, 0)
	db.Model(&studentOpened).Updates(map[string]interface{}{"source": "student", "assigned_instructor_id": ins.ID})
	colleagues := stuSeedSession(t, db, b.ID, ins.ID, time.Now().Add(-time.Hour), nil, 0)

	// No explicit target: never hand the substitute a stranger's lesson.
	if w := stuEnd(t, sub.ID, `{"notes":"x"}`); w.Code != http.StatusNotFound {
		t.Fatalf("untargeted claim: %d %s", w.Code, w.Body.String())
	}
	// An instructor-opened session stays the colleague's.
	if w := stuEnd(t, sub.ID, fmt.Sprintf(`{"session_id":%d}`, colleagues.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("claiming a colleague's own session: %d", w.Code)
	}
	if w := stuEnd(t, sub.ID, fmt.Sprintf(`{"session_id":%d,"student_id":%d}`, studentOpened.ID, s.ID)); w.Code != http.StatusOK {
		t.Fatalf("claim: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.First(&got, studentOpened.ID)
	if got.CheckOutTime == nil || got.InstructorID != sub.ID || got.AssignedInstructorID == nil || *got.AssignedInstructorID != ins.ID {
		t.Fatalf("claimed session: %+v", got)
	}
	var untouched models.StudentSession
	db.First(&untouched, colleagues.ID)
	if untouched.CheckOutTime != nil {
		t.Fatal("the colleague's session was closed")
	}
}

func TestStuEndStudentSessionFailures(t *testing.T) {
	setup := func(t *testing.T) (*gorm.DB, models.User, models.Student, models.StudentSession) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		s := seedStudent(t, db, "Ani", ins.ID, 10)
		return db, ins, s, stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-time.Hour), nil, 0)
	}
	t.Run("student gone", func(t *testing.T) {
		db, ins, s, open := setup(t)
		db.Exec("DELETE FROM students WHERE id = ?", s.ID)
		if w := stuEnd(t, ins.ID, fmt.Sprintf(`{"session_id":%d}`, open.ID)); w.Code != http.StatusNotFound ||
			stuErrorText(t, w) != "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("closed by another request meanwhile", func(t *testing.T) {
		db, ins, s, open := setup(t)
		stuMeanwhile(t, db, stuOnTable("students"), func() {
			stuDB().Exec("UPDATE student_sessions SET check_out_time = ?, deducted_hours = 1 WHERE id = ?", time.Now(), open.ID)
		})
		w := stuEnd(t, ins.ID, fmt.Sprintf(`{"session_id":%d}`, open.ID))
		if w.Code != http.StatusConflict || stuErrorText(t, w) != "Sesi ini sudah selesai." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		if st := stuReload(t, db, s.ID); st.RemainingQuotaHours != 10 {
			t.Fatalf("the lost double-submit deducted again: %v", st.RemainingQuotaHours)
		}
	})
	failures := []struct {
		name, op string
		match    func() func(*gorm.DB) bool
	}{
		{"locked read", "query", func() func(*gorm.DB) bool { return stuNth(2, stuOnTable("students")) }},
		{"session write", "update", func() func(*gorm.DB) bool { return stuOnTable("student_sessions") }},
		{"balance write", "update", func() func(*gorm.DB) bool { return stuOnTable("students") }},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			db, ins, s, open := setup(t)
			stuFailWhen(t, db, tc.op, tc.match())
			w := stuEnd(t, ins.ID, fmt.Sprintf(`{"session_id":%d}`, open.ID))
			if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Sesi belum bisa diselesaikan. Coba lagi sebentar lagi." {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
			var got models.StudentSession
			db.First(&got, open.ID)
			if st := stuReload(t, db, s.ID); got.CheckOutTime != nil || st.RemainingQuotaHours != 10 {
				t.Fatalf("a failed close half-applied: session %+v balance %v", got.CheckOutTime, st.RemainingQuotaHours)
			}
		})
	}
}

// ==================== GetActiveStudentSession ====================

func TestStuGetActiveStudentSession(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	get := func() *httptest.ResponseRecorder {
		return callHandler(t, GetActiveStudentSession, http.MethodGet, "/active", "/active", "", stuAs(ins.ID))
	}
	if w := get(); w.Code != http.StatusOK || w.Body.String() != `{"data":null}` {
		t.Fatalf("no session: %d %s", w.Code, w.Body.String())
	}
	stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-90*time.Minute), nil, 0)
	w := get()
	got := decodeJSON(t, w)
	if w.Code != http.StatusOK || got["active_hours"].(float64) < 1.49 || got["data"].(map[string]interface{})["student"].(map[string]interface{})["name"] != "Ani" {
		t.Fatalf("open session: %d %v", w.Code, got)
	}
	stuFailWhen(t, db, "query", stuOnTable("student_sessions"))
	if w := get(); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}

// ==================== GetLearningPlans / UpdateLearningPlan ====================

func TestStuInstructorGetLearningPlans(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	other := seedInstructor(t, db, "other")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	o := seedStudent(t, db, "Budi", other.ID, 10)
	today := stuSeedPlan(t, db, s.ID, ins.ID, 0, "09:00", "10:00", "planned")
	later := stuSeedPlan(t, db, s.ID, ins.ID, 40, "09:00", "10:00", "planned")
	stuSeedPlan(t, db, o.ID, other.ID, 0, "09:00", "10:00", "planned")
	ids := func(path string) string {
		t.Helper()
		w := callHandler(t, GetLearningPlans, http.MethodGet, "/plans", path, "", stuAs(ins.ID))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		var out []uint
		for _, row := range decodeJSON(t, w)["data"].([]interface{}) {
			out = append(out, uint(row.(map[string]interface{})["id"].(float64)))
		}
		return fmt.Sprint(out)
	}
	want1, want2 := fmt.Sprint([]uint{today.ID}), fmt.Sprint([]uint{today.ID, later.ID})
	if got := ids("/plans"); got != want1 {
		t.Errorf("month = %s", got)
	}
	if got := ids("/plans?period=week"); got != want1 {
		t.Errorf("week = %s", got)
	}
	if got := ids("/plans?start_date=" + stuDate(0) + "&end_date=" + stuDate(40)); got != want2 {
		t.Errorf("range = %s", got)
	}
	if got := ids("/plans?start_date=bad&end_date=bad"); got != want1 {
		t.Errorf("unparseable range = %s", got)
	}
	stuFailWhen(t, db, "query", stuOnTable("learning_plans"))
	if w := callHandler(t, GetLearningPlans, http.MethodGet, "/plans", "/plans", "", stuAs(ins.ID)); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}

func TestStuInstructorUpdateLearningPlan(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	other := seedInstructor(t, db, "other")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	course := stuSeedCourse(t, db, "Mengemudi", models.QuotaUnitHours)
	db.Model(&models.Student{}).Where("id = ?", s.ID).Update("course_id", course.ID)
	materials := stuSeedCurriculum(t, db, course.ID, "Dasar", "Parkir")
	p := stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:00", "planned")
	put := func(as uint, id uint, body string) *httptest.ResponseRecorder {
		return callHandler(t, UpdateLearningPlan, http.MethodPut, "/plans/:id", fmt.Sprintf("/plans/%d", id), body, stuAs(as))
	}
	if w := put(other.ID, p.ID, `{"status":"cancelled"}`); w.Code != http.StatusNotFound {
		t.Fatalf("another instructor's lesson: %d", w.Code)
	}
	if w := put(ins.ID, p.ID, `{"status":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := put(ins.ID, p.ID, `{"status":"completed"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("marking taught without a session: %d", w.Code)
	}
	if w := put(ins.ID, p.ID, `{}`); w.Code != http.StatusBadRequest || !strings.Contains(stuErrorText(t, w), "Belum ada perubahan") {
		t.Fatalf("empty edit: %d %s", w.Code, w.Body.String())
	}
	// Material only: the lesson stays planned.
	if w := put(ins.ID, p.ID, fmt.Sprintf(`{"material_id":%d,"material_note":"parkir paralel"}`, materials[1].ID)); w.Code != http.StatusOK {
		t.Fatalf("material: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, p.ID); got.Status != "planned" || got.MaterialID == nil || *got.MaterialID != materials[1].ID || got.MaterialNote != "parkir paralel" {
		t.Fatalf("after planning material: %+v", got)
	}
	if w := put(ins.ID, p.ID, `{"status":"cancelled"}`); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, p.ID); got.Status != "cancelled" || got.MaterialNote != "parkir paralel" {
		t.Fatalf("after cancelling: %+v", got)
	}
	stuFailWhen(t, db, "update", stuOnTable("learning_plans"))
	if w := put(ins.ID, p.ID, `{"material_note":"x"}`); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed save: %d", w.Code)
	}
}

// A taught lesson cannot be cancelled: that would release its reservation
// while the session it produced still stands.
func TestStuInstructorUpdateLearningPlanRefusesCancellingATaughtLesson(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	p := stuSeedPlan(t, db, s.ID, ins.ID, 0, "09:00", "10:00", "completed")
	w := callHandler(t, UpdateLearningPlan, http.MethodPut, "/plans/:id", fmt.Sprintf("/plans/%d", p.ID), `{"status":"cancelled"}`, stuAs(ins.ID))
	if w.Code != http.StatusConflict {
		t.Fatalf("cancel a taught lesson: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, p.ID); got.Status != "completed" {
		t.Fatalf("status: %s", got.Status)
	}
}

// A manager's reschedule lands between the instructor's read and write. The
// instructor's material edit used to write the old date and time back.
func TestStuInstructorUpdateLearningPlanKeepsAConcurrentReschedule(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	p := stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:00", "planned")
	stuBeforeFirstUpdate(t, db, "learning_plans", func(tx *gorm.DB) {
		tx.Exec("UPDATE learning_plans SET start_time = '13:00', end_time = '14:00' WHERE id = ?", p.ID)
	})
	w := callHandler(t, UpdateLearningPlan, http.MethodPut, "/plans/:id", fmt.Sprintf("/plans/%d", p.ID), `{"material_note":"parkir"}`, stuAs(ins.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("material edit: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, p.ID); got.StartTime != "13:00" || got.EndTime != "14:00" || got.MaterialNote != "parkir" {
		t.Fatalf("after the edit: %+v", got)
	}
}

// A manager cancels the lesson between the instructor's read and write; the
// instructor's cancel then finds nothing planned to cancel.
func TestStuInstructorUpdateLearningPlanCancelRace(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	p := stuSeedPlan(t, db, s.ID, ins.ID, 0, "09:00", "10:00", "planned")
	stuBeforeFirstUpdate(t, db, "learning_plans", func(tx *gorm.DB) {
		tx.Exec("UPDATE learning_plans SET status = 'completed' WHERE id = ?", p.ID)
	})
	w := callHandler(t, UpdateLearningPlan, http.MethodPut, "/plans/:id", fmt.Sprintf("/plans/%d", p.ID), `{"status":"cancelled"}`, stuAs(ins.ID))
	if w.Code != http.StatusConflict {
		t.Fatalf("cancel race: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, p.ID); got.Status != "completed" {
		t.Fatalf("status: %s", got.Status)
	}
}

// ==================== GetQuotaPresets ====================

func TestStuGetQuotaPresets(t *testing.T) {
	db := newTestDB(t)
	get := func() string {
		w := callHandler(t, GetQuotaPresets, http.MethodGet, "/presets", "/presets", "", stuAs(1))
		if w.Code != http.StatusOK {
			t.Fatalf("presets: %d", w.Code)
		}
		return fmt.Sprint(decodeJSON(t, w)["presets"])
	}
	if got := get(); got != "[8 10]" {
		t.Fatalf("default presets = %s", got)
	}
	db.Create(&models.SystemSettings{SettingKey: models.SettingQuotaPresetOptions, SettingValue: "8, 12 ,16"})
	if got := get(); got != "[8 12 16]" {
		t.Fatalf("stored presets = %s", got)
	}
}
