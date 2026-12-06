package handlers

// Quota reservation rules for lesson scheduling.
//
// Pure by design, like sessionrules.go: a rule free of the database is tested
// by plain table cases, without building one.

import (
	"math"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"gorm.io/gorm"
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

// committedHours totals what is already promised to scheduled lessons, in the
// student's quota unit — clock hours under 'jam', one per lesson under
// 'pertemuan'. The name is kept for continuity with the column it reserves
// against; see PlanCommitmentFor.
func committedHours(unit string, slots []lessonSlot) float64 {
	total := 0.0
	for _, s := range slots {
		total += PlanCommitmentFor(unit, s.StartTime, s.EndTime)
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
func availableQuota(unit string, remainingQuotaHours float64, slots []lessonSlot) float64 {
	available := roundTo2(remainingQuotaHours - committedHours(unit, slots))
	if available < 0 {
		return 0
	}
	return available
}

// parseLessonDate reads a YYYY-MM-DD lesson date as LOCAL midnight.
//
// time.Parse yields UTC midnight, which the DSN's loc=Local stores as 07:00
// (WIB) or 08:00 (WITA) — and every "from this day" range then started at
// that hour, so lessons stored at midnight on the first day were invisible to
// the bulk clash check and the list filters. Local midnight is also what the
// seeder and the instructor screens write.
func parseLessonDate(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", s, time.Local)
}

// clockMinutes turns "HH:MM" into minutes since midnight.
func clockMinutes(hhmm string) (int, bool) {
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// lessonsOverlap reports whether two lessons on the same day share any time.
// Ends are exclusive, so 09:00–11:00 and 11:00–13:00 sit back to back without
// clashing. A time that does not parse never overlaps: handlers reject those
// before they get here.
func lessonsOverlap(aStart, aEnd, bStart, bEnd string) bool {
	as, ok1 := clockMinutes(aStart)
	ae, ok2 := clockMinutes(aEnd)
	bs, ok3 := clockMinutes(bStart)
	be, ok4 := clockMinutes(bEnd)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return false
	}
	return as < be && bs < ae
}

// lessonsThatFit is how many lessons costing perLesson fit in available, both
// in the student's quota unit (see PlanCommitmentFor).
//
// The epsilon absorbs float noise: 4.5 / 1.5 must be 3 lessons, not the 2 a
// 2.9999999 would floor to. A non-positive cost fits none rather than dividing
// by zero — PlanCommitmentFor returns 0 only for a bad time range.
func lessonsThatFit(available, perLesson float64) int {
	if perLesson <= 0 || available <= 0 {
		return 0
	}
	return int(math.Floor(available/perLesson + 1e-9))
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
	return availableQuotaHoursIn(database.DB, student)
}

// availableQuotaHoursIn is availableQuotaHoursFor read through db, so a
// booking holding withInstructorLock checks the quota inside its own
// transaction.
func availableQuotaHoursIn(db *gorm.DB, student models.Student) (float64, error) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	var plans []models.LearningPlan
	if err := db.
		Where("student_id = ? AND status = ? AND scheduled_date >= ?", student.ID, "planned", today).
		Find(&plans).Error; err != nil {
		return 0, err
	}

	slots := make([]lessonSlot, 0, len(plans))
	for _, p := range plans {
		slots = append(slots, lessonSlot{StartTime: p.StartTime, EndTime: p.EndTime})
	}
	// A lesson in progress: its plan is already marked completed, but the
	// quota is only deducted when the session closes, so what it reserved
	// still counts (StudentSession.ReservedQuota).
	var inProgress float64
	if err := db.Model(&models.StudentSession{}).
		Where("student_id = ? AND check_out_time IS NULL", student.ID).
		Select("COALESCE(SUM(reserved_quota), 0)").Scan(&inProgress).Error; err != nil {
		return 0, err
	}
	available := availableQuota(QuotaUnitIn(db, student), student.RemainingQuotaHours, slots) - inProgress
	if available < 0 {
		return 0, nil
	}
	return roundTo2(available), nil
}
