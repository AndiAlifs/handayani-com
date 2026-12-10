package handlers

import (
	"testing"
	"time"

	"handayani-core/models"
)

// An archived student (quit, or out of quota) cannot open a session, but
// archiving leaves their planned lessons in place. The reminder still went
// to them, and their lesson stayed on the instructor's morning schedule.
func TestPass20ArchivedStudentsGetNoReminderAndLeaveTheSchedule(t *testing.T) {
	db, fx := msgNotifySetup(t)
	gone := models.Student{Name: "Bayu", InstructorID: fx.instructor.ID, WhatsApp: "081233334444",
		IsActive: true, RemainingQuotaHours: 4, TotalQuotaHours: 10, CourseID: &fx.course.ID}
	db.Create(&gone)
	db.Model(&models.Student{}).Where("id = ?", gone.ID).Update("is_active", false)

	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.Local)
	mine := msgPlan(t, db, fx, day, "11:00", "planned", false)
	theirs := models.LearningPlan{InstructorID: fx.instructor.ID, StudentID: gone.ID, ScheduledDate: day,
		StartTime: "11:30", EndTime: "12:30", Status: "planned"}
	db.Create(&theirs)

	msgEnable(t, db, NotifySessionReminder, 120, "{nama} {jam}")
	sendSessionReminders(day.Add(10 * time.Hour))
	rows := msgLogs(t, db)
	if len(rows) != 1 || *rows[0].ContextRefID != mine.ID {
		t.Fatalf("reminders = %+v, want only the active student's", rows)
	}
	var got models.LearningPlan
	db.First(&got, theirs.ID)
	if got.ReminderSent {
		t.Fatal("the archived student's lesson was marked reminded")
	}

	msgEnable(t, db, NotifyDailySchedule, 6*60, "{jumlah_murid}\n{jadwal}")
	sendDailySchedules(day.Add(6 * time.Hour))
	rows = msgLogs(t, db)
	if len(rows) != 2 || rows[1].Content != "1\n• 11.00–23.59 Ani" {
		t.Fatalf("daily schedule = %q, want the active student's lesson only", rows[len(rows)-1].Content)
	}
}
