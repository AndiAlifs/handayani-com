package handlers

import (
	"fmt"
	"net/http"
	"testing"

	"handayani-core/models"
)

// A student's WhatsApp number is their login and the last four digits unlock
// their page: a value that is not a phone number locked them out for good,
// and their welcome message went to an undeliverable chat id.
func TestPass11StudentWhatsAppMustBeAPhoneNumber(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	create := func(phone string) (int, string) {
		body := fmt.Sprintf(`{"name":"Ani","instructor_id":%d,"total_quota_hours":4,"whatsapp":%q,"gender":"female"}`, ins.ID, phone)
		w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", body)
		return w.Code, w.Body.String()
	}
	for _, bad := range []string{"-", "abc", "0812", "021 555 1234"} {
		if code, body := create(bad); code != http.StatusBadRequest {
			t.Fatalf("create with %q: %d %s", bad, code, body)
		}
	}
	if n := stuCountStudents(t, db); n != 0 {
		t.Fatalf("a refused student was stored (%d rows)", n)
	}
	if code, body := create("0812 3456 7890"); code != http.StatusCreated {
		t.Fatalf("a valid number was refused: %d %s", code, body)
	}

	s := seedStudent(t, db, "Budi", ins.ID, 4)
	put := func(body string) (int, string) {
		w := stuAdmin(t, AdminUpdateStudent, http.MethodPut, "/students/:id", fmt.Sprintf("/students/%d", s.ID), body)
		return w.Code, w.Body.String()
	}
	if code, body := put(`{"whatsapp":"123"}`); code != http.StatusBadRequest {
		t.Fatalf("update to a non-number: %d %s", code, body)
	}
	if got := stuReload(t, db, s.ID); got.WhatsApp != s.WhatsApp {
		t.Fatalf("the refused number was stored: %q", got.WhatsApp)
	}

	// A number stored before the rule still lets the rest of the profile be
	// edited, as long as the form sends it back unchanged.
	db.Model(&models.Student{}).Where("id = ?", s.ID).Update("whats_app", "62123")
	if code, body := put(`{"name":"Budi Baru","whatsapp":"62123"}`); code != http.StatusOK {
		t.Fatalf("an unchanged legacy number blocked the edit: %d %s", code, body)
	}
}

// course_id has no database constraint, so an id the form still held after
// the course was deleted was stored as is: the student had no curriculum and
// was billed in hours whatever they had signed up for.
func TestPass11StudentCourseMustExist(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	course := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)

	create := func(courseID uint) (int, string) {
		body := fmt.Sprintf(`{"name":"Ani","instructor_id":%d,"total_quota_hours":4,"whatsapp":"081234567890","gender":"female","course_id":%d}`, ins.ID, courseID)
		w := stuAdmin(t, AdminCreateStudent, http.MethodPost, "/students", "/students", body)
		return w.Code, w.Body.String()
	}
	if code, body := create(course.ID + 100); code != http.StatusBadRequest {
		t.Fatalf("create with a missing course: %d %s", code, body)
	}
	if n := stuCountStudents(t, db); n != 0 {
		t.Fatalf("a refused student was stored (%d rows)", n)
	}
	if code, body := create(course.ID); code != http.StatusCreated {
		t.Fatalf("create with a real course: %d %s", code, body)
	}

	s := seedStudent(t, db, "Budi", ins.ID, 4)
	w := stuAdmin(t, AdminUpdateStudent, http.MethodPut, "/students/:id", fmt.Sprintf("/students/%d", s.ID),
		fmt.Sprintf(`{"course_id":%d}`, course.ID+100))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("update to a missing course: %d %s", w.Code, w.Body.String())
	}
	if got := stuReload(t, db, s.ID); got.CourseID != nil {
		t.Fatalf("the missing course was stored: %v", *got.CourseID)
	}
}
