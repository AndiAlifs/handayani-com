package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func lesson(id, student, instructor uint, day, start, end, status string) models.LearningPlan {
	d, _ := time.ParseInLocation("2006-01-02", day, time.Local)
	p := models.LearningPlan{
		InstructorID: instructor, StudentID: student, ScheduledDate: d,
		StartTime: start, EndTime: end, Status: status,
	}
	p.ID = id
	return p
}

func TestFindLessonClash(t *testing.T) {
	const student, instructor = 10, 7
	ownMorning := lesson(1, student, instructor, "2026-11-20", "08:00", "10:00", "planned")
	othersMidday := lesson(2, 11, instructor, "2026-11-20", "11:00", "13:00", "planned")
	othersCancelled := lesson(3, 12, instructor, "2026-11-20", "14:00", "16:00", "cancelled")
	sameDay := []models.LearningPlan{ownMorning, othersMidday, othersCancelled}

	cases := []struct {
		name       string
		studentID  uint
		start, end string
		excludeID  uint
		wantClash  bool
		wantSame   bool
		wantPlanID uint
	}{
		{"free slot", student, "16:00", "17:00", 0, false, false, 0},
		{"overlaps own lesson", student, "09:00", "10:30", 0, true, true, 1},
		{"instructor busy with another student", student, "12:00", "13:00", 0, true, false, 2},
		{"back to back is fine", student, "10:00", "11:00", 0, false, false, 0},
		{"cancelled lesson frees the slot", student, "14:00", "15:00", 0, false, false, 0},
		{"edit is not compared with itself", student, "08:30", "09:30", 1, false, false, 0},
		{"own lesson reported before the instructor's", student, "09:00", "12:00", 0, true, true, 1},
		{"new student: only the instructor counts", 0, "09:00", "10:00", 0, true, false, 1},
	}
	for _, c := range cases {
		got, ok := findLessonClash(c.studentID, c.start, c.end, sameDay, c.excludeID)
		if ok != c.wantClash {
			t.Errorf("%s: clash = %v, want %v", c.name, ok, c.wantClash)
			continue
		}
		if ok && (got.SameStudent != c.wantSame || got.Plan.ID != c.wantPlanID) {
			t.Errorf("%s: got plan %d sameStudent=%v, want plan %d sameStudent=%v",
				c.name, got.Plan.ID, got.SameStudent, c.wantPlanID, c.wantSame)
		}
	}
}

// The OR between the student and the instructor must stay inside its own
// parentheses, or the date range and status apply to one side only and every
// lesson the instructor ever had blocks the booking.
func TestSlotLessonsQueryGroupsTheOr(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2027, 3, 10, 0, 0, 0, 0, time.Local)
	stmt := slotLessonsQuery(db, 10, 7, from, from.AddDate(0, 0, 1)).
		Find(&[]models.LearningPlan{}).Statement
	sql := stmt.SQL.String()

	group := regexp.MustCompile(`\(student_id = \? OR instructor_id = \?\)`)
	if !group.MatchString(sql) {
		t.Fatalf("OR is not parenthesised:\n%s", sql)
	}
	if rest := group.ReplaceAllString(sql, ""); strings.Contains(strings.ToUpper(rest), " OR ") {
		t.Errorf("an OR outside the student/instructor group:\n%s", sql)
	}
	for _, want := range []string{"status <> ?", "scheduled_date >= ?", "scheduled_date < ?"} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q:\n%s", want, sql)
		}
	}
	if q := slotLessonsQuery(db, 0, 0, from, from); q != nil {
		t.Error("with neither a student nor an instructor there is nothing to select")
	}
}

func TestInstructorMoveClashes(t *testing.T) {
	const student, newInstructor = 10, 8
	moving := []models.LearningPlan{
		lesson(1, student, 7, "2026-11-20", "08:00", "10:00", "planned"),
		lesson(2, student, 7, "2026-11-21", "08:00", "10:00", "planned"),
		lesson(3, student, 7, "2026-11-22", "08:00", "10:00", "planned"),
		lesson(4, student, 7, "2026-11-22", "13:00", "14:00", "planned"),
	}
	theirs := []models.LearningPlan{
		lesson(20, 30, newInstructor, "2026-11-22", "09:00", "11:00", "planned"), // overlaps lesson 3
		lesson(21, 31, newInstructor, "2026-11-20", "10:00", "12:00", "planned"), // back to back: fine
		lesson(22, 32, newInstructor, "2026-11-22", "13:30", "14:30", "planned"), // same day as 22nd again
	}
	got := instructorMoveClashes(moving, theirs)
	want := []string{"2026-11-22"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("instructorMoveClashes = %v, want %v (each day once, back-to-back allowed)", got, want)
	}
	if got := instructorMoveClashes(moving, nil); len(got) != 0 {
		t.Errorf("an instructor with no lessons cannot clash, got %v", got)
	}
}

func TestLessonOwesReminder(t *testing.T) {
	base := lesson(1, 10, 7, "2027-03-12", "09:00", "10:00", "planned")
	with := func(f func(p *models.LearningPlan)) models.LearningPlan {
		p := base
		f(&p)
		return p
	}
	cases := []struct {
		name          string
		before, after models.LearningPlan
		want          bool
	}{
		{"nothing changed", base, base, false},
		{"only lengthened", base, with(func(p *models.LearningPlan) { p.EndTime = "11:00" }), false},
		{"moved to another day", base, with(func(p *models.LearningPlan) {
			p.ScheduledDate = lesson(0, 0, 0, "2027-03-13", "", "", "").ScheduledDate
		}), true},
		{"moved to another start", base, with(func(p *models.LearningPlan) { p.StartTime = "08:00" }), true},
		{"cancelled lesson reinstated in place", with(func(p *models.LearningPlan) { p.Status = "cancelled" }), base, true},
		{"cancelled and moved", base, with(func(p *models.LearningPlan) {
			p.Status, p.StartTime = "cancelled", "08:00"
		}), false},
		{"marked completed", base, with(func(p *models.LearningPlan) { p.Status = "completed" }), false},
	}
	for _, tc := range cases {
		if got := lessonOwesReminder(tc.before, tc.after); got != tc.want {
			t.Errorf("%s: lessonOwesReminder = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBoolCount(t *testing.T) {
	if n := boolCount(); n != 0 {
		t.Errorf("boolCount() = %d", n)
	}
	if n := boolCount(true, false, true); n != 2 {
		t.Errorf("boolCount(true, false, true) = %d, want 2", n)
	}
}

// A first lesson sent with only some of its fields is refused before any
// lookup, rather than the student being created without it.
func TestAdminCreateStudentRefusesPartialFirstLesson(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prev := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = prev })

	base := `"name":"Uji","instructor_id":5,"total_quota_hours":4,"whatsapp":"081299990000","gender":"male"`
	for _, extra := range []string{
		`"initial_schedule_date":"2027-03-10"`,
		`"initial_schedule_date":"2027-03-10","initial_start_time":"09:00"`,
		`"initial_start_time":"09:00","initial_end_time":"10:00"`,
		`"initial_end_time":"10:00"`,
	} {
		r := gin.New()
		r.POST("/students", AdminCreateStudent)
		req := httptest.NewRequest(http.MethodPost, "/students", strings.NewReader("{"+base+","+extra+"}"))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var out struct{ Error string }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != http.StatusBadRequest || out.Error != initialLessonIncompleteText {
			t.Errorf("%s: got %d %q, want 400 %q", extra, w.Code, out.Error, initialLessonIncompleteText)
		}
	}
}
