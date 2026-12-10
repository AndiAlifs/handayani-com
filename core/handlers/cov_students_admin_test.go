package handlers

// Manager-side student handlers in admin_students.go: create, list, edit,
// move, quota, archive, session history, the instructor roster and load,
// the Excel export and the force-close of a stuck session.

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

func stuAdmin(t *testing.T, h gin.HandlerFunc, method, route, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return callHandler(t, h, method, route, path, body, stuManager)
}

func stuErrorText(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	msg, _ := decodeJSON(t, w)["error"].(string)
	return msg
}

func stuCountStudents(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	db.Model(&models.Student{}).Count(&n)
	return n
}

func stuCountPlans(t *testing.T, db *gorm.DB, studentID uint) int64 {
	t.Helper()
	var n int64
	db.Model(&models.LearningPlan{}).Where("student_id = ?", studentID).Count(&n)
	return n
}

// ==================== AdminCreateStudent ====================

func TestStuAdminCreateStudentRejectsBadInput(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	manager := models.User{Username: "boss", Role: "manager"}
	db.Create(&manager)
	day := stuDate(3)
	base := func(extra string) string {
		return fmt.Sprintf(`{"name":"Ani","instructor_id":%d,"total_quota_hours":2,"whatsapp":"081234567890","gender":"male"%s}`, ins.ID, extra)
	}
	cases := []struct {
		name, body string
		code       int
		want       string
	}{
		{"missing fields", `{"name":"Ani"}`, http.StatusBadRequest, "Pilih instruktur terlebih dahulu."},
		{"unknown gender", strings.Replace(base(""), `"male"`, `"other"`, 1), http.StatusBadRequest, "jenis kelamin"},
		{"not an instructor", fmt.Sprintf(`{"name":"Ani","instructor_id":%d,"total_quota_hours":2,"whatsapp":"081234567890","gender":"male"}`, manager.ID),
			http.StatusBadRequest, "Instruktur tidak ditemukan"},
		{"date not YYYY-MM-DD", base(`,"initial_schedule_date":"03/12/2026","initial_start_time":"09:00","initial_end_time":"10:00"`),
			http.StatusBadRequest, "Tanggal jadwal pertama"},
		{"start not HH:MM", base(fmt.Sprintf(`,"initial_schedule_date":%q,"initial_start_time":"9am","initial_end_time":"10:00"`, day)),
			http.StatusBadRequest, "Jam mulai jadwal pertama"},
		{"end not HH:MM", base(fmt.Sprintf(`,"initial_schedule_date":%q,"initial_start_time":"09:00","initial_end_time":"late"`, day)),
			http.StatusBadRequest, "Jam selesai jadwal pertama"},
		{"end before start", base(fmt.Sprintf(`,"initial_schedule_date":%q,"initial_start_time":"10:00","initial_end_time":"09:00"`, day)),
			http.StatusBadRequest, "Jam selesai jadwal pertama"},
		{"lesson longer than the quota", base(fmt.Sprintf(`,"initial_schedule_date":%q,"initial_start_time":"09:00","initial_end_time":"12:00"`, day)),
			http.StatusConflict, "Kuota murid tidak cukup"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", tc.body)
			if w.Code != tc.code || !strings.Contains(stuErrorText(t, w), tc.want) {
				t.Fatalf("got %d %s; want %d containing %q", w.Code, w.Body.String(), tc.code, tc.want)
			}
		})
	}
	// The quota refusal says how much was asked for and how much there is.
	w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", cases[len(cases)-1].body)
	got := decodeJSON(t, w)
	if got["available_hours"] != 2.0 || got["requested_hours"] != 3.0 {
		t.Fatalf("quota refusal body: %v", got)
	}
	if n := stuCountStudents(t, db); n != 0 {
		t.Fatalf("a refused request created %d students", n)
	}
}

func TestStuAdminCreateStudentBooksFirstLessonAndGreets(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	stuEnableNotify(t, db, NotifyWelcome)
	day := stuDate(5)
	body := fmt.Sprintf(`{"name":"Ani Lestari","instructor_id":%d,"total_quota_hours":10.456,"whatsapp":"0812-3456-7890",
		"gender":"female","meeting_point":"Pasar","initial_schedule_date":%q,"initial_start_time":"09:00","initial_end_time":"10:30"}`, ins.ID, day)

	w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	data := decodeJSON(t, w)["data"].(map[string]interface{})
	if data["instructor"].(map[string]interface{})["username"] != "ins" {
		t.Fatalf("the response does not carry the instructor: %v", data)
	}
	var s models.Student
	if err := db.Where("name = ?", "Ani Lestari").First(&s).Error; err != nil {
		t.Fatal(err)
	}
	if s.WhatsApp != "6281234567890" || s.TotalQuotaHours != 10.46 || s.RemainingQuotaHours != 10.46 ||
		!s.IsActive || s.Gender != "female" || s.MeetingPoint != "Pasar" {
		t.Fatalf("stored student: %+v", s)
	}
	if s.PublicToken == nil || *s.PublicToken == "" || s.QRCode == nil || *s.QRCode == "" {
		t.Fatalf("the student was created without page token or QR code: %+v", s)
	}
	var plans []models.LearningPlan
	db.Where("student_id = ?", s.ID).Find(&plans)
	if len(plans) != 1 || plans[0].StartTime != "09:00" || plans[0].EndTime != "10:30" ||
		plans[0].Status != "planned" || lessonDay(plans[0]) != day || plans[0].InstructorID != ins.ID {
		t.Fatalf("first lesson: %+v", plans)
	}
	msgs := stuMessages(t, db, NotifyWelcome)
	if len(msgs) != 1 || msgs[0].MessageType != "image" || msgs[0].ChatID != "6281234567890@c.us" {
		t.Fatalf("welcome message: %+v", msgs)
	}
}

// A meetings-based student is charged one meeting for the first lesson,
// however long it is; without a first lesson nothing is booked.
func TestStuAdminCreateStudentCostsFirstLessonInMeetings(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	course := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	body := fmt.Sprintf(`{"name":"Budi","instructor_id":%d,"total_quota_hours":1,"whatsapp":"6281100000001","gender":"male",
		"course_id":%d,"initial_schedule_date":%q,"initial_start_time":"09:00","initial_end_time":"12:00"}`, ins.ID, course.ID, stuDate(2))
	if w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", body); w.Code != http.StatusCreated {
		t.Fatalf("a three-hour lesson for a one-meeting student: %d %s", w.Code, w.Body.String())
	}
	noLesson := fmt.Sprintf(`{"name":"Citra","instructor_id":%d,"total_quota_hours":4,"whatsapp":"6282200000002","gender":"female"}`, ins.ID)
	w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", noLesson)
	if w.Code != http.StatusCreated {
		t.Fatalf("create without a lesson: %d %s", w.Code, w.Body.String())
	}
	var citra models.Student
	db.Where("name = ?", "Citra").First(&citra)
	if n := stuCountPlans(t, db, citra.ID); n != 0 {
		t.Fatalf("a student created without a first lesson has %d lessons", n)
	}
	// Welcome is off by default: nothing queued.
	if msgs := stuMessages(t, db, NotifyWelcome); len(msgs) != 0 {
		t.Fatalf("a disabled welcome was queued: %+v", msgs)
	}
}

func TestStuAdminCreateStudentRefusesClashingFirstLesson(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	other := seedStudent(t, db, "Dewi", ins.ID, 10)
	stuSeedPlan(t, db, other.ID, ins.ID, 4, "09:00", "10:00", "planned")
	body := fmt.Sprintf(`{"name":"Eko","instructor_id":%d,"total_quota_hours":5,"whatsapp":"6283300000003","gender":"male",
		"initial_schedule_date":%q,"initial_start_time":"09:30","initial_end_time":"10:30"}`, ins.ID, stuDate(4))
	w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", body)
	if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "Instruktur sudah mengajar Dewi") {
		t.Fatalf("clashing first lesson: %d %s", w.Code, w.Body.String())
	}
	if n := stuCountStudents(t, db); n != 1 {
		t.Fatalf("the refused student was created anyway (%d students)", n)
	}
}

func TestStuAdminCreateStudentFailures(t *testing.T) {
	body := func(insID uint) string {
		return fmt.Sprintf(`{"name":"Fajar","instructor_id":%d,"total_quota_hours":5,"whatsapp":"6284400000004","gender":"male",
			"initial_schedule_date":%q,"initial_start_time":"09:00","initial_end_time":"10:00"}`, insID, stuDate(6))
	}
	t.Run("no entropy for the tokens", func(t *testing.T) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		stuBreakRand(t, 0)
		w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", body(ins.ID))
		if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Murid belum tersimpan karena kode QR-nya tidak bisa dibuat. Coba lagi sebentar lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("student insert fails", func(t *testing.T) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		stuFailWhen(t, db, "create", stuOnTable("students"))
		w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", body(ins.ID))
		if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Murid belum tersimpan. Coba lagi sebentar lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	// The student and the first lesson are one transaction: a failed lesson
	// insert must not leave the student behind without it.
	t.Run("lesson insert fails", func(t *testing.T) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		stuFailWhen(t, db, "create", stuOnTable("learning_plans"))
		w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", body(ins.ID))
		if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Murid belum tersimpan. Coba lagi sebentar lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		if n := stuCountStudents(t, db); n != 0 {
			t.Fatalf("the student survived its failed first lesson (%d rows)", n)
		}
	})
}

// ==================== AdminGetStudents ====================

func TestStuAdminGetStudentsFilters(t *testing.T) {
	db := newTestDB(t)
	a := seedInstructor(t, db, "insa")
	b := seedInstructor(t, db, "insb")
	seedStudent(t, db, "Ani", a.ID, 10)
	budi := seedStudent(t, db, "Budi", a.ID, 10)
	db.Model(&budi).Update("is_active", false)
	citra := seedStudent(t, db, "Citra", b.ID, 10)

	names := func(path string) []string {
		t.Helper()
		w := stuAdmin(t, AdminGetStudents, http.MethodGet, "/students", path, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		var out []string
		for _, row := range decodeJSON(t, w)["data"].([]interface{}) {
			out = append(out, row.(map[string]interface{})["name"].(string))
		}
		return out
	}
	has := func(got []string, want ...string) bool {
		if len(got) != len(want) {
			return false
		}
		for _, w := range want {
			found := false
			for _, g := range got {
				found = found || g == w
			}
			if !found {
				return false
			}
		}
		return true
	}
	checks := map[string][]string{
		"/students": {"Ani", "Budi", "Citra"},
		fmt.Sprintf("/students?instructor_id=%d", a.ID): {"Ani", "Budi"},
		"/students?is_active=true":                      {"Ani", "Citra"},
		"/students?is_active=false":                     {"Budi"},
		"/students?q=itr":                               {"Citra"},
		"/students?q=" + citra.WhatsApp[3:]:             {"Citra"},
		// The search's OR stays inside its own parentheses.
		fmt.Sprintf("/students?instructor_id=%d&q=itr", a.ID): {},
	}
	for path, want := range checks {
		if got := names(path); !has(got, want...) {
			t.Errorf("%s = %v; want %v", path, got, want)
		}
	}

	stuFailWhen(t, db, "query", stuOnTable("students"))
	if w := stuAdmin(t, AdminGetStudents, http.MethodGet, "/students", "/students", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d %s", w.Code, w.Body.String())
	}
}

// ==================== AdminUpdateStudent ====================

func TestStuAdminUpdateStudentProfile(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	other := seedInstructor(t, db, "other")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	put := func(id, body string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminUpdateStudent, http.MethodPut, "/students/:id", "/students/"+id, body)
	}
	id := fmt.Sprint(s.ID)

	if w := put("abc", `{}`); w.Code != http.StatusNotFound {
		t.Fatalf("non-numeric id: %d", w.Code)
	}
	if w := put(id, `{"name":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := put("999", `{"name":"X"}`); w.Code != http.StatusNotFound || stuErrorText(t, w) != "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi." {
		t.Fatalf("missing student: %d %s", w.Code, w.Body.String())
	}
	if w := put(id, `{"instructor_id":99999}`); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown instructor: %d %s", w.Code, w.Body.String())
	}

	// A session closing while the form was open deducts quota, and a move
	// saved meanwhile changes the instructor: the profile save keeps both.
	stuMeanwhile(t, db, stuOnTable("students"), func() {
		stuDB().Exec("UPDATE students SET remaining_quota_hours = 7.5, instructor_id = ? WHERE id = ?", other.ID, s.ID)
	})
	w := put(id, `{"name":"Ani Baru","whatsapp":"0812 9999 0000","gender":"female","meeting_point":"Terminal"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("profile save: %d %s", w.Code, w.Body.String())
	}
	got := stuReload(t, db, s.ID)
	if got.Name != "Ani Baru" || got.WhatsApp != "6281299990000" || got.Gender != "female" || got.MeetingPoint != "Terminal" {
		t.Fatalf("profile not saved: %+v", got)
	}
	if got.RemainingQuotaHours != 7.5 || got.InstructorID != other.ID {
		t.Fatalf("the save wrote back stale balance or instructor: %+v", got)
	}

	// An unknown gender keeps the old one, and a meeting_point that was not
	// sent is kept too (it used to be wiped by any partial save).
	if w := put(id, `{"gender":"robot"}`); w.Code != http.StatusOK {
		t.Fatalf("second save: %d", w.Code)
	}
	if got := stuReload(t, db, s.ID); got.Gender != "female" || got.MeetingPoint != "Terminal" || got.Name != "Ani Baru" {
		t.Fatalf("partial save: %+v", got)
	}
	// An empty string still clears it.
	if w := put(id, `{"meeting_point":""}`); w.Code != http.StatusOK {
		t.Fatalf("clear meeting point: %d", w.Code)
	}
	if got := stuReload(t, db, s.ID); got.MeetingPoint != "" {
		t.Fatalf("meeting point not cleared: %+v", got)
	}
}

func TestStuAdminUpdateStudentCourseUnitRule(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	driving := stuSeedCourse(t, db, "Mengemudi", models.QuotaUnitHours)
	sewing := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&s).Update("course_id", driving.ID)
	put := func(body string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminUpdateStudent, http.MethodPut, "/students/:id", fmt.Sprintf("/students/%d", s.ID), body)
	}

	w := put(fmt.Sprintf(`{"course_id":%d}`, sewing.ID))
	if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "satuan kuota") {
		t.Fatalf("hours to meetings for an active student: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.CourseID == nil || *got.CourseID != driving.ID {
		t.Fatalf("the refused course change was saved: %+v", got.CourseID)
	}
	// 0 is the explicit "no course"; no course is hours, so the unit holds.
	if w := put(`{"course_id":0}`); w.Code != http.StatusOK {
		t.Fatalf("unassign: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.CourseID != nil {
		t.Fatalf("course not unassigned: %v", *got.CourseID)
	}
	// An archived student may change unit; their balance is re-entered later.
	db.Model(&models.Student{}).Where("id = ?", s.ID).Update("is_active", false)
	if w := put(fmt.Sprintf(`{"course_id":%d}`, sewing.ID)); w.Code != http.StatusOK {
		t.Fatalf("archived student course change: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.CourseID == nil || *got.CourseID != sewing.ID {
		t.Fatalf("course not saved: %+v", got.CourseID)
	}
}

func TestStuAdminUpdateStudentMovesUpcomingLessons(t *testing.T) {
	db := newTestDB(t)
	a := seedInstructor(t, db, "insa")
	b := seedInstructor(t, db, "insb")
	s := seedStudent(t, db, "Ani", a.ID, 20)
	missed := stuSeedPlan(t, db, s.ID, a.ID, -1, "09:00", "10:00", "planned")
	upcoming := stuSeedPlan(t, db, s.ID, a.ID, 1, "09:00", "10:00", "planned")
	cancelled := stuSeedPlan(t, db, s.ID, a.ID, 2, "09:00", "10:00", "cancelled")

	w := stuAdmin(t, AdminUpdateStudent, http.MethodPut, "/students/:id", fmt.Sprintf("/students/%d", s.ID),
		fmt.Sprintf(`{"instructor_id":%d}`, b.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("move: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.InstructorID != b.ID {
		t.Fatalf("student not moved: %d", got.InstructorID)
	}
	owner := func(id uint) uint {
		var p models.LearningPlan
		db.First(&p, id)
		return p.InstructorID
	}
	if owner(upcoming.ID) != b.ID || owner(missed.ID) != a.ID || owner(cancelled.ID) != a.ID {
		t.Fatalf("lessons after the move: upcoming %d missed %d cancelled %d", owner(upcoming.ID), owner(missed.ID), owner(cancelled.ID))
	}
	// Sending the instructor they already have moves nothing.
	if w := stuAdmin(t, AdminUpdateStudent, http.MethodPut, "/students/:id", fmt.Sprintf("/students/%d", s.ID),
		fmt.Sprintf(`{"instructor_id":%d}`, b.ID)); w.Code != http.StatusOK {
		t.Fatalf("same instructor: %d %s", w.Code, w.Body.String())
	}
}

func TestStuAdminUpdateStudentMoveRefusals(t *testing.T) {
	setup := func(t *testing.T) (*gorm.DB, models.User, models.User, models.Student) {
		db := newTestDB(t)
		a := seedInstructor(t, db, "insa")
		b := seedInstructor(t, db, "insb")
		s := seedStudent(t, db, "Ani", a.ID, 20)
		return db, a, b, s
	}
	move := func(t *testing.T, s models.Student, to uint) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminUpdateStudent, http.MethodPut, "/students/:id", fmt.Sprintf("/students/%d", s.ID),
			fmt.Sprintf(`{"instructor_id":%d}`, to))
	}
	t.Run("open session", func(t *testing.T) {
		db, a, b, s := setup(t)
		stuSeedSession(t, db, s.ID, a.ID, time.Now().Add(-time.Hour), nil, 0)
		w := move(t, s, b.ID)
		if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "sesi yang sedang berjalan") {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		if got := stuReload(t, db, s.ID); got.InstructorID != a.ID {
			t.Fatal("moved despite the open session")
		}
	})
	t.Run("new instructor busy", func(t *testing.T) {
		db, a, b, s := setup(t)
		other := seedStudent(t, db, "Budi", b.ID, 10)
		stuSeedPlan(t, db, s.ID, a.ID, 3, "09:00", "10:00", "planned")
		stuSeedPlan(t, db, other.ID, b.ID, 3, "09:30", "10:30", "planned")
		w := move(t, s, b.ID)
		if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "Instruktur baru sudah mengajar") {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		if got := decodeJSON(t, w)["conflicts"].([]interface{}); len(got) != 1 || got[0] != stuDate(3) {
			t.Fatalf("conflicts: %v", got)
		}
	})
	t.Run("moved meanwhile", func(t *testing.T) {
		db, _, b, s := setup(t)
		c := seedInstructor(t, db, "insc")
		stuMeanwhile(t, db, stuOnTable("students"), func() {
			stuDB().Exec("UPDATE students SET instructor_id = ? WHERE id = ?", c.ID, s.ID)
		})
		w := move(t, s, b.ID)
		if w.Code != http.StatusConflict || stuErrorText(t, w) != instructorChangedText {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		if got := stuReload(t, db, s.ID); got.InstructorID != c.ID {
			t.Fatalf("the concurrent move was overwritten: %d", got.InstructorID)
		}
	})
}

func TestStuAdminUpdateStudentFailures(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		match func() func(*gorm.DB) bool
		move  bool
		want  string
	}{
		{"fresh read under the lock", "query", func() func(*gorm.DB) bool { return stuNth(2, stuOnTable("students")) }, true, "Perubahan data murid belum tersimpan. Coba lagi sebentar lagi."},
		{"open-session check", "query", func() func(*gorm.DB) bool { return stuOnTable("student_sessions") }, true, "Perubahan data murid belum tersimpan. Coba lagi sebentar lagi."},
		{"upcoming lessons read", "query", func() func(*gorm.DB) bool { return stuNth(1, stuOnTable("learning_plans")) }, true, "Jadwal murid belum bisa diperiksa. Coba lagi sebentar lagi."},
		{"new instructor's calendar", "query", func() func(*gorm.DB) bool { return stuNth(2, stuOnTable("learning_plans")) }, true, "Jadwal instruktur belum bisa diperiksa. Coba lagi sebentar lagi."},
		{"instructor write", "update", func() func(*gorm.DB) bool { return stuNth(1, stuOnTable("students")) }, true, "Perubahan data murid belum tersimpan. Coba lagi sebentar lagi."},
		{"lessons write", "update", func() func(*gorm.DB) bool { return stuOnTable("learning_plans") }, true, "Perubahan data murid belum tersimpan. Coba lagi sebentar lagi."},
		{"profile write", "update", func() func(*gorm.DB) bool { return stuOnTable("students") }, false, "Perubahan data murid belum tersimpan. Coba lagi sebentar lagi."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := newTestDB(t)
			a := seedInstructor(t, db, "insa")
			b := seedInstructor(t, db, "insb")
			s := seedStudent(t, db, "Ani", a.ID, 20)
			stuSeedPlan(t, db, s.ID, a.ID, 2, "09:00", "10:00", "planned")
			stuFailWhen(t, db, tc.op, tc.match())
			body := `{"name":"Ani Baru"}`
			if tc.move {
				body = fmt.Sprintf(`{"instructor_id":%d}`, b.ID)
			}
			w := stuAdmin(t, AdminUpdateStudent, http.MethodPut, "/students/:id", fmt.Sprintf("/students/%d", s.ID), body)
			if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != tc.want {
				t.Fatalf("got %d %s; want 500 %q", w.Code, w.Body.String(), tc.want)
			}
			if got := stuReload(t, db, s.ID); got.InstructorID != a.ID || got.Name != "Ani" {
				t.Fatalf("a failed save changed the student: %+v", got)
			}
		})
	}
}

// ==================== AdminAdjustStudentQuota ====================

func TestStuAdminAdjustStudentQuota(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&s).Updates(map[string]interface{}{"remaining_quota_hours": 0, "is_active": false})
	put := func(id, body string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminAdjustStudentQuota, http.MethodPut, "/students/:id/quota", "/students/"+id+"/quota", body)
	}
	id := fmt.Sprint(s.ID)
	for name, tc := range map[string]struct {
		id, body string
		code     int
	}{
		"bad id":    {"x", `{"remaining_quota_hours":1}`, http.StatusNotFound},
		"missing":   {id, `{}`, http.StatusBadRequest},
		"negative":  {id, `{"remaining_quota_hours":-1}`, http.StatusBadRequest},
		"not found": {"999", `{"remaining_quota_hours":1}`, http.StatusNotFound},
	} {
		if w := put(tc.id, tc.body); w.Code != tc.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}

	// Above the total raises the total, and a positive balance reactivates.
	if w := put(id, `{"remaining_quota_hours":12.504}`); w.Code != http.StatusOK {
		t.Fatalf("adjust: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.RemainingQuotaHours != 12.5 || got.TotalQuotaHours != 12.5 || !got.IsActive {
		t.Fatalf("after adjust: %+v", got)
	}
	// An explicit zero is accepted and leaves the total alone.
	if w := put(id, `{"remaining_quota_hours":0}`); w.Code != http.StatusOK {
		t.Fatalf("zero: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.RemainingQuotaHours != 0 || got.TotalQuotaHours != 12.5 {
		t.Fatalf("after zero: %+v", got)
	}

	stuFailWhen(t, db, "update", stuOnTable("students"))
	if w := put(id, `{"remaining_quota_hours":3}`); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed save: %d %s", w.Code, w.Body.String())
	}
}

// ==================== AdminArchiveStudent ====================

func TestStuAdminArchiveStudent(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	post := func(id string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminArchiveStudent, http.MethodPost, "/students/:id/archive", "/students/"+id+"/archive", "")
	}
	if w := post("x"); w.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := post("999"); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	// A deduction made while the request ran survives: only the flag is written.
	stuMeanwhile(t, db, stuOnTable("students"), func() {
		stuDB().Exec("UPDATE students SET remaining_quota_hours = 4 WHERE id = ?", s.ID)
	})
	w := post(fmt.Sprint(s.ID))
	if w.Code != http.StatusOK || decodeJSON(t, w)["data"].(map[string]interface{})["is_active"] != false {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.IsActive || got.RemainingQuotaHours != 4 {
		t.Fatalf("after archive: %+v", got)
	}
	// One way only: archiving again does not bring them back.
	if w := post(fmt.Sprint(s.ID)); w.Code != http.StatusConflict {
		t.Fatalf("second archive: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.IsActive {
		t.Fatal("archive toggled the student back to active")
	}

	other := seedStudent(t, db, "Budi", ins.ID, 10)
	stuFailWhen(t, db, "update", stuOnTable("students"))
	if w := post(fmt.Sprint(other.ID)); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed archive: %d %s", w.Code, w.Body.String())
	}
}

// ==================== AdminReassignStudent ====================

func TestStuAdminReassignStudent(t *testing.T) {
	db := newTestDB(t)
	a := seedInstructor(t, db, "insa")
	b := seedInstructor(t, db, "insb")
	s := seedStudent(t, db, "Ani", a.ID, 10)
	upcoming := stuSeedPlan(t, db, s.ID, a.ID, 1, "09:00", "10:00", "planned")
	post := func(id, body string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminReassignStudent, http.MethodPost, "/students/:id/reassign", "/students/"+id+"/reassign", body)
	}
	id := fmt.Sprint(s.ID)
	if w := post("x", `{}`); w.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := post(id, `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("missing instructor: %d", w.Code)
	}
	if w := post(id, `{"instructor_id":99999}`); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown instructor: %d", w.Code)
	}
	if w := post("999", fmt.Sprintf(`{"instructor_id":%d}`, b.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("missing student: %d", w.Code)
	}
	// Already theirs: 200, nothing moves.
	if w := post(id, fmt.Sprintf(`{"instructor_id":%d}`, a.ID)); w.Code != http.StatusOK {
		t.Fatalf("same instructor: %d %s", w.Code, w.Body.String())
	}

	w := post(id, fmt.Sprintf(`{"instructor_id":%d}`, b.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("reassign: %d %s", w.Code, w.Body.String())
	}
	if data := decodeJSON(t, w)["data"].(map[string]interface{}); data["instructor"].(map[string]interface{})["username"] != "insb" {
		t.Fatalf("response instructor: %v", data["instructor"])
	}
	var p models.LearningPlan
	db.First(&p, upcoming.ID)
	if got := stuReload(t, db, s.ID); got.InstructorID != b.ID || p.InstructorID != b.ID {
		t.Fatalf("after reassign: student %d lesson %d", got.InstructorID, p.InstructorID)
	}

	// Refused by the open-session rule; nothing changes.
	stuSeedSession(t, db, s.ID, b.ID, time.Now(), nil, 0)
	if w := post(id, fmt.Sprintf(`{"instructor_id":%d}`, a.ID)); w.Code != http.StatusConflict {
		t.Fatalf("open session: %d %s", w.Code, w.Body.String())
	}
	db.Model(&models.StudentSession{}).Where("student_id = ?", s.ID).Update("check_out_time", time.Now())
	stuFailWhen(t, db, "update", stuOnTable("learning_plans"))
	w = post(id, fmt.Sprintf(`{"instructor_id":%d}`, a.ID))
	if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Murid belum dipindahkan. Coba lagi sebentar lagi." {
		t.Fatalf("failed move: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.InstructorID != b.ID {
		t.Fatal("a failed move half-applied")
	}
}

// ==================== AdminGetStudentSessions ====================

func TestStuAdminGetStudentSessions(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	now := time.Now()
	out1, out2 := now.Add(-47*time.Hour), now.Add(-22*time.Hour)
	stuSeedSession(t, db, s.ID, ins.ID, now.Add(-48*time.Hour), &out1, 1.5)
	stuSeedSession(t, db, s.ID, ins.ID, now.Add(-24*time.Hour), &out2, 2.25)
	stuSeedSession(t, db, s.ID, ins.ID, now.Add(-time.Hour), nil, 0)
	get := func(id string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminGetStudentSessions, http.MethodGet, "/students/:id/sessions", "/students/"+id+"/sessions", "")
	}
	if w := get("x"); w.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := get("999"); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	w := get(fmt.Sprint(s.ID))
	got := decodeJSON(t, w)
	if w.Code != http.StatusOK || got["total_sessions"] != 2.0 || got["total_hours"] != 3.75 || len(got["data"].([]interface{})) != 3 {
		t.Fatalf("history: %d %v", w.Code, got)
	}
	stuFailWhen(t, db, "query", stuOnTable("student_sessions"))
	if w := get(fmt.Sprint(s.ID)); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}

// ==================== AdminForceCloseSession ====================

func TestStuAdminForceCloseSession(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	open := stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-30*time.Hour), nil, 0)
	db.Model(&open).Update("notes", "lupa checkout")
	closedAt := time.Now()
	closed := stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-2*time.Hour), &closedAt, 2)
	post := func(id string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminForceCloseSession, http.MethodPost, "/sessions/:id/force-close", "/sessions/"+id+"/force-close", "")
	}
	if w := post("x"); w.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := post("999"); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	if w := post(fmt.Sprint(closed.ID)); w.Code != http.StatusBadRequest {
		t.Fatalf("already closed: %d", w.Code)
	}
	if w := post(fmt.Sprint(open.ID)); w.Code != http.StatusOK {
		t.Fatalf("force close: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.First(&got, open.ID)
	if got.CheckOutTime == nil || got.DeductedHours != 0 || got.Notes != "lupa checkout [ditutup paksa oleh admin]" {
		t.Fatalf("after force close: %+v", got)
	}
	if st := stuReload(t, db, s.ID); st.RemainingQuotaHours != 10 {
		t.Fatalf("a force close took quota: %v", st.RemainingQuotaHours)
	}

	again := stuSeedSession(t, db, s.ID, ins.ID, time.Now(), nil, 0)
	stuFailWhen(t, db, "update", stuOnTable("student_sessions"))
	if w := post(fmt.Sprint(again.ID)); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed save: %d", w.Code)
	}
}

// stuBeforeFirstUpdate runs fn once, on the same connection, just before the
// first UPDATE of table: a concurrent write landing between a handler's read
// and its write.
func stuBeforeFirstUpdate(t *testing.T, db *gorm.DB, table string, fn func(tx *gorm.DB)) {
	t.Helper()
	fired := false
	if err := db.Callback().Update().Before("gorm:update").Register("stu_race_"+table, func(tx *gorm.DB) {
		if fired || tx.Statement.Table != table {
			return
		}
		fired = true
		fn(tx.Session(&gorm.Session{NewDB: true}))
	}); err != nil {
		t.Fatal(err)
	}
}

// The instructor's close lands between the force-close's read and its write.
// The force-close used to overwrite it with 0 hours deducted.
func TestStuAdminForceCloseSessionKeepsAnInstructorClose(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	open := stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-2*time.Hour), nil, 0)
	stuBeforeFirstUpdate(t, db, "student_sessions", func(tx *gorm.DB) {
		tx.Exec("UPDATE student_sessions SET check_out_time = ?, deducted_hours = 2 WHERE id = ?", time.Now(), open.ID)
	})

	w := stuAdmin(t, AdminForceCloseSession, http.MethodPost, "/sessions/:id/force-close",
		fmt.Sprintf("/sessions/%d/force-close", open.ID), "")
	if w.Code != http.StatusConflict {
		t.Fatalf("force close over a fresh close: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.First(&got, open.ID)
	if got.DeductedHours != 2 || strings.Contains(got.Notes, "ditutup paksa") {
		t.Fatalf("the instructor's close was overwritten: %+v", got)
	}
}

// A reassignment lands between the quota adjustment's read and its write. The
// full-row save used to put the old instructor back.
func TestStuAdminAdjustStudentQuotaKeepsAConcurrentReassign(t *testing.T) {
	db := newTestDB(t)
	oldIns := seedInstructor(t, db, "lama")
	newIns := seedInstructor(t, db, "baru")
	s := seedStudent(t, db, "Ani", oldIns.ID, 10)
	stuBeforeFirstUpdate(t, db, "students", func(tx *gorm.DB) {
		tx.Exec("UPDATE students SET instructor_id = ? WHERE id = ?", newIns.ID, s.ID)
	})

	w := stuAdmin(t, AdminAdjustStudentQuota, http.MethodPut, "/students/:id/quota",
		fmt.Sprintf("/students/%d/quota", s.ID), `{"remaining_quota_hours":6}`)
	if w.Code != http.StatusOK {
		t.Fatalf("adjust: %d %s", w.Code, w.Body.String())
	}
	got := stuReload(t, db, s.ID)
	if got.InstructorID != newIns.ID || got.RemainingQuotaHours != 6 {
		t.Fatalf("after adjust: instructor %d (want %d), remaining %v", got.InstructorID, newIns.ID, got.RemainingQuotaHours)
	}
}

// ==================== AdminListInstructors / AdminGetInstructorLoad ====================

func TestStuAdminListInstructors(t *testing.T) {
	db := newTestDB(t)
	if w := stuAdmin(t, AdminListInstructors, http.MethodGet, "/instructors", "/instructors", ""); w.Code != http.StatusOK ||
		len(decodeJSON(t, w)["data"].([]interface{})) != 0 {
		t.Fatalf("empty roster: %d %s", w.Code, w.Body.String())
	}
	zed := models.User{Username: "zed", FullName: "Zainal", Role: "instructor"}
	ani := models.User{Username: "ani", FullName: "Ani", Role: "instructor"}
	db.Create(&zed)
	db.Create(&ani)
	db.Create(&models.User{Username: "boss", FullName: "Bos", Role: "manager"})
	db.Create(&models.InstructorCourse{InstructorID: zed.ID, CourseID: 4})
	db.Create(&models.InstructorCourse{InstructorID: zed.ID, CourseID: 7})

	w := stuAdmin(t, AdminListInstructors, http.MethodGet, "/instructors", "/instructors", "")
	rows := decodeJSON(t, w)["data"].([]interface{})
	if w.Code != http.StatusOK || len(rows) != 2 {
		t.Fatalf("roster: %d %s", w.Code, w.Body.String())
	}
	first, second := rows[0].(map[string]interface{}), rows[1].(map[string]interface{})
	if first["username"] != "ani" || len(first["course_ids"].([]interface{})) != 0 {
		t.Fatalf("unmapped instructor must list no courses (unrestricted): %v", first)
	}
	if ids := second["course_ids"].([]interface{}); second["username"] != "zed" || len(ids) != 2 {
		t.Fatalf("mapped instructor: %v", second)
	}
	// No profile row reads as public, as on the landing page.
	if first["is_public"] != true || second["is_public"] != true {
		t.Fatalf("instructors without a profile must be public: %v / %v", first["is_public"], second["is_public"])
	}
	// A manager-hidden instructor is flagged, so the RAG sync can drop them.
	db.Create(&models.InstructorProfile{UserID: zed.ID, IsPublic: false})
	db.Model(&models.InstructorProfile{}).Where("user_id = ?", zed.ID).Update("is_public", false)
	rows = decodeJSON(t, stuAdmin(t, AdminListInstructors, http.MethodGet, "/instructors", "/instructors", ""))["data"].([]interface{})
	if hidden := rows[1].(map[string]interface{}); hidden["username"] != "zed" || hidden["is_public"] != false {
		t.Fatalf("hidden instructor: %v", hidden)
	}

	stuFailWhen(t, db, "query", stuOnTable("users"))
	if w := stuAdmin(t, AdminListInstructors, http.MethodGet, "/instructors", "/instructors", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}

func TestStuAdminGetInstructorLoad(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	a := seedStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&a).Update("remaining_quota_hours", 6)
	seedStudent(t, db, "Budi", ins.ID, 8)
	c := seedStudent(t, db, "Citra", ins.ID, 5)
	db.Model(&c).Updates(map[string]interface{}{"remaining_quota_hours": 0, "is_active": false})
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	thisMonth, lastMonth := now, monthStart.Add(-12*time.Hour)
	stuSeedSession(t, db, a.ID, ins.ID, now.Add(-time.Minute), &thisMonth, 1)
	stuSeedSession(t, db, a.ID, ins.ID, lastMonth.Add(-time.Hour), &lastMonth, 1)
	stuSeedSession(t, db, c.ID, ins.ID, now, nil, 0)

	w := stuAdmin(t, AdminGetInstructorLoad, http.MethodGet, "/load", "/load", "")
	rows := decodeJSON(t, w)["data"].([]interface{})
	if w.Code != http.StatusOK || len(rows) != 1 {
		t.Fatalf("load: %d %s", w.Code, w.Body.String())
	}
	row := rows[0].(map[string]interface{})
	if row["active_students"] != 2.0 || row["total_quota_hours"] != 23.0 || row["remaining_quota_hours"] != 14.0 ||
		row["sessions_this_month"] != 1.0 || row["username"] != "ins" {
		t.Fatalf("load row: %v", row)
	}
	stuFailWhen(t, db, "query", stuOnTable("users"))
	if w := stuAdmin(t, AdminGetInstructorLoad, http.MethodGet, "/load", "/load", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}

// ==================== AdminExportStudentRoster ====================

func TestStuAdminExportStudentRoster(t *testing.T) {
	db := newTestDB(t)
	named := seedInstructor(t, db, "ani")
	bare := models.User{Username: "budi_ins", Role: "instructor"}
	db.Create(&bare)
	sewing := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	driving := stuSeedCourse(t, db, "Mengemudi", models.QuotaUnitHours)
	s1 := seedStudent(t, db, "Citra", named.ID, 10)
	db.Model(&s1).Updates(map[string]interface{}{"course_id": sewing.ID, "gender": "female", "remaining_quota_hours": 4})
	s2 := seedStudent(t, db, "Dodi", named.ID, 12)
	db.Model(&s2).Update("course_id", driving.ID)
	s3 := seedStudent(t, db, "Eko", bare.ID, 6)
	db.Model(&s3).Update("is_active", false)

	w := stuAdmin(t, AdminExportStudentRoster, http.MethodGet, "/export", "/export", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "student-roster-") {
		t.Fatalf("export: %d %v", w.Code, w.Header())
	}
	f, err := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatalf("not a workbook: %v", err)
	}
	rows, err := f.GetRows("Roster Murid")
	if err != nil {
		t.Fatal(err)
	}
	find := func(first string) []string {
		for _, r := range rows {
			if len(r) > 0 && r[0] == first {
				return r
			}
		}
		t.Fatalf("no row starting %q in %v", first, rows)
		return nil
	}
	find("Instruktur: Instruktur ani")
	find("Instruktur: budi_ins") // no full name: the username stands in
	if r := find("Citra"); r[2] != "Perempuan" || r[6] != models.QuotaUnitMeetings || r[7] != "Aktif" || r[5] != "4" {
		t.Fatalf("Citra: %v", r)
	}
	if r := find("Dodi"); r[2] != "Laki-laki" || r[6] != models.QuotaUnitHours {
		t.Fatalf("Dodi: %v", r)
	}
	if r := find("Eko"); r[7] != "Alumni" || r[6] != models.QuotaUnitHours {
		t.Fatalf("Eko: %v", r)
	}
	// Hours and meetings are never added together.
	var subtotals [][]string
	for _, r := range rows {
		if len(r) > 0 && r[0] == "Subtotal" {
			subtotals = append(subtotals, r)
		}
	}
	if len(subtotals) != 2 || subtotals[0][4] != "12,00 jam + 10,00 pertemuan" || subtotals[0][5] != "12,00 jam + 4,00 pertemuan" ||
		subtotals[1][4] != "6,00 jam" {
		t.Fatalf("subtotals: %v", subtotals)
	}

	// A client that hangs up mid-download: the write error is swallowed.
	r := gin.New()
	r.GET("/export", AdminExportStudentRoster)
	fw := &stuFailingWriter{}
	r.ServeHTTP(fw, httptest.NewRequest(http.MethodGet, "/export", nil))
	if !strings.Contains(fw.Header().Get("Content-Type"), "spreadsheetml") {
		t.Fatalf("headers before the failed write: %v", fw.Header())
	}

	stuFailWhen(t, db, "query", stuOnTable("students"))
	if w := stuAdmin(t, AdminExportStudentRoster, http.MethodGet, "/export", "/export", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}
