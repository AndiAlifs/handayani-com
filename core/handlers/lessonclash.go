package handlers

// One lesson at a time, for the student AND for the instructor.
//
// Every booking path used to compare a new lesson only with the same
// student's other lessons, so one instructor could be booked for two
// students in the same hour. The rule here covers both, for every path that
// gives a lesson an instructor: the first lesson set when a student is
// created, a single booking, an edit, a recurring booking, and moving a
// student to another instructor.
//
// The decisions are pure functions over lessons already loaded:
// LearningPlan carries a Student association that cannot be migrated on the
// sqlite test database, so the rules are tested without one.

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// errBookingRefused unwinds a booking transaction whose handler has already
// written its refusal (a 409, 400 or 500) to the response.
var errBookingRefused = errors.New("booking refused")

// withInstructorLock runs fn in a transaction that first locks the
// instructor's users row, so bookings for one instructor happen one at a
// time. A check-then-insert without it let two bookings made at the same
// moment both see a free slot and both insert. Checks inside fn may read
// through database.DB: once the lock is held, every competing booking has
// committed. instructorID 0, or a database other than MySQL (the sqlite test
// suite), runs a plain transaction.
func withInstructorLock(instructorID uint, fn func(tx *gorm.DB) error) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		if instructorID != 0 && tx.Dialector.Name() == "mysql" {
			var locked uint
			if err := tx.Raw("SELECT id FROM users WHERE id = ? FOR UPDATE", instructorID).
				Scan(&locked).Error; err != nil {
				return err
			}
		}
		return fn(tx)
	})
}

// upcomingLessonsQuery selects the lessons that follow a student to a new
// instructor: planned, from today on. moveFuturePlansTx moves exactly these
// and respondIfInstructorMoveClashes checks exactly these, so the two cannot
// drift apart.
func upcomingLessonsQuery(db *gorm.DB, studentID uint) *gorm.DB {
	return db.Model(&models.LearningPlan{}).
		Where("student_id = ? AND scheduled_date >= ? AND status = ?", studentID, localMidnight(time.Now()), "planned")
}

// lessonClash is a booked lesson that a new one would overlap.
type lessonClash struct {
	Plan models.LearningPlan
	// SameStudent is false when the lesson is the instructor's, with a
	// different student.
	SameStudent bool
}

// findLessonClash returns the first lesson in sameDay that start–end
// overlaps. The student's own lessons are reported before the instructor's,
// because "this student is already booked" is the more useful answer.
// Cancelled lessons free their slot, and excludeID (the lesson being edited)
// is never compared with itself. studentID 0 means a student not created yet,
// so only the instructor's lessons can clash.
func findLessonClash(studentID uint, start, end string, sameDay []models.LearningPlan, excludeID uint) (lessonClash, bool) {
	var instructors *models.LearningPlan
	for i := range sameDay {
		p := &sameDay[i]
		if (excludeID != 0 && p.ID == excludeID) || p.Status == "cancelled" {
			continue
		}
		if !lessonsOverlap(start, end, p.StartTime, p.EndTime) {
			continue
		}
		if studentID != 0 && p.StudentID == studentID {
			return lessonClash{Plan: *p, SameStudent: true}, true
		}
		if instructors == nil {
			instructors = p
		}
	}
	if instructors != nil {
		return lessonClash{Plan: *instructors}, true
	}
	return lessonClash{}, false
}

// instructorMoveClashes lists the days (YYYY-MM-DD, local, sorted) on which
// one of the student's upcoming lessons would overlap a lesson the new
// instructor already teaches to someone else. theirs must not contain the
// student's own lessons.
func instructorMoveClashes(moving, theirs []models.LearningPlan) []string {
	byDay := make(map[string][]models.LearningPlan, len(theirs))
	for _, p := range theirs {
		day := lessonDay(p)
		byDay[day] = append(byDay[day], p)
	}
	seen := map[string]bool{}
	var days []string
	for _, m := range moving {
		day := lessonDay(m)
		if seen[day] {
			continue
		}
		if _, clash := findLessonClash(0, m.StartTime, m.EndTime, byDay[day], 0); clash {
			seen[day] = true
			days = append(days, day)
		}
	}
	sort.Strings(days)
	return days
}

// lessonDay is a lesson's calendar day in local time, the key every clash
// check groups by.
func lessonDay(p models.LearningPlan) string {
	return p.ScheduledDate.In(time.Local).Format("2006-01-02")
}

// localMidnight is the start of t's calendar day in local time.
func localMidnight(t time.Time) time.Time {
	d := t.In(time.Local)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local)
}

// slotLessonsQuery selects the lessons that can block a booking in [from,
// to): the student's and the instructor's, either of which may be 0 for
// "none" (nil when both are). Cancelled lessons are left out; they free their
// slot. The OR is parenthesised so the date range applies to both sides.
func slotLessonsQuery(db *gorm.DB, studentID, instructorID uint, from, to time.Time) *gorm.DB {
	q := db.Model(&models.LearningPlan{}).
		Where("status <> ? AND scheduled_date >= ? AND scheduled_date < ?", "cancelled", from, to)
	switch {
	case studentID != 0 && instructorID != 0:
		return q.Where("(student_id = ? OR instructor_id = ?)", studentID, instructorID)
	case studentID != 0:
		return q.Where("student_id = ?", studentID)
	case instructorID != 0:
		return q.Where("instructor_id = ?", instructorID)
	}
	return nil
}

// slotLessons loads what slotLessonsQuery selects.
func slotLessons(studentID, instructorID uint, from, to time.Time) ([]models.LearningPlan, error) {
	q := slotLessonsQuery(database.DB, studentID, instructorID, from, to)
	if q == nil {
		return nil, nil
	}
	var plans []models.LearningPlan
	err := q.Find(&plans).Error
	return plans, err
}

// lessonClashMessage says what a clash is with, in Indonesian. The other
// student is named: the manager needs to know which booking to move.
func lessonClashMessage(clash lessonClash) string {
	if clash.SameStudent {
		return fmt.Sprintf("Bentrok dengan jadwal murid ini pukul %s–%s di hari yang sama",
			clash.Plan.StartTime, clash.Plan.EndTime)
	}
	name := "murid lain"
	var other models.Student
	if err := database.DB.Select("name").First(&other, clash.Plan.StudentID).Error; err == nil && other.Name != "" {
		name = other.Name
	}
	return fmt.Sprintf("Instruktur sudah mengajar %s pukul %s–%s di hari yang sama",
		name, clash.Plan.StartTime, clash.Plan.EndTime)
}

// respondIfLessonClash answers 409 and returns true when start–end on day
// overlaps a lesson of the student's or of the instructor's.
func respondIfLessonClash(c *gin.Context, studentID, instructorID uint, day time.Time, start, end string, excludeID uint) bool {
	from := localMidnight(day)
	plans, err := slotLessons(studentID, instructorID, from, from.AddDate(0, 0, 1))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memeriksa jadwal"})
		return true
	}
	clash, ok := findLessonClash(studentID, start, end, plans, excludeID)
	if !ok {
		return false
	}
	c.JSON(http.StatusConflict, gin.H{"error": lessonClashMessage(clash)})
	return true
}

// respondIfInstructorMoveClashes answers 409 and returns true when moving the
// student's upcoming lessons to newInstructorID would double-book them. Call
// it under withInstructorLock(newInstructorID, ...) together with the move.
func respondIfInstructorMoveClashes(c *gin.Context, studentID, newInstructorID uint) bool {
	var moving []models.LearningPlan
	if err := upcomingLessonsQuery(database.DB, studentID).Find(&moving).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memeriksa jadwal murid"})
		return true
	}
	if len(moving) == 0 {
		return false
	}
	// Only the days the student's lessons fall on can clash, so the new
	// instructor's calendar is read for that span and no further.
	from, to := localMidnight(moving[0].ScheduledDate), localMidnight(moving[0].ScheduledDate)
	for _, m := range moving[1:] {
		d := localMidnight(m.ScheduledDate)
		if d.Before(from) {
			from = d
		}
		if d.After(to) {
			to = d
		}
	}
	instructors, err := slotLessons(0, newInstructorID, from, to.AddDate(0, 0, 1))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memeriksa jadwal instruktur"})
		return true
	}
	theirs := instructors[:0]
	for _, p := range instructors {
		if p.StudentID != studentID {
			theirs = append(theirs, p)
		}
	}
	days := instructorMoveClashes(moving, theirs)
	if len(days) == 0 {
		return false
	}
	shown := make([]string, 0, 5)
	for i, d := range days {
		if i == 5 {
			break
		}
		if t, err := time.ParseInLocation("2006-01-02", d, time.Local); err == nil {
			d = t.Format("02/01/2006")
		}
		shown = append(shown, d)
	}
	more := ""
	if len(days) > len(shown) {
		more = fmt.Sprintf(" dan %d tanggal lain", len(days)-len(shown))
	}
	c.JSON(http.StatusConflict, gin.H{
		"error": fmt.Sprintf("Instruktur baru sudah mengajar murid lain di jam yang sama pada %s%s. "+
			"Pindahkan atau batalkan jadwal itu dulu.", strings.Join(shown, ", "), more),
		"conflicts": days,
	})
	return true
}
