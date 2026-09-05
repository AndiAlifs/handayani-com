package handlers

// Quota reservation rules for lesson scheduling.
//
// Pure by design, like sessionrules.go: AutoMigrate(&Student{}) cannot run on
// sqlite (GORM follows the Instructor association and users.role is a MySQL
// enum), so these rules are only testable when kept free of the database.

import (
	"time"

	"handayani-core/database"
	"handayani-core/models"
)

// lessonSlot is a scheduled lesson's clock times, as stored — start_time and
// end_time are varchar "HH:MM" columns, not durations.
type lessonSlot struct {
	StartTime string
	EndTime   string
}

// planDurationHours returns a lesson's length in hours from its "HH:MM"
// strings. Unparseable or non-positive ranges return 0 rather than a negative
// or garbage value, so one bad row cannot inflate the available balance.
func planDurationHours(startTime, endTime string) float64 {
	start, err := time.Parse("15:04", startTime)
	if err != nil {
		return 0
	}
	end, err := time.Parse("15:04", endTime)
	if err != nil {
		return 0
	}
	hours := end.Sub(start).Hours()
	if hours <= 0 {
		return 0
	}
	return roundTo2(hours)
}

// committedHours totals the hours already promised to scheduled lessons.
func committedHours(slots []lessonSlot) float64 {
	total := 0.0
	for _, s := range slots {
		total += planDurationHours(s.StartTime, s.EndTime)
	}
	return roundTo2(total)
}

// availableQuota is what may still be scheduled: the remaining balance minus
// the hours already on the calendar.
//
// Scheduling must reserve against this rather than against remaining_quota_hours
// alone. Reserving against the raw balance let repeated calls book the same
// hours over and over, promising a student more lessons than they had paid for.
// Clamped at zero so an already over-committed student reads as full rather
// than negative.
func availableQuota(remainingQuotaHours float64, slots []lessonSlot) float64 {
	available := roundTo2(remainingQuotaHours - committedHours(slots))
	if available < 0 {
		return 0
	}
	return available
}

// availableQuotaHoursFor loads a student's future planned lessons and returns
// how many hours may still be scheduled for them.
//
// Takes the already-loaded student rather than an id: every caller has just
// fetched the row to validate the request, and re-reading it here both wasted a
// query and let the quota come from a later snapshot than the rest of the
// handler's checks.
//
// Only lessons from today onward count: past lessons have either been taught
// (already deducted from the balance by EndStudentSession) or missed.
func availableQuotaHoursFor(student models.Student) (float64, error) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	var plans []models.LearningPlan
	if err := database.DB.
		Where("student_id = ? AND status = ? AND scheduled_date >= ?", student.ID, "planned", today).
		Find(&plans).Error; err != nil {
		return 0, err
	}

	slots := make([]lessonSlot, 0, len(plans))
	for _, p := range plans {
		slots = append(slots, lessonSlot{StartTime: p.StartTime, EndTime: p.EndTime})
	}
	return availableQuota(student.RemainingQuotaHours, slots), nil
}
