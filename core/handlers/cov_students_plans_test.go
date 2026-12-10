package handlers

// Manager-side lesson handlers in admin_students.go: single booking, the
// calendar read, edits, deletes and recurring bookings — with the quota,
// clash, archived-student and moved-meanwhile rules each one applies.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"handayani-core/models"

	"gorm.io/gorm"
)

func stuBook(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	return stuAdmin(t, AdminCreateLearningPlan, http.MethodPost, "/plans", "/plans", body)
}

func stuPlanBody(studentID uint, offset int, start, end, extra string) string {
	return fmt.Sprintf(`{"student_id":%d,"scheduled_date":%q,"start_time":%q,"end_time":%q%s}`,
		studentID, stuDate(offset), start, end, extra)
}

func stuPlan(t *testing.T, db *gorm.DB, id uint) models.LearningPlan {
	t.Helper()
	var p models.LearningPlan
	if err := db.Unscoped().First(&p, id).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

// ==================== AdminCreateLearningPlan ====================

func TestStuAdminCreateLearningPlanValidation(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	archived := seedStudent(t, db, "Budi", ins.ID, 10)
	db.Model(&archived).Update("is_active", false)
	cases := []struct {
		name, body string
		code       int
		want       string
	}{
		{"missing fields", `{"student_id":1}`, http.StatusBadRequest, "Tanggal wajib diisi."},
		{"unknown student", stuPlanBody(999, 1, "09:00", "10:00", ""), http.StatusBadRequest, "Murid tidak ditemukan"},
		{"bad date", fmt.Sprintf(`{"student_id":%d,"scheduled_date":"tomorrow","start_time":"09:00","end_time":"10:00"}`, s.ID),
			http.StatusBadRequest, "Tanggal jadwal"},
		{"bad start", stuPlanBody(s.ID, 1, "9", "10:00", ""), http.StatusBadRequest, "Jam mulai"},
		{"bad end", stuPlanBody(s.ID, 1, "09:00", "10", ""), http.StatusBadRequest, "Jam selesai"},
		{"bad status", stuPlanBody(s.ID, 1, "09:00", "10:00", `,"status":"done"`), http.StatusBadRequest, "Status jadwal tidak dikenal"},
		{"end before start", stuPlanBody(s.ID, 1, "10:00", "09:00", ""), http.StatusBadRequest, "Jam selesai harus setelah jam mulai"},
		{"archived student", stuPlanBody(archived.ID, 1, "09:00", "10:00", ""), http.StatusConflict, archivedStudentText},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := stuBook(t, tc.body)
			if w.Code != tc.code || !strings.Contains(stuErrorText(t, w), tc.want) {
				t.Fatalf("got %d %s; want %d %q", w.Code, w.Body.String(), tc.code, tc.want)
			}
		})
	}
	var n int64
	db.Model(&models.LearningPlan{}).Count(&n)
	if n != 0 {
		t.Fatalf("refused bookings wrote %d lessons", n)
	}
}

func TestStuAdminCreateLearningPlanQuotaRules(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 2)
	// A lesson already on the calendar reserves its hours.
	stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:30", "planned")
	w := stuBook(t, stuPlanBody(s.ID, 2, "09:00", "10:00", ""))
	got := decodeJSON(t, w)
	if w.Code != http.StatusConflict || got["available_hours"] != 0.5 || got["requested_hours"] != 1.0 {
		t.Fatalf("over-booking: %d %v", w.Code, got)
	}
	// Within the quota, the student's own lesson that day still clashes.
	w = stuBook(t, stuPlanBody(s.ID, 1, "10:00", "10:15", ""))
	if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "Bentrok dengan jadwal murid ini pukul 09.00–10.30") {
		t.Fatalf("own clash: %d %s", w.Code, w.Body.String())
	}
	if w := stuBook(t, stuPlanBody(s.ID, 2, "09:00", "09:30", "")); w.Code != http.StatusCreated {
		t.Fatalf("a lesson that exactly fits: %d %s", w.Code, w.Body.String())
	}

	// A meetings student is charged one meeting, not three hours.
	sewing := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	m := seedStudent(t, db, "Citra", ins.ID, 1)
	db.Model(&m).Update("course_id", sewing.ID)
	if w := stuBook(t, stuPlanBody(m.ID, 3, "13:00", "16:00", "")); w.Code != http.StatusCreated {
		t.Fatalf("three hours for one meeting: %d %s", w.Code, w.Body.String())
	}
	if w := stuBook(t, stuPlanBody(m.ID, 4, "13:00", "14:00", "")); w.Code != http.StatusConflict {
		t.Fatalf("a second meeting with one left: %d %s", w.Code, w.Body.String())
	}

	// A record of a lesson already given (or cancelled) skips the quota and
	// the archived check: it reserves nothing.
	done := seedStudent(t, db, "Dodi", ins.ID, 1)
	db.Model(&done).Updates(map[string]interface{}{"remaining_quota_hours": 0, "is_active": false})
	w = stuBook(t, stuPlanBody(done.ID, -3, "09:00", "12:00", `,"status":"completed"`))
	if w.Code != http.StatusCreated || decodeJSON(t, w)["data"].(map[string]interface{})["status"] != "completed" {
		t.Fatalf("completed record: %d %s", w.Code, w.Body.String())
	}
}

func TestStuAdminCreateLearningPlanUnderTheLock(t *testing.T) {
	setup := func(t *testing.T) (*gorm.DB, models.User, models.Student) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		return db, ins, seedStudent(t, db, "Ani", ins.ID, 10)
	}
	t.Run("moved meanwhile", func(t *testing.T) {
		db, _, s := setup(t)
		other := seedInstructor(t, db, "other")
		stuMeanwhile(t, db, stuOnTable("students"), func() {
			stuDB().Exec("UPDATE students SET instructor_id = ? WHERE id = ?", other.ID, s.ID)
		})
		w := stuBook(t, stuPlanBody(s.ID, 1, "09:00", "10:00", ""))
		if w.Code != http.StatusConflict || stuErrorText(t, w) != instructorChangedText {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		if n := stuCountPlans(t, db, s.ID); n != 0 {
			t.Fatal("the lesson went onto the old instructor's calendar")
		}
	})
	t.Run("archived meanwhile", func(t *testing.T) {
		db, _, s := setup(t)
		stuMeanwhile(t, db, stuOnTable("students"), func() {
			stuDB().Exec("UPDATE students SET is_active = false WHERE id = ?", s.ID)
		})
		w := stuBook(t, stuPlanBody(s.ID, 1, "09:00", "10:00", ""))
		if w.Code != http.StatusConflict || stuErrorText(t, w) != archivedStudentText {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	failures := []struct {
		name, op string
		match    func() func(*gorm.DB) bool
		want     string
	}{
		{"re-read fails", "query", func() func(*gorm.DB) bool { return stuNth(2, stuOnTable("students")) }, "Jadwal belajar belum tersimpan. Coba lagi sebentar lagi."},
		{"quota read fails", "query", func() func(*gorm.DB) bool { return stuNth(1, stuOnTable("learning_plans")) }, "Sisa kuota murid tidak bisa dihitung saat ini. Coba lagi sebentar lagi."},
		{"insert fails", "create", func() func(*gorm.DB) bool { return stuOnTable("learning_plans") }, "Jadwal belajar belum tersimpan. Coba lagi sebentar lagi."},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			db, _, s := setup(t)
			stuFailWhen(t, db, tc.op, tc.match())
			w := stuBook(t, stuPlanBody(s.ID, 1, "09:00", "10:00", ""))
			if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != tc.want {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
}

// ==================== AdminGetLearningPlans ====================

func TestStuAdminGetLearningPlans(t *testing.T) {
	db := newTestDB(t)
	a := seedInstructor(t, db, "insa")
	b := seedInstructor(t, db, "insb")
	ani := seedStudent(t, db, "Ani", a.ID, 10)
	budi := seedStudent(t, db, "Budi", b.ID, 10)
	today := stuSeedPlan(t, db, ani.ID, a.ID, 0, "09:00", "10:00", "planned")
	later := stuSeedPlan(t, db, ani.ID, a.ID, 40, "09:00", "10:00", "planned")
	other := stuSeedPlan(t, db, budi.ID, b.ID, 0, "08:00", "09:00", "planned")

	ids := func(path string) []uint {
		t.Helper()
		w := stuAdmin(t, AdminGetLearningPlans, http.MethodGet, "/plans", path, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		var out []uint
		for _, row := range decodeJSON(t, w)["data"].([]interface{}) {
			out = append(out, uint(row.(map[string]interface{})["id"].(float64)))
		}
		return out
	}
	same := func(got []uint, want ...uint) bool {
		return fmt.Sprint(got) == fmt.Sprint(want)
	}
	// Ordered by date then start time.
	if got := ids("/plans"); !same(got, other.ID, today.ID) {
		t.Errorf("this month = %v", got)
	}
	if got := ids("/plans?period=week"); !same(got, other.ID, today.ID) {
		t.Errorf("this week = %v", got)
	}
	if got := ids("/plans?start_date=" + stuDate(0) + "&end_date=" + stuDate(40)); !same(got, other.ID, today.ID, later.ID) {
		t.Errorf("explicit range = %v", got)
	}
	if got := ids("/plans?start_date=nope&end_date=never"); !same(got, other.ID, today.ID) {
		t.Errorf("unparseable dates must fall back to the period: %v", got)
	}
	if got := ids(fmt.Sprintf("/plans?instructor_id=%d", b.ID)); !same(got, other.ID) {
		t.Errorf("instructor filter = %v", got)
	}
	if got := ids(fmt.Sprintf("/plans?student_id=%d&end_date=%s", ani.ID, stuDate(40))); !same(got, today.ID, later.ID) {
		t.Errorf("student filter = %v", got)
	}
	stuFailWhen(t, db, "query", stuOnTable("learning_plans"))
	if w := stuAdmin(t, AdminGetLearningPlans, http.MethodGet, "/plans", "/plans", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}

// ==================== AdminUpdateLearningPlan ====================

func stuEditPlan(t *testing.T, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	return stuAdmin(t, AdminUpdateLearningPlan, http.MethodPut, "/plans/:id", "/plans/"+id, body)
}

func TestStuAdminUpdateLearningPlanValidation(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	p := stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:00", "planned")
	orphan := stuSeedPlan(t, db, 999, ins.ID, 1, "12:00", "13:00", "planned")
	id := fmt.Sprint(p.ID)
	cases := []struct {
		name, id, body string
		code           int
		want           string
	}{
		{"bad id", "x", `{}`, http.StatusNotFound, "Data tidak ditemukan"},
		{"missing plan", "999", `{}`, http.StatusNotFound, "Jadwal tidak ditemukan"},
		{"broken JSON", id, `{"status":`, http.StatusBadRequest, ""},
		{"bad date", id, `{"scheduled_date":"soon"}`, http.StatusBadRequest, "Tanggal jadwal"},
		{"bad start", id, `{"start_time":"9"}`, http.StatusBadRequest, "Jam mulai"},
		{"bad end", id, `{"end_time":"10"}`, http.StatusBadRequest, "Jam selesai"},
		{"bad status", id, `{"status":"done"}`, http.StatusBadRequest, "Status jadwal tidak dikenal"},
		{"student gone", fmt.Sprint(orphan.ID), `{"start_time":"12:30"}`, http.StatusNotFound, "Murid tidak ditemukan"},
		{"end before start", id, `{"start_time":"11:00"}`, http.StatusBadRequest, "Jam selesai harus setelah jam mulai"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := stuEditPlan(t, tc.id, tc.body)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("got %d %s; want %d %q", w.Code, w.Body.String(), tc.code, tc.want)
			}
		})
	}
	if got := stuPlan(t, db, p.ID); got.StartTime != "09:00" || got.EndTime != "10:00" {
		t.Fatalf("a refused edit changed the lesson: %+v", got)
	}
}

func TestStuAdminUpdateLearningPlanRules(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 3)
	p := stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:00", "planned")
	stuSeedPlan(t, db, s.ID, ins.ID, 2, "09:00", "10:00", "planned")
	db.Model(&models.LearningPlan{}).Where("id = ?", p.ID).Update("reminder_sent", true)
	id := fmt.Sprint(p.ID)

	// Only the end moves: the reminder already sent still names the right slot.
	if w := stuEditPlan(t, id, `{"end_time":"10:30"}`); w.Code != http.StatusOK {
		t.Fatalf("lengthen: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, p.ID); got.EndTime != "10:30" || !got.ReminderSent {
		t.Fatalf("after lengthening: %+v", got)
	}
	// 3 hours bought, 1 reserved elsewhere: this lesson may grow to 2 (its own
	// earlier reservation is freed), not to 3.
	w := stuEditPlan(t, id, `{"end_time":"12:00"}`)
	got := decodeJSON(t, w)
	if w.Code != http.StatusConflict || got["available_hours"] != 2.0 || got["requested_hours"] != 3.0 {
		t.Fatalf("over the quota: %d %v", w.Code, got)
	}
	// A new start time owes a fresh reminder.
	if w := stuEditPlan(t, id, `{"start_time":"10:00","end_time":"12:00"}`); w.Code != http.StatusOK {
		t.Fatalf("move within the quota: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, p.ID); got.StartTime != "10:00" || got.EndTime != "12:00" || got.ReminderSent {
		t.Fatalf("after moving the start: %+v", got)
	}
	// Another student of the same instructor holds 13:00–14:00.
	other := seedStudent(t, db, "Budi", ins.ID, 10)
	stuSeedPlan(t, db, other.ID, ins.ID, 1, "13:00", "14:00", "planned")
	w = stuEditPlan(t, id, `{"start_time":"11:30","end_time":"13:30"}`)
	if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "Instruktur sudah mengajar Budi") {
		t.Fatalf("clash: %d %s", w.Code, w.Body.String())
	}
	// Cancelling reserves nothing, so it needs no quota; reinstating does and
	// re-arms the reminder.
	db.Model(&models.LearningPlan{}).Where("id = ?", p.ID).Update("reminder_sent", true)
	if w := stuEditPlan(t, id, `{"status":"cancelled"}`); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	if w := stuEditPlan(t, id, `{"status":"planned","scheduled_date":"`+stuDate(5)+`"}`); w.Code != http.StatusOK {
		t.Fatalf("reinstate: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, p.ID); got.Status != "planned" || got.ReminderSent || lessonDay(got) != stuDate(5) {
		t.Fatalf("after reinstating: %+v", got)
	}
	// A lesson for an archived student cannot be put back on the calendar.
	db.Model(&models.Student{}).Where("id = ?", s.ID).Update("is_active", false)
	if w := stuEditPlan(t, id, `{"scheduled_date":"`+stuDate(6)+`"}`); w.Code != http.StatusConflict ||
		stuErrorText(t, w) != archivedStudentText {
		t.Fatalf("archived: %d %s", w.Code, w.Body.String())
	}
	// ...but an edit of a lesson that reserves nothing (in the past) is fine.
	past := stuSeedPlan(t, db, s.ID, ins.ID, -2, "09:00", "10:00", "planned")
	if w := stuEditPlan(t, fmt.Sprint(past.ID), `{"end_time":"11:00"}`); w.Code != http.StatusOK {
		t.Fatalf("past lesson: %d %s", w.Code, w.Body.String())
	}
}

// A missed lesson from before a move still names the old instructor;
// rescheduling it hands it to the student's current one.
func TestStuAdminUpdateLearningPlanHandsMissedLessonToCurrentInstructor(t *testing.T) {
	db := newTestDB(t)
	a := seedInstructor(t, db, "insa")
	b := seedInstructor(t, db, "insb")
	s := seedStudent(t, db, "Ani", b.ID, 10)
	missed := stuSeedPlan(t, db, s.ID, a.ID, -1, "09:00", "10:00", "planned")
	if w := stuEditPlan(t, fmt.Sprint(missed.ID), `{"scheduled_date":"`+stuDate(3)+`"}`); w.Code != http.StatusOK {
		t.Fatalf("reschedule: %d %s", w.Code, w.Body.String())
	}
	if got := stuPlan(t, db, missed.ID); got.InstructorID != b.ID || lessonDay(got) != stuDate(3) {
		t.Fatalf("rescheduled lesson: %+v", got)
	}
}

func TestStuAdminUpdateLearningPlanUnderTheLock(t *testing.T) {
	setup := func(t *testing.T) (*gorm.DB, models.User, models.Student, models.LearningPlan) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		s := seedStudent(t, db, "Ani", ins.ID, 10)
		return db, ins, s, stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:00", "planned")
	}
	t.Run("lesson moved meanwhile", func(t *testing.T) {
		db, _, _, p := setup(t)
		c := seedInstructor(t, db, "insc")
		stuMeanwhile(t, db, stuOnTable("learning_plans"), func() {
			stuDB().Exec("UPDATE learning_plans SET instructor_id = ? WHERE id = ?", c.ID, p.ID)
		})
		w := stuEditPlan(t, fmt.Sprint(p.ID), `{"end_time":"10:30"}`)
		if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "baru saja dipindah") {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("lesson deleted meanwhile", func(t *testing.T) {
		db, _, _, p := setup(t)
		stuMeanwhile(t, db, stuOnTable("learning_plans"), func() {
			stuDB().Exec("DELETE FROM learning_plans WHERE id = ?", p.ID)
		})
		w := stuEditPlan(t, fmt.Sprint(p.ID), `{"end_time":"10:30"}`)
		if w.Code != http.StatusNotFound || stuErrorText(t, w) != "Jadwal tidak ditemukan. Muat ulang halaman, lalu coba lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("student moved meanwhile", func(t *testing.T) {
		db, _, s, p := setup(t)
		c := seedInstructor(t, db, "insc")
		stuMeanwhile(t, db, stuOnTable("students"), func() {
			stuDB().Exec("UPDATE students SET instructor_id = ? WHERE id = ?", c.ID, s.ID)
		})
		w := stuEditPlan(t, fmt.Sprint(p.ID), `{"end_time":"10:30"}`)
		if w.Code != http.StatusConflict || stuErrorText(t, w) != instructorChangedText {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	failures := []struct {
		name, op string
		match    func() func(*gorm.DB) bool
		code     int
		want     string
	}{
		{"student re-read", "query", func() func(*gorm.DB) bool { return stuNth(2, stuOnTable("students")) },
			http.StatusNotFound, "Murid tidak ditemukan. Muat ulang halaman, lalu coba lagi."},
		{"quota read", "query", func() func(*gorm.DB) bool { return stuNth(3, stuOnTable("learning_plans")) },
			http.StatusInternalServerError, "Sisa kuota murid tidak bisa dihitung saat ini. Coba lagi sebentar lagi."},
		{"write", "update", func() func(*gorm.DB) bool { return stuOnTable("learning_plans") },
			http.StatusInternalServerError, "Perubahan jadwal belum tersimpan. Coba lagi sebentar lagi."},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			db, _, _, p := setup(t)
			stuFailWhen(t, db, tc.op, tc.match())
			w := stuEditPlan(t, fmt.Sprint(p.ID), `{"end_time":"10:30"}`)
			if w.Code != tc.code || stuErrorText(t, w) != tc.want {
				t.Fatalf("got %d %s; want %d %q", w.Code, w.Body.String(), tc.code, tc.want)
			}
			if got := stuPlan(t, db, p.ID); got.EndTime != "10:00" {
				t.Fatalf("a failed edit was saved: %+v", got)
			}
		})
	}
}

// ==================== AdminDeleteLearningPlan ====================

func TestStuAdminDeleteLearningPlan(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	p := stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:00", "planned")
	del := func(id string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminDeleteLearningPlan, http.MethodDelete, "/plans/:id", "/plans/"+id, "")
	}
	if w := del("x"); w.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := del("999"); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	keep := stuSeedPlan(t, db, s.ID, ins.ID, 2, "09:00", "10:00", "planned")
	stuFailWhen(t, db, "delete", stuNth(1, stuOnTable("learning_plans")))
	if w := del(fmt.Sprint(keep.ID)); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed delete: %d", w.Code)
	}
	if w := del(fmt.Sprint(p.ID)); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	var live int64
	db.Model(&models.LearningPlan{}).Where("id IN ?", []uint{p.ID, keep.ID}).Count(&live)
	if got := stuPlan(t, db, p.ID); !got.DeletedAt.Valid || live != 1 {
		t.Fatalf("after delete: deleted_at %v, %d of the two still live", got.DeletedAt, live)
	}
}

// ==================== AdminBulkCreateLearningPlan ====================

func stuBulk(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	return stuAdmin(t, AdminBulkCreateLearningPlan, http.MethodPost, "/plans/bulk", "/plans/bulk", body)
}

func stuBulkBody(studentID uint, from, to int, start, end, extra string) string {
	return fmt.Sprintf(`{"student_id":%d,"days_of_week":[1,2,3,4,5,6,7],"start_time":%q,"end_time":%q,"from_date":%q,"to_date":%q%s}`,
		studentID, start, end, stuDate(from), stuDate(to), extra)
}

func TestStuAdminBulkCreateLearningPlanValidation(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	archived := seedStudent(t, db, "Budi", ins.ID, 10)
	db.Model(&archived).Update("is_active", false)
	body := func(days, start, end, from, to string) string {
		return fmt.Sprintf(`{"student_id":%d,"days_of_week":%s,"start_time":%q,"end_time":%q,"from_date":%q,"to_date":%q}`,
			s.ID, days, start, end, from, to)
	}
	cases := []struct {
		name, body string
		code       int
		want       string
	}{
		{"missing days", fmt.Sprintf(`{"student_id":%d}`, s.ID), http.StatusBadRequest, "Pilih hari terlebih dahulu."},
		{"unknown student", stuBulkBody(999, 1, 7, "09:00", "10:00", ""), http.StatusBadRequest, "Murid tidak ditemukan"},
		{"archived", stuBulkBody(archived.ID, 1, 7, "09:00", "10:00", ""), http.StatusConflict, archivedStudentText},
		{"day zero", body("[0]", "09:00", "10:00", stuDate(1), stuDate(7)), http.StatusBadRequest, "Hari tidak dikenal"},
		{"day eight", body("[8]", "09:00", "10:00", stuDate(1), stuDate(7)), http.StatusBadRequest, "Hari tidak dikenal"},
		{"bad start", body("[1]", "9", "10:00", stuDate(1), stuDate(7)), http.StatusBadRequest, "Jam mulai"},
		{"bad end", body("[1]", "09:00", "10", stuDate(1), stuDate(7)), http.StatusBadRequest, "Jam selesai"},
		{"end before start", body("[1]", "10:00", "09:00", stuDate(1), stuDate(7)), http.StatusBadRequest, "Jam selesai"},
		{"bad from", body("[1]", "09:00", "10:00", "x", stuDate(7)), http.StatusBadRequest, "Tanggal mulai tidak terbaca"},
		{"bad to", body("[1]", "09:00", "10:00", stuDate(1), "y"), http.StatusBadRequest, "Tanggal akhir tidak terbaca"},
		{"to before from", body("[1]", "09:00", "10:00", stuDate(7), stuDate(1)), http.StatusBadRequest, "Tanggal akhir tidak boleh sebelum tanggal mulai"},
		{"starts in the past", body("[1]", "09:00", "10:00", stuDate(-3), stuDate(7)), http.StatusBadRequest, "tidak boleh sebelum hari ini"},
		{"over two years", body("[1]", "09:00", "10:00", stuDate(1), stuDate(800)), http.StatusBadRequest, "paling lama 2 tahun"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := stuBulk(t, tc.body)
			if w.Code != tc.code || !strings.Contains(stuErrorText(t, w), tc.want) {
				t.Fatalf("got %d %s; want %d %q", w.Code, w.Body.String(), tc.code, tc.want)
			}
		})
	}
}

func TestStuAdminBulkCreateLearningPlanConflictsAndQuota(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 100)
	other := seedStudent(t, db, "Budi", ins.ID, 100)
	stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:00", "planned")       // the student's own lesson
	stuSeedPlan(t, db, other.ID, ins.ID, 2, "09:30", "10:30", "planned")   // the instructor's, with Budi
	stuSeedPlan(t, db, other.ID, ins.ID, 3, "09:00", "11:00", "cancelled") // a freed slot
	stuSeedPlan(t, db, other.ID, ins.ID, 8, "09:00", "11:00", "planned")   // after the range

	w := stuBulk(t, stuBulkBody(s.ID, 1, 7, "09:00", "11:00", ""))
	got := decodeJSON(t, w)
	if w.Code != http.StatusConflict || fmt.Sprint(got["conflicts"]) != fmt.Sprintf("[%s %s]", stuDate(1), stuDate(2)) ||
		fmt.Sprint(got["instructor_conflicts"]) != fmt.Sprintf("[%s]", stuDate(2)) || got["would_create"] != 5.0 {
		t.Fatalf("conflict report: %d %v", w.Code, got)
	}
	if n := stuCountPlans(t, db, s.ID); n != 1 {
		t.Fatalf("a refused recurring booking wrote lessons (%d)", n)
	}

	w = stuBulk(t, stuBulkBody(s.ID, 1, 7, "09:00", "11:00", `,"force":true`))
	got = decodeJSON(t, w)
	if w.Code != http.StatusCreated || got["created"] != 5.0 || got["skipped"] != 2.0 || got["skipped_instructor"] != 1.0 ||
		got["quota_limited"] != 0.0 {
		t.Fatalf("forced booking: %d %v", w.Code, got)
	}
	var booked []models.LearningPlan
	db.Where("student_id = ? AND start_time = ?", s.ID, "09:00").Order("scheduled_date").Find(&booked)
	if len(booked) != 6 || lessonDay(booked[1]) != stuDate(3) || booked[1].EndTime != "11:00" {
		t.Fatalf("booked lessons: %+v", booked)
	}
}

func TestStuAdminBulkCreateLearningPlanTrimsToTheQuota(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	w := stuBulk(t, stuBulkBody(s.ID, 1, 14, "09:00", "11:00", ""))
	got := decodeJSON(t, w)
	if w.Code != http.StatusCreated || got["created"] != 5.0 || got["quota_limited"] != 9.0 {
		t.Fatalf("10 hours of 2-hour lessons: %d %v", w.Code, got)
	}
	// Called again over a later range, the hours already booked count.
	w = stuBulk(t, stuBulkBody(s.ID, 20, 30, "09:00", "11:00", ""))
	got = decodeJSON(t, w)
	if w.Code != http.StatusCreated || got["created"] != 0.0 || got["quota_limited"] != 11.0 {
		t.Fatalf("second call with no quota left: %d %v", w.Code, got)
	}
	if n := stuCountPlans(t, db, s.ID); n != 5 {
		t.Fatalf("booked %d lessons for 10 hours", n)
	}
}

func TestStuAdminBulkCreateLearningPlanUnderTheLock(t *testing.T) {
	setup := func(t *testing.T) (*gorm.DB, models.Student) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		return db, seedStudent(t, db, "Ani", ins.ID, 10)
	}
	t.Run("moved meanwhile", func(t *testing.T) {
		db, s := setup(t)
		other := seedInstructor(t, db, "other")
		stuMeanwhile(t, db, stuOnTable("students"), func() {
			stuDB().Exec("UPDATE students SET instructor_id = ? WHERE id = ?", other.ID, s.ID)
		})
		if w := stuBulk(t, stuBulkBody(s.ID, 1, 3, "09:00", "10:00", "")); w.Code != http.StatusConflict ||
			stuErrorText(t, w) != instructorChangedText {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("archived meanwhile", func(t *testing.T) {
		db, s := setup(t)
		stuMeanwhile(t, db, stuOnTable("students"), func() {
			stuDB().Exec("UPDATE students SET is_active = false WHERE id = ?", s.ID)
		})
		if w := stuBulk(t, stuBulkBody(s.ID, 1, 3, "09:00", "10:00", "")); w.Code != http.StatusConflict ||
			stuErrorText(t, w) != archivedStudentText {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	failures := []struct {
		name, op string
		match    func() func(*gorm.DB) bool
		want     string
	}{
		{"re-read", "query", func() func(*gorm.DB) bool { return stuNth(2, stuOnTable("students")) }, "Jadwal berulang belum tersimpan. Coba lagi sebentar lagi."},
		{"calendar read", "query", func() func(*gorm.DB) bool { return stuNth(1, stuOnTable("learning_plans")) }, "Jadwal yang sudah ada tidak bisa diperiksa saat ini. Coba lagi sebentar lagi."},
		{"quota read", "query", func() func(*gorm.DB) bool { return stuNth(2, stuOnTable("learning_plans")) }, "Sisa kuota murid tidak bisa dihitung saat ini. Coba lagi sebentar lagi."},
		{"insert", "create", func() func(*gorm.DB) bool { return stuNth(2, stuOnTable("learning_plans")) }, "Jadwal berulang belum tersimpan. Coba lagi sebentar lagi."},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			db, s := setup(t)
			stuFailWhen(t, db, tc.op, tc.match())
			w := stuBulk(t, stuBulkBody(s.ID, 1, 3, "09:00", "10:00", ""))
			if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != tc.want {
				t.Fatalf("got %d %s; want 500 %q", w.Code, w.Body.String(), tc.want)
			}
			// All or nothing: a failure on the second insert keeps the first out.
			if n := stuCountPlans(t, db, s.ID); n != 0 {
				t.Fatalf("a failed recurring booking left %d lessons", n)
			}
		})
	}
}
