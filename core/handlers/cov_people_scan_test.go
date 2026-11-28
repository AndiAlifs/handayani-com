package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"handayani-core/models"

	"gorm.io/gorm"
)

func pplScanStudent(t *testing.T, db *gorm.DB, name, code string, instructorID uint, quota float64, courseID *uint) models.Student {
	t.Helper()
	s := models.Student{Name: name, InstructorID: instructorID, TotalQuotaHours: 10, RemainingQuotaHours: quota,
		Gender: "female", IsActive: true, QRCode: pplPtr(code), CourseID: courseID}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func pplScan(t *testing.T, code string, as models.User) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	w := callHandler(t, ResolveScan, http.MethodGet, "/scan/:code", "/scan/"+code, "", pplAs(as))
	if w.Code != http.StatusOK {
		return w, nil
	}
	return w, decodeJSON(t, w)
}

func pplTodayPlan(t *testing.T, db *gorm.DB, s models.Student, start, note string, materialID *uint) {
	t.Helper()
	p := models.LearningPlan{InstructorID: s.InstructorID, StudentID: s.ID, ScheduledDate: pplToday(0, 0),
		StartTime: start, EndTime: "23:00", Status: "planned", MaterialNote: note, MaterialID: materialID}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
}

// A scan only looks up: it creates nothing, and a code that matches no
// student is a 404 (after the same normalisation a hand-typed code gets).
func TestPplResolveScanLookupOnly(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := pplScanStudent(t, db, "Rina", "ABCD2345", ins.ID, 6, nil)

	w, _ := pplScan(t, "ZZZZ9999", ins)
	pplExpect(t, w, http.StatusNotFound, "Kode murid tidak ditemukan")

	_, body := pplScan(t, "abcd-2345", ins)
	if body == nil {
		t.Fatal("a lower-case, dashed code did not resolve")
	}
	st := body["student"].(map[string]interface{})
	if st["id"] != float64(s.ID) || st["name"] != "Rina" || st["remaining_quota_hours"] != float64(6) || st["is_active"] != true {
		t.Errorf("student: %v", st)
	}
	if body["is_substitute"] != false || len(body["blockers"].([]interface{})) != 0 || body["meeting_number"] != float64(1) ||
		body["today_plan"] != nil || body["material"] != nil || body["active_session"] != nil {
		t.Errorf("payload: %v", body)
	}
	if a := body["assigned_instructor"].(map[string]interface{}); a["full_name"] != "Instruktur ins" || a["id"] != float64(ins.ID) {
		t.Errorf("assigned instructor: %v", a)
	}
	var sessions int64
	db.Model(&models.StudentSession{}).Count(&sessions)
	if sessions != 0 {
		t.Error("a scan opened a session")
	}
}

// A substitute covering for a colleague is let through but flagged, and every
// reason the session could not start is listed up front.
func TestPplResolveScanSubstituteWithBlockers(t *testing.T) {
	db := newTestDB(t)
	assigned := models.User{Username: "pak_budi", Role: "instructor", PasswordHash: "x"}
	db.Create(&assigned)
	sub := seedInstructor(t, db, "sub")
	s := pplScanStudent(t, db, "Dewi", "QRDEWI22", assigned.ID, 0, nil)
	db.Model(&s).Update("is_active", false)
	busyWith := pplScanStudent(t, db, "Joko", "QRJOKO22", sub.ID, 5, nil)
	open := models.StudentSession{StudentID: busyWith.ID, InstructorID: sub.ID, CheckInTime: time.Now().Add(-10 * time.Minute)}
	db.Create(&open)

	_, body := pplScan(t, "QRDEWI22", sub)
	if body["is_substitute"] != true {
		t.Error("substitute not flagged")
	}
	if a := body["assigned_instructor"].(map[string]interface{}); a["full_name"] != "pak_budi" {
		t.Errorf("an instructor with no full name should show their username: %v", a)
	}
	blockers := body["blockers"].([]interface{})
	want := []string{"student_inactive", "quota_exhausted", "instructor_has_active_session"}
	if len(blockers) != len(want) {
		t.Fatalf("blockers %v, want %v", blockers, want)
	}
	for i := range want {
		if blockers[i] != want[i] {
			t.Errorf("blocker %d = %v, want %s", i, blockers[i], want[i])
		}
	}
	act := body["active_session"].(map[string]interface{})
	if act["id"] != float64(open.ID) || act["student_name"] != "Joko" {
		t.Errorf("active session: %v", act)
	}

	// The open session's student has since been removed: the session is still
	// reported, just without a name.
	db.Delete(&busyWith)
	_, body = pplScan(t, "QRDEWI22", sub)
	if act := body["active_session"].(map[string]interface{}); act["student_name"] != "" || act["id"] != float64(open.ID) {
		t.Errorf("active session after the student was removed: %v", act)
	}
}

// The material shown before the session opens is resolved the way starting
// the session will resolve it: the plan's explicit choice, else the
// curriculum position, else the plan's free-text note.
func TestPplResolveScanMaterial(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	course := uint(10)
	m1 := models.CourseMaterial{CourseID: course, SortOrder: 1, Title: "Pengenalan", Description: "Dasar", IsActive: true}
	m2 := models.CourseMaterial{CourseID: course, SortOrder: 2, Title: "Parkir", Description: "Mundur", IsActive: true}
	foreign := models.CourseMaterial{CourseID: 99, SortOrder: 2, Title: "Kursus Lain", IsActive: true}
	db.Create(&m1)
	db.Create(&m2)
	db.Create(&foreign)

	s := pplScanStudent(t, db, "Andi", "QRANDI22", ins.ID, 8, &course)
	out := time.Now().Add(-24 * time.Hour)
	db.Create(&models.StudentSession{StudentID: s.ID, InstructorID: ins.ID, CheckInTime: out.Add(-time.Hour), CheckOutTime: &out})

	material := func(code string) map[string]interface{} {
		t.Helper()
		_, body := pplScan(t, code, ins)
		m, _ := body["material"].(map[string]interface{})
		return m
	}

	// One finished meeting: meeting 2 draws the curriculum's second item.
	_, body := pplScan(t, "QRANDI22", ins)
	if body["meeting_number"] != float64(2) {
		t.Errorf("meeting %v, want 2", body["meeting_number"])
	}
	if m := material("QRANDI22"); m["title"] != "Parkir" || m["description"] != "Mundur" || m["note"] != "" {
		t.Errorf("curriculum position: %v", m)
	}

	// A plan for today that picks the first item explicitly wins, and carries
	// its note; the earliest plan of the day is the one shown.
	pplTodayPlan(t, db, s, "15:00", "sore", nil)
	pplTodayPlan(t, db, s, "08:00", "ulang materi 1", &m1.ID)
	_, body = pplScan(t, "QRANDI22", ins)
	if p := body["today_plan"].(map[string]interface{}); p["start_time"] != "08:00" || p["end_time"] != "23:00" {
		t.Errorf("today's plan: %v", p)
	}
	if m := material("QRANDI22"); m["title"] != "Pengenalan" || m["note"] != "ulang materi 1" {
		t.Errorf("plan's explicit choice: %v", m)
	}

	// A plan pointing at another course's material is not leaked; the
	// curriculum position is used instead.
	s2 := pplScanStudent(t, db, "Budi", "QRBUDI22", ins.ID, 8, &course)
	pplTodayPlan(t, db, s2, "09:00", "", &foreign.ID)
	if m := material("QRBUDI22"); m["title"] != "Pengenalan" {
		t.Errorf("foreign material choice: %v", m)
	}

	// A personalized course (no curriculum) shows just the instructor's note.
	s3 := pplScanStudent(t, db, "Citra", "QRCITRA2", ins.ID, 8, nil)
	pplTodayPlan(t, db, s3, "10:00", "latihan tanjakan", nil)
	if m := material("QRCITRA2"); m["title"] != "" || m["note"] != "latihan tanjakan" {
		t.Errorf("note-only material: %v", m)
	}
}
