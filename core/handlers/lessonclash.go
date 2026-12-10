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

// instructorChangedText answers a booking that read the student before a move
// to another instructor committed: the lesson would land on a calendar that
// is no longer theirs.
const instructorChangedText = "Instruktur murid ini baru saja diganti. Muat ulang halaman, lalu coba lagi."

// initialLessonIncompleteText refuses a new student's first lesson sent with
// only some of its date, start and end.
const initialLessonIncompleteText = "Untuk jadwal pertama, isi tanggal, jam mulai, dan jam selesai sekaligus. Atau kosongkan ketiganya."

// archivedStudentText refuses a lesson for an archived student: they cannot
// open a session, so the lesson could only ever turn into a missed one.
const archivedStudentText = "Murid ini sudah nonaktif. Aktifkan lagi muridnya sebelum membuat jadwal."

// respondBookingFailure finishes a handler whose locked booking returned err:
// a refusal has already been written, anything else is a 500 with msg.
func respondBookingFailure(c *gin.Context, err error, msg string) {
	if !errors.Is(err, errBookingRefused) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": msg})
	}
}

// withInstructorLock runs fn in a transaction that first locks the
// instructor's users row, so bookings for one instructor happen one at a
// time. A check-then-insert without it let two bookings made at the same
// moment both see a free slot and both insert.
//
// fn must read through tx, not database.DB: the checks then share the
// transaction's one connection, so a capped pool cannot leave the lock holder
// waiting for a second connection that the bookings queued behind it hold.
// instructorID 0, or a database other than Postgres (the sqlite test suite),
// runs a plain transaction.
func withInstructorLock(instructorID uint, fn func(tx *gorm.DB) error) error {
	return withInstructorLocks([]uint{instructorID}, fn)
}

// withInstructorLocks is withInstructorLock for several instructors at once,
// as moving a student needs: the old instructor (so a booking that read the
// student before the move waits for it) and the new one. Locks are taken in
// ascending id order, so two moves in opposite directions cannot deadlock.
func withInstructorLocks(instructorIDs []uint, fn func(tx *gorm.DB) error) error {
	ids := make([]uint, 0, len(instructorIDs))
	seen := map[uint]bool{}
	for _, id := range instructorIDs {
		if id != 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return database.DB.Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			for _, id := range ids {
				var locked uint
				if err := tx.Raw("SELECT id FROM users WHERE id = ? FOR UPDATE", id).
					Scan(&locked).Error; err != nil {
					return err
				}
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

// lessonOwesReminder reports whether an edit from before to after must clear
// reminder_sent. A lesson moved to another day or start time is owed a fresh
// reminder: one already sent named the old slot. So is a lesson put back on
// the calendar (a cancelled one reinstated): a reminder sent before it was
// cancelled was for a lesson that, as far as the student knows, is off.
func lessonOwesReminder(before, after models.LearningPlan) bool {
	if after.Status != "planned" {
		return false
	}
	return before.Status != "planned" ||
		!after.ScheduledDate.Equal(before.ScheduledDate) ||
		after.StartTime != before.StartTime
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

// slotLessons loads what slotLessonsQuery selects, through db.
func slotLessons(db *gorm.DB, studentID, instructorID uint, from, to time.Time) ([]models.LearningPlan, error) {
	q := slotLessonsQuery(db, studentID, instructorID, from, to)
	if q == nil {
		return nil, nil
	}
	var plans []models.LearningPlan
	err := q.Find(&plans).Error
	return plans, err
}

// lessonClashMessage says what a clash is with, in Indonesian. The other
// student is named: the manager needs to know which booking to move.
func lessonClashMessage(db *gorm.DB, clash lessonClash) string {
	if clash.SameStudent {
		return fmt.Sprintf("Bentrok dengan jadwal murid ini pukul %s–%s di hari yang sama. Pilih jam lain.",
			notifyClockText(clash.Plan.StartTime), notifyClockText(clash.Plan.EndTime))
	}
	name := "murid lain"
	var other models.Student
	if err := db.Select("name").First(&other, clash.Plan.StudentID).Error; err == nil && other.Name != "" {
		name = other.Name
	}
	return fmt.Sprintf("Instruktur sudah mengajar %s pukul %s–%s di hari yang sama. Pilih jam lain.",
		name, notifyClockText(clash.Plan.StartTime), notifyClockText(clash.Plan.EndTime))
}

// respondIfLessonClash answers 409 and returns true when start–end on day
// overlaps a lesson of the student's or of the instructor's. Reads through db,
// the booking's locked transaction.
func respondIfLessonClash(c *gin.Context, db *gorm.DB, studentID, instructorID uint, day time.Time, start, end string, excludeID uint) bool {
	from := localMidnight(day)
	plans, err := slotLessons(db, studentID, instructorID, from, from.AddDate(0, 0, 1))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Jadwal belum bisa diperiksa. Coba lagi sebentar lagi."})
		return true
	}
	clash, ok := findLessonClash(studentID, start, end, plans, excludeID)
	if !ok {
		return false
	}
	c.JSON(http.StatusConflict, gin.H{"error": lessonClashMessage(db, clash)})
	return true
}

// respondIfInstructorMoveClashes answers 409 and returns true when moving the
// student's upcoming lessons to newInstructorID would double-book them. Call
// it with the move's transaction, under withInstructorLocks of both the old
// and the new instructor.
func respondIfInstructorMoveClashes(c *gin.Context, db *gorm.DB, studentID, newInstructorID uint) bool {
	var moving []models.LearningPlan
	if err := upcomingLessonsQuery(db, studentID).Find(&moving).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Jadwal murid belum bisa diperiksa. Coba lagi sebentar lagi."})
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
	instructors, err := slotLessons(db, 0, newInstructorID, from, to.AddDate(0, 0, 1))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Jadwal instruktur belum bisa diperiksa. Coba lagi sebentar lagi."})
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
			d = notifyDay(t)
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
