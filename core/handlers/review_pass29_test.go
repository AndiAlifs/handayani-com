package handlers

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"handayani-core/models"
)

// While a lesson is in progress its hours stay reserved. Opening the session
// marks the lesson completed, which released its reservation, but the quota
// is only deducted at check-out: in between, the same hours could be booked
// again, promising the student more lessons than they had paid for.
func TestPass29ALessonInProgressKeepsItsReservation(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 3) // 3 hours left
	// Today's 2-hour lesson, and one more hour booked for tomorrow.
	stuSeedPlan(t, db, s.ID, ins.ID, 0, "08:00", "10:00", "planned")
	stuSeedPlan(t, db, s.ID, ins.ID, 1, "08:00", "09:00", "planned")

	available := func() float64 {
		var fresh models.Student
		db.First(&fresh, s.ID)
		got, err := availableQuotaHoursFor(fresh)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := available(); got != 0 {
		t.Fatalf("before the lesson: %v available, want 0", got)
	}

	w := callHandler(t, StartStudentSession, http.MethodPost, "/sessions/start", "/sessions/start",
		fmt.Sprintf(`{"student_id":%d}`, s.ID), stuAs(ins.ID))
	if w.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	var open models.StudentSession
	db.Where("student_id = ? AND check_out_time IS NULL", s.ID).First(&open)
	if open.ReservedQuota != 2 {
		t.Fatalf("the session holds %v, want the lesson's 2 hours", open.ReservedQuota)
	}
	// Mid-lesson nothing is free yet: the old code answered 2.
	if got := available(); got != 0 {
		t.Fatalf("during the lesson: %v available, want 0", got)
	}

	// Once checked out the deduction takes over from the reservation.
	out := time.Now()
	db.Model(&models.StudentSession{}).Where("id = ?", open.ID).Update("check_out_time", out)
	db.Model(&models.Student{}).Where("id = ?", s.ID).Update("remaining_quota_hours", 1)
	if got := available(); got != 0 {
		t.Fatalf("after the lesson: %v available, want 0 (1 left, 1 booked)", got)
	}
}

// A lesson with nothing planned today reserves nothing, and on a meetings
// course a planned lesson holds one meeting, as PlanCommitmentFor says.
func TestPass29ReservationFollowsTheQuotaUnit(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Budi", ins.ID, 5)
	course := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	db.Model(&models.Student{}).Where("id = ?", s.ID).Update("course_id", course.ID)
	db.First(&s, s.ID)

	var unplanned models.StudentSession
	applyPlannedMaterial(db, &unplanned, s, 1)
	if unplanned.ReservedQuota != 0 {
		t.Fatalf("no lesson today, reserved %v", unplanned.ReservedQuota)
	}
	stuSeedPlan(t, db, s.ID, ins.ID, 0, "13:00", "16:00", "planned")
	var planned models.StudentSession
	applyPlannedMaterial(db, &planned, s, 1)
	if planned.ReservedQuota != 1 {
		t.Fatalf("a 3-hour lesson on a meetings course reserved %v, want 1 meeting", planned.ReservedQuota)
	}
}
