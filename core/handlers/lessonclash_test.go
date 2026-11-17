package handlers

import (
	"reflect"
	"testing"
	"time"

	"handayani-core/models"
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
