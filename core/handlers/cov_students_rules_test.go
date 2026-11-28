package handlers

// The database-backed halves of the scheduling and quota rules
// (lessonclash.go, quotarules.go, quotaunits.go, sessionrules.go), plus the
// failure answers of the lead sign-up and a few small branches the handler
// tests above do not reach.

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func stuGinContext() (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	return c, w
}

// ==================== lessonclash.go ====================

func TestStuSlotLessonsScopes(t *testing.T) {
	db := newTestDB(t)
	a := seedInstructor(t, db, "insa")
	b := seedInstructor(t, db, "insb")
	ani := seedStudent(t, db, "Ani", a.ID, 10)
	budi := seedStudent(t, db, "Budi", b.ID, 10)
	stuSeedPlan(t, db, ani.ID, a.ID, 1, "09:00", "10:00", "planned")
	stuSeedPlan(t, db, ani.ID, b.ID, 1, "11:00", "12:00", "planned") // with a substitute
	stuSeedPlan(t, db, budi.ID, b.ID, 1, "13:00", "14:00", "cancelled")
	stuSeedPlan(t, db, budi.ID, b.ID, 1, "15:00", "16:00", "completed")
	from, to := stuDay(t, 1), stuDay(t, 2)
	count := func(studentID, instructorID uint) int {
		t.Helper()
		plans, err := slotLessons(db, studentID, instructorID, from, to)
		if err != nil {
			t.Fatal(err)
		}
		return len(plans)
	}
	if got := count(ani.ID, 0); got != 2 {
		t.Errorf("the student's lessons: %d", got)
	}
	if got := count(0, b.ID); got != 2 {
		t.Errorf("the instructor's lessons (cancelled excluded): %d", got)
	}
	if got := count(budi.ID, a.ID); got != 2 {
		t.Errorf("student or instructor: %d", got)
	}
	if plans, err := slotLessons(db, 0, 0, from, to); plans != nil || err != nil {
		t.Errorf("neither student nor instructor: %v %v", plans, err)
	}
	if slotLessonsQuery(db, 0, 0, from, to) != nil {
		t.Error("a query with no scope must be nil")
	}
}

func TestStuLessonClashMessageAndFailure(t *testing.T) {
	db := newTestDB(t)
	gone := lessonClash{Plan: models.LearningPlan{StudentID: 999, StartTime: "09:00", EndTime: "10:00"}}
	if got := lessonClashMessage(db, gone); got != "Instruktur sudah mengajar murid lain pukul 09:00–10:00 di hari yang sama" {
		t.Fatalf("message for a student who no longer exists: %q", got)
	}

	stuFailWhen(t, db, "query", stuOnTable("learning_plans"))
	c, w := stuGinContext()
	if !respondIfLessonClash(c, db, 1, 1, stuDay(t, 1), "09:00", "10:00", 0) {
		t.Fatal("a failed calendar read let the booking through")
	}
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Gagal memeriksa jadwal") {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestStuRespondIfInstructorMoveClashes(t *testing.T) {
	db := newTestDB(t)
	a := seedInstructor(t, db, "insa")
	b := seedInstructor(t, db, "insb")
	s := seedStudent(t, db, "Ani", a.ID, 50)
	other := seedStudent(t, db, "Budi", b.ID, 50)

	c, w := stuGinContext()
	if respondIfInstructorMoveClashes(c, db, s.ID, b.ID) || w.Body.Len() != 0 {
		t.Fatalf("a student with nothing booked cannot clash: %s", w.Body.String())
	}

	// Seven upcoming lessons, out of date order, every one clashing.
	for _, day := range []int{5, 2, 8, 3, 4, 6, 7} {
		stuSeedPlan(t, db, s.ID, a.ID, day, "09:00", "10:00", "planned")
		stuSeedPlan(t, db, other.ID, b.ID, day, "09:30", "10:30", "planned")
	}
	stuSeedPlan(t, db, other.ID, b.ID, 9, "09:00", "10:00", "planned") // past the span: never read as a clash

	c, w = stuGinContext()
	if !respondIfInstructorMoveClashes(c, db, s.ID, b.ID) {
		t.Fatal("a move onto a full calendar went through")
	}
	got := decodeJSON(t, w)
	conflicts := got["conflicts"].([]interface{})
	if w.Code != http.StatusConflict || len(conflicts) != 7 || conflicts[0] != stuDate(2) || conflicts[6] != stuDate(8) {
		t.Fatalf("conflicts: %d %v", w.Code, got)
	}
	msg := got["error"].(string)
	first := stuDay(t, 2).Format("02/01/2006")
	if !strings.Contains(msg, first+", ") || !strings.HasSuffix(msg, " dan 2 tanggal lain. Pindahkan atau batalkan jadwal itu dulu.") ||
		strings.Contains(msg, stuDay(t, 8).Format("02/01/2006")) {
		t.Fatalf("message lists five dates and counts the rest: %q", msg)
	}
}

func TestStuWithInstructorLocks(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	calls := 0
	refused := errors.New("refused")
	err := withInstructorLocks([]uint{0, 3, 3, 1}, func(tx *gorm.DB) error {
		calls++
		tx.Create(&models.LearningPlan{StudentID: s.ID, InstructorID: ins.ID, ScheduledDate: stuDay(t, 1),
			StartTime: "09:00", EndTime: "10:00", Status: "planned"})
		return refused
	})
	if !errors.Is(err, refused) || calls != 1 || stuCountPlans(t, db, s.ID) != 0 {
		t.Fatalf("err %v, %d calls, %d lessons kept from a refused transaction", err, calls, stuCountPlans(t, db, s.ID))
	}
	if err := withInstructorLock(0, func(tx *gorm.DB) error {
		return tx.Create(&models.LearningPlan{StudentID: s.ID, InstructorID: ins.ID, ScheduledDate: stuDay(t, 1),
			StartTime: "09:00", EndTime: "10:00", Status: "planned"}).Error
	}); err != nil || stuCountPlans(t, db, s.ID) != 1 {
		t.Fatalf("committed transaction: %v, %d lessons", err, stuCountPlans(t, db, s.ID))
	}
	c, w := stuGinContext()
	respondBookingFailure(c, refused, "Gagal")
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Gagal") {
		t.Fatalf("an unexpected error must answer 500: %d %s", w.Code, w.Body.String())
	}
	c, w = stuGinContext()
	respondBookingFailure(c, errBookingRefused, "Gagal")
	if w.Body.Len() != 0 {
		t.Fatalf("a refusal already answered must not be answered twice: %s", w.Body.String())
	}
}

// ==================== quotarules.go / quotaunits.go / sessionrules.go ====================

func TestStuQuotaUnitResolution(t *testing.T) {
	db := newTestDB(t)
	sewing := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	uncategorised := models.Course{Specifics: "Tanpa kategori"}
	db.Create(&uncategorised)
	orphaned := models.Course{Category: "Kategori Terhapus"} // no category row by that name
	db.Create(&orphaned)
	zero := uint(0)
	withCourse := func(id uint) models.Student { return models.Student{CourseID: &id} }

	if got := QuotaUnitFor(withCourse(sewing.ID)); got != models.QuotaUnitMeetings {
		t.Fatalf("meetings course = %q", got)
	}
	for name, s := range map[string]models.Student{
		"no course":        {},
		"course id zero":   {CourseID: &zero},
		"deleted course":   withCourse(999),
		"blank category":   withCourse(uncategorised.ID),
		"unknown category": withCourse(orphaned.ID),
	} {
		if got := QuotaUnitIn(db, s); got != models.QuotaUnitHours {
			t.Errorf("%s = %q", name, got)
		}
	}
	// Every failure resolves to hours: a session must still be able to close.
	t.Run("course unreadable", func(t *testing.T) {
		stuFailWhen(t, db, "query", stuOnTable("courses"))
		if got := QuotaUnitFor(withCourse(sewing.ID)); got != models.QuotaUnitHours {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("category unreadable", func(t *testing.T) {
		stuFailWhen(t, db, "query", stuOnTable("course_categories"))
		if got := QuotaUnitFor(withCourse(sewing.ID)); got != models.QuotaUnitHours {
			t.Fatalf("got %q", got)
		}
	})
}

func TestStuAvailableQuotaHoursFor(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "11:30", "planned")
	stuSeedPlan(t, db, s.ID, ins.ID, 0, "13:00", "14:00", "planned")
	stuSeedPlan(t, db, s.ID, ins.ID, -1, "09:00", "12:00", "planned")   // missed: reserves nothing
	stuSeedPlan(t, db, s.ID, ins.ID, 2, "09:00", "12:00", "cancelled")  // freed
	stuSeedPlan(t, db, s.ID, ins.ID, -3, "09:00", "12:00", "completed") // already deducted
	if got, err := availableQuotaHoursFor(s); err != nil || got != 6.5 {
		t.Fatalf("available = %v, %v", got, err)
	}
	stuFailWhen(t, db, "query", stuOnTable("learning_plans"))
	if _, err := availableQuotaHoursFor(s); err == nil {
		t.Fatal("a failed read reported a balance")
	}
}

func TestStuComputeDeductionNeverCreditsANegativeBalance(t *testing.T) {
	in := time.Now().Add(-time.Hour)
	if got := ComputeDeduction(in, time.Now(), -2); got != 0 {
		t.Fatalf("deduction from a negative balance = %v", got)
	}
}

// A balance already below zero (a corrupt row) closes at zero, archived,
// rather than staying negative.
func TestStuEndStudentSessionClampsANegativeBalance(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&s).Update("remaining_quota_hours", -1)
	open := stuSeedSession(t, db, s.ID, ins.ID, time.Now().Add(-time.Hour), nil, 0)
	if w := stuEnd(t, ins.ID, fmt.Sprintf(`{"session_id":%d}`, open.ID)); w.Code != http.StatusOK {
		t.Fatalf("end: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.First(&got, open.ID)
	if st := stuReload(t, db, s.ID); got.DeductedHours != 0 || st.RemainingQuotaHours != 0 || st.IsActive {
		t.Fatalf("deducted %v, student %+v", got.DeductedHours, st)
	}
}

// ==================== calendar window ====================

// The week runs Monday to Sunday: on every day of it, Sunday included, the
// window starts the Monday on or before it. The month starts on the 1st.
func TestStuCalendarPeriod(t *testing.T) {
	loc := time.FixedZone("WITA", 8*3600)
	monday := time.Date(2026, 11, 23, 0, 0, 0, 0, loc) // a Monday
	for i := 0; i < 7; i++ {
		now := monday.AddDate(0, 0, i).Add(15*time.Hour + 30*time.Minute)
		start, end := calendarPeriod("week", now)
		if !start.Equal(monday) || !end.Equal(monday.AddDate(0, 0, 7)) {
			t.Errorf("%s: week %s – %s", now.Weekday(), start, end)
		}
	}
	// A week that crosses a month boundary, seen from its Sunday.
	start, end := calendarPeriod("week", time.Date(2026, 12, 6, 23, 59, 0, 0, loc))
	if want := time.Date(2026, 11, 30, 0, 0, 0, 0, loc); !start.Equal(want) || !end.Equal(want.AddDate(0, 0, 7)) {
		t.Errorf("week of Sunday 6 Dec: %s – %s", start, end)
	}
	for _, period := range []string{"month", "", "year"} {
		start, end := calendarPeriod(period, time.Date(2026, 12, 31, 22, 0, 0, 0, loc))
		if !start.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, loc)) || !end.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, loc)) {
			t.Errorf("period %q: %s – %s", period, start, end)
		}
	}
}

// ==================== small branches ====================

func TestStuToPublicMaterialCarriesFiles(t *testing.T) {
	m := models.CourseMaterial{SortOrder: 2, Title: "Mengetik", Description: "10 jari",
		Files: []models.MaterialFile{{ID: 7, StoredName: "secret-on-disk.pdf", OriginalName: "latihan.pdf", MimeType: "application/pdf", SizeBytes: 99}}}
	m.ID = 3
	got := toPublicMaterial(m)
	if got.ID != 3 || got.Title != "Mengetik" || len(got.Files) != 1 || got.Files[0].ID != 7 ||
		got.Files[0].OriginalName != "latihan.pdf" || got.Files[0].SizeBytes != 99 {
		t.Fatalf("public material: %+v", got)
	}
	if toPublicMaterialPtr(nil) != nil {
		t.Fatal("no material must stay nil")
	}
}

func TestStuAdminBulkCreateLearningPlanBooksOnlyTheChosenDays(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 50)
	body := fmt.Sprintf(`{"student_id":%d,"days_of_week":[1,6],"start_time":"09:00","end_time":"10:00","from_date":%q,"to_date":%q}`,
		s.ID, stuDate(1), stuDate(14))
	w := stuBulk(t, body)
	if w.Code != http.StatusCreated || decodeJSON(t, w)["created"] != 4.0 {
		t.Fatalf("Mondays and Saturdays over two weeks: %d %s", w.Code, w.Body.String())
	}
	var plans []models.LearningPlan
	db.Where("student_id = ?", s.ID).Find(&plans)
	for _, p := range plans {
		if wd := p.ScheduledDate.In(time.Local).Weekday(); wd != time.Monday && wd != time.Saturday {
			t.Fatalf("booked on a %s", wd)
		}
	}
}

func TestStuPublicCreateLeadSaveFailures(t *testing.T) {
	prev := leadSignupLimiter
	leadSignupLimiter = newAttemptLimiter(time.Hour, maxLeadSignupsPerHour)
	t.Cleanup(func() { leadSignupLimiter = prev })
	post := func() *httptest.ResponseRecorder {
		body, ct := stuJSON(`{"name":"Ani Lestari","whatsapp":"0812-3456-7890"}`)
		return stuDo(t, PublicCreateLead, stuReq{method: http.MethodPost, route: "/leads", path: "/leads",
			body: body, contentType: ct, remoteAddr: "10.9.8.7:1111"})
	}
	t.Run("new lead cannot be written", func(t *testing.T) {
		db := newTestDB(t)
		stuFailWhen(t, db, "create", stuOnTable("students_crm"))
		if w := post(); w.Code != http.StatusInternalServerError || stuErrorText(t, w) != leadSaveFailedText {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("repeat sign-up cannot be noted", func(t *testing.T) {
		db := newTestDB(t)
		db.Create(&models.StudentCrm{Name: "Ani", Phone: "6281234567890", Status: "lead", Notes: "dari staf"})
		stuFailWhen(t, db, "update", stuOnTable("students_crm"))
		if w := post(); w.Code != http.StatusInternalServerError || stuErrorText(t, w) != leadSaveFailedText {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		var lead models.StudentCrm
		db.First(&lead)
		if lead.Notes != "dari staf" {
			t.Fatalf("notes changed by a failed save: %q", lead.Notes)
		}
	})
}
