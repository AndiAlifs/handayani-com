package handlers

// Quota units: whether a student's balance is counted in hours or in meetings.
//
// A driving course sells hours — the meter runs while the car moves, and a
// lesson that overruns costs the student the overrun. A sewing or language
// class sells meetings: a session is a session whether it took 90 minutes or
// 110, and deducting elapsed time would punish a student for a class that ran
// long through no fault of theirs.
//
// The unit comes from the student's course's category
// (course_categories.quota_unit). Both student columns hold values in that
// unit; remaining_quota_hours keeps its name because the roster export,
// payroll, the public page, the notification placeholders and the RAG sync all
// read it (design spec §4.2).
//
// The arithmetic here is pure for the reason sessionrules.go and quotarules.go
// are: AutoMigrate(&models.Student{}) cannot run on sqlite, because GORM
// follows the Instructor association and users.role is a MySQL enum. Anything
// that needs the database lives in the resolver at the bottom, which the tests
// do not touch.

import (
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"gorm.io/gorm"
)

// NormalizeQuotaUnit maps anything unrecognised — a blank column, a category
// that no longer exists, a student with no course — onto hours.
//
// Hours is the safe default because it is what every existing row already
// means: defaulting the other way would reinterpret balances that were
// recorded before units existed.
func NormalizeQuotaUnit(unit string) string {
	if unit == models.QuotaUnitMeetings {
		return models.QuotaUnitMeetings
	}
	return models.QuotaUnitHours
}

// DeductionFor is what one completed session costs the student.
//
// Under 'pertemuan' that is exactly one meeting, regardless of the clock. Under
// 'jam' it is elapsed time, which is the behaviour that predates units.
//
// Both are capped at the remaining balance, for the reason ComputeDeduction
// documents: deducted_hours is a ledger, so sum(deducted) must never exceed
// total_quota or any report that adds the column up will overstate it.
func DeductionFor(unit string, checkIn, checkOut time.Time, remainingQuota float64) float64 {
	if NormalizeQuotaUnit(unit) == models.QuotaUnitMeetings {
		if remainingQuota < 1 {
			// A partial meeting is still a meeting taught, but the ledger can
			// only record what the student had. Clamped at zero so a negative
			// balance cannot credit them.
			if remainingQuota <= 0 {
				return 0
			}
			return roundTo2(remainingQuota)
		}
		return 1
	}
	return ComputeDeduction(checkIn, checkOut, remainingQuota)
}

// PlanCommitmentFor is what a scheduled-but-not-yet-taught lesson reserves.
//
// It must agree with DeductionFor or scheduling drifts from billing: under
// 'pertemuan' a planned lesson holds one meeting, not the length of its time
// slot. Reserving clock hours against a meetings balance would let a student
// with 10 meetings book only three 3-hour lessons.
func PlanCommitmentFor(unit, startTime, endTime string) float64 {
	if NormalizeQuotaUnit(unit) == models.QuotaUnitMeetings {
		// One per lesson regardless of the slot, but still zero for a row whose
		// times are unparseable or inverted — planDurationHours treats those as
		// a bad row, and a bad row must not reserve quota either way.
		if planDurationHours(startTime, endTime) <= 0 {
			return 0
		}
		return 1
	}
	return planDurationHours(startTime, endTime)
}

// QuotaUnitFor returns the unit a student's balance is denominated in.
//
// Two lookups rather than a join: Student.CourseID is a soft FK into a table
// whose DDL belongs to backend/schema.sql, and CourseCategory joins to it by
// NAME, so there is no single foreign key to join along. Both are indexed
// primary-key/unique reads.
//
// Every failure resolves to hours, never to an error. A student's session must
// not be blocked from closing because their course was deleted — that would
// leave the lesson open and the quota never deducted.
func QuotaUnitFor(student models.Student) string {
	return QuotaUnitIn(database.DB, student)
}

// QuotaUnitIn is QuotaUnitFor read through db, for a booking that holds
// withInstructorLock and must keep every read on its own transaction.
func QuotaUnitIn(db *gorm.DB, student models.Student) string {
	if student.CourseID == nil || *student.CourseID == 0 {
		return models.QuotaUnitHours
	}
	var course models.Course
	if err := db.Select("category").
		Where("id = ?", *student.CourseID).Limit(1).Find(&course).Error; err != nil {
		return models.QuotaUnitHours
	}
	if course.Category == "" {
		return models.QuotaUnitHours
	}
	var category models.CourseCategory
	if err := db.Select("quota_unit").
		Where("name = ?", course.Category).Limit(1).Find(&category).Error; err != nil {
		return models.QuotaUnitHours
	}
	return NormalizeQuotaUnit(category.QuotaUnit)
}
