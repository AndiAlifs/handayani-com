package handlers

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"handayani-core/models"
)

// A course at the widest the course screen accepts (category 64, specifics
// 255 characters) has a 322-character label. CRM, sessions and the website
// sign-up all store that label in course_name, which was varchar(128): the
// CRM screen refused the course, and on Postgres the sign-up's insert failed.
func TestPass37LongCourseLabelFitsCourseName(t *testing.T) {
	widest := models.Course{
		Category:  strings.Repeat("K", 64),
		Specifics: strings.Repeat("é", 255),
	}
	label := leadCourseLabel(widest)
	if n := utf8.RuneCountInString(label); n > maxCourseNameRunes {
		t.Fatalf("label is %d runes, limit %d", n, maxCourseNameRunes)
	}

	s := models.StudentCrm{Name: "Budi", CourseID: 1, CourseName: label}
	if msg := cleanCrmInput(&s); msg != "" {
		t.Fatalf("CRM refused the widest course's label: %q", msg)
	}

	in := sessionInput{
		StudentID: 1, StudentName: "Budi", InstructorID: 1, InstructorName: "Pak Dedi",
		CourseID: 1, CourseName: label,
		StartTime: "2026-12-08T09:00", EndTime: "2026-12-08T10:00",
		Status: "scheduled", SessionNumber: 1, TotalSessions: 10,
	}
	if msg := validateSessionInput(in); msg != "" {
		t.Fatalf("a session refused the widest course's label: %q", msg)
	}
	in.CourseName = strings.Repeat("x", maxCourseNameRunes+1)
	if msg := validateSessionInput(in); msg == "" {
		t.Fatal("a course name over the column width was accepted")
	}

	// The limit is the columns' width: the migration must widen both to it.
	sql, err := os.ReadFile("../database/migrations/0003_course_name_width.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"students_crm", "sessions"} {
		want := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN course_name TYPE varchar(%d);", table, maxCourseNameRunes)
		if !strings.Contains(string(sql), want) {
			t.Errorf("migration does not contain %q", want)
		}
	}
}

// A failed read of the chosen course was answered 400 "Kursus tidak
// ditemukan" (course not found), and the form shows the gateway's message: a
// visitor was told the course they picked from the live catalogue is gone.
func TestPass37FailedCourseLookupIsNotAMissingCourse(t *testing.T) {
	db := setupLeadDB(t)
	stuFailWhen(t, db, "query", stuOnTable("courses"))

	status, res := postLead(t, `{"name":"Siti Aminah","whatsapp":"081234567890","courseId":7}`)
	if status != http.StatusInternalServerError {
		t.Fatalf("status = %d (%q), want 500", status, res.Error)
	}
	if res.Error != leadSaveFailedText {
		t.Fatalf("error = %q, want the save-failed text", res.Error)
	}
	var n int64
	db.Model(&models.StudentCrm{}).Count(&n)
	if n != 0 {
		t.Fatalf("%d leads written after a failed course read", n)
	}

	// A course that really does not exist is still a 400. A fresh database,
	// without the injected failure.
	setupLeadDB(t)
	status, res = postLead(t, `{"name":"Siti Aminah","whatsapp":"081234567890","courseId":999}`)
	if status != http.StatusBadRequest || res.Error != "Kursus ini tidak ditemukan. Muat ulang halaman, lalu pilih kursus lagi." {
		t.Fatalf("missing course: status = %d, error = %q", status, res.Error)
	}
}
