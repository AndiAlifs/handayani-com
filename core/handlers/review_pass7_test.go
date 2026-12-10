package handlers

// Regression tests for the seventh 2026-12-07 review: approvals and clock-outs
// that wrote whole rows back, the employee save, CRM input, the sign-up note,
// and instructor field lengths.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"gorm.io/gorm"
)

// A second manager deciding the same leave request no longer replaces the
// first decision.
func TestPass7LeaveDecisionIsOnlyMadeOnce(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	day := pplToday(0, 0)
	leave := models.LeaveRequest{UserID: o.empA.ID, StartDate: day, EndDate: day, Reason: "r", Status: "pending"}
	db.Create(&leave)
	stuBeforeFirstUpdate(t, db, "leave_requests", func(tx *gorm.DB) {
		tx.Exec("UPDATE leave_requests SET status = 'approved' WHERE id = ?", leave.ID)
	})
	w := callHandler(t, UpdateLeaveStatus, http.MethodPatch, "/leave/:id", fmt.Sprintf("/leave/%d", leave.ID),
		`{"status":"rejected"}`, pplAs(o.mgr))
	pplExpect(t, w, http.StatusConflict, "sudah diputuskan")
	var got models.LeaveRequest
	db.First(&got, leave.ID)
	if got.Status != "approved" {
		t.Fatalf("the first decision was replaced: %q", got.Status)
	}
}

// Approving a clock-in keeps a clock-out made meanwhile.
func TestPass7ClockInDecisionKeepsAConcurrentClockOut(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	att := pplAttendance(t, db, o.empA.ID, pplToday(7, 0), "pending")
	out := pplToday(7, 0).Add(time.Hour)
	stuBeforeFirstUpdate(t, db, "attendances", func(tx *gorm.DB) {
		tx.Exec("UPDATE attendances SET clock_out_time = ?, work_hours = 1 WHERE id = ?", out, att.ID)
	})
	w := callHandler(t, UpdateClockInStatus, http.MethodPatch, "/clockin/:id", fmt.Sprintf("/clockin/%d", att.ID),
		`{"status":"approved"}`, pplAs(o.mgr))
	pplExpect(t, w, http.StatusOK, "")
	var got models.Attendance
	db.First(&got, att.ID)
	if got.Status != "approved" || got.ClockOutTime == nil || got.WorkHours == nil {
		t.Fatalf("after the approval: status %q, clock-out %v", got.Status, got.ClockOutTime)
	}
}

// A second manager approving a clock-in already rejected is refused.
func TestPass7ClockInDecisionIsOnlyMadeOnce(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	att := pplAttendance(t, db, o.empA.ID, pplToday(7, 0), "pending")
	stuBeforeFirstUpdate(t, db, "attendances", func(tx *gorm.DB) {
		tx.Exec("UPDATE attendances SET status = 'rejected' WHERE id = ?", att.ID)
	})
	w := callHandler(t, UpdateClockInStatus, http.MethodPatch, "/clockin/:id", fmt.Sprintf("/clockin/%d", att.ID),
		`{"status":"approved"}`, pplAs(o.mgr))
	pplExpect(t, w, http.StatusConflict, "sudah diputuskan")
	var got models.Attendance
	db.First(&got, att.ID)
	if got.Status != "rejected" {
		t.Fatalf("the first decision was replaced: %q", got.Status)
	}
}

// Clocking out keeps an approval made meanwhile.
func TestPass7ClockOutKeepsAConcurrentApproval(t *testing.T) {
	db := newTestDB(t)
	u := pplUser(t, db, "e", "employee", nil)
	att := pplAttendance(t, db, u.ID, pplToday(0, 0), "pending")
	stuBeforeFirstUpdate(t, db, "attendances", func(tx *gorm.DB) {
		tx.Exec("UPDATE attendances SET status = 'approved' WHERE id = ?", att.ID)
	})
	pplExpect(t, callHandler(t, ClockOut, http.MethodPost, "/c", "/c", `{}`, pplAs(u)), http.StatusOK, "")
	var got models.Attendance
	db.First(&got, att.ID)
	if got.Status != "approved" || got.ClockOutTime == nil {
		t.Fatalf("after the clock-out: status %q, clock-out %v", got.Status, got.ClockOutTime)
	}
}

// A second clock-out of the same row is refused rather than recorded again.
func TestPass7ClockOutOnlyOnce(t *testing.T) {
	db := newTestDB(t)
	u := pplUser(t, db, "e", "employee", nil)
	att := pplAttendance(t, db, u.ID, pplToday(0, 0), "approved")
	first := time.Now().Add(-time.Minute).Truncate(time.Second)
	stuBeforeFirstUpdate(t, db, "attendances", func(tx *gorm.DB) {
		tx.Exec("UPDATE attendances SET clock_out_time = ? WHERE id = ?", first, att.ID)
	})
	pplExpect(t, callHandler(t, ClockOut, http.MethodPost, "/c", "/c", `{}`, pplAs(u)),
		http.StatusBadRequest, "sudah absen pulang")
	var got models.Attendance
	db.First(&got, att.ID)
	if got.ClockOutTime == nil || !got.ClockOutTime.Equal(first) {
		t.Fatalf("the first clock-out was overwritten: %v", got.ClockOutTime)
	}
}

// Editing an employee writes only what changed, so columns saved in between
// survive.
func TestPass7UpdateEmployeeKeepsConcurrentColumns(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	stuBeforeFirstUpdate(t, db, "users", func(tx *gorm.DB) {
		tx.Exec("UPDATE users SET whats_app = '6281200001111', minimum_work_hours = 6 WHERE id = ?", o.empA.ID)
	})
	w := callHandler(t, UpdateEmployee, http.MethodPut, "/employees/:id", fmt.Sprintf("/employees/%d", o.empA.ID),
		`{"full_name":"Ani Baru"}`, pplAs(o.mgr))
	pplExpect(t, w, http.StatusOK, "")
	var got models.User
	db.First(&got, o.empA.ID)
	if got.FullName != "Ani Baru" || got.WhatsApp != "6281200001111" || got.MinimumWorkHours != 6 {
		t.Fatalf("stored %+v", got)
	}
	if data := decodeJSON(t, w)["data"].(map[string]interface{}); data["full_name"] != "Ani Baru" {
		t.Fatalf("response %v", data)
	}
}

// CRM cards are checked and their number normalised, so a sign-up from the
// same person finds the card staff typed in.
func TestPass7CrmInputIsCleaned(t *testing.T) {
	db := setupLeadDB(t)
	post := func(body string) (int, map[string]interface{}) {
		w := stuCall(t, CreateStudentCrm, http.MethodPost, "/crm", "/crm", body)
		return w.Code, decodeJSON(t, w)
	}
	for body, want := range map[string]string{
		`{"name":"  "}`: "Nama wajib diisi",
		`{"name":"` + strings.Repeat("a", 129) + `"}`:                                   "Nama terlalu panjang",
		`{"name":"A","phone":"` + strings.Repeat("1", 40) + `"}`:                        "Nomor telepon terlalu panjang",
		`{"name":"A","courseName":"` + strings.Repeat("k", maxCourseNameRunes+1) + `"}`: "Nama kursus terlalu panjang",
		`{"name":"A","status":"student"}`:                                               "Status tidak dikenal. Pilih status yang tersedia.",
		`{"name":"A","progressScore":101}`:                                              "Progres harus",
		`{"name":"A","progressScore":-1}`:                                               "Progres harus",
	} {
		if code, out := post(body); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), want) {
			t.Errorf("%.60s: %d %v, want %q", body, code, out, want)
		}
	}

	code, out := post(`{"name":" Budi ","phone":"+62 812-3456-7890","status":"lead"}`)
	if code != http.StatusCreated || out["phone"] != "6281234567890" || out["name"] != "Budi" {
		t.Fatalf("create: %d %v", code, out)
	}
	id := uint(out["id"].(float64))

	// The landing-page sign-up finds that card instead of opening a second.
	if _, created, status := saveLeadSignup("10.1.1.1", "Budi", "6281234567890", 0, "", time.Now()); status != 0 || created {
		t.Fatalf("sign-up: created %v, status %d; want the staff card reused", created, status)
	}
	var n int64
	db.Model(&models.StudentCrm{}).Count(&n)
	if n != 1 {
		t.Fatalf("%d cards for one person", n)
	}

	// A blank status on update keeps the card where it is.
	w := stuCall(t, UpdateStudentCrm, http.MethodPut, "/crm/:id", fmt.Sprintf("/crm/%d", id), `{"name":"Budi","phone":"0812 3456 7890"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	var card models.StudentCrm
	db.First(&card, id)
	if card.Status != "lead" || card.Phone != "6281234567890" {
		t.Fatalf("after update: %+v", card)
	}

	if w := stuCall(t, DeleteStudentCrm, http.MethodDelete, "/crm/:id", "/crm/9999", ""); w.Code != http.StatusNotFound {
		t.Fatalf("deleting a missing card: %d", w.Code)
	}
}

// A repeat sign-up appends its line to the notes as they are when it writes,
// not as they were when it read them.
func TestPass7RepeatSignupKeepsAConcurrentStaffNote(t *testing.T) {
	db := setupLeadDB(t)
	cols := []interface{}{"name", "phone", "course_id", "course_name", "status", "progress_score", "notes", "source"}
	lead := models.StudentCrm{Name: "Budi", Phone: "6281234567890", Status: "lead", Notes: "Lama.", Source: models.LeadSourceWebsite}
	db.Select(cols[0], cols[1:]...).Create(&lead)
	stuBeforeFirstUpdate(t, db, "students_crm", func(tx *gorm.DB) {
		tx.Exec("UPDATE students_crm SET notes = ? WHERE id = ?", "Lama.\nSudah ditelepon staf.", lead.ID)
	})
	if _, created, status := saveLeadSignup("10.1.1.2", "Budi", "6281234567890", 0, "", time.Now()); status != 0 || created {
		t.Fatalf("sign-up: created %v, status %d", created, status)
	}
	var got models.StudentCrm
	db.First(&got, lead.ID)
	if !strings.HasPrefix(got.Notes, "Lama.\nSudah ditelepon staf.\n[") || !strings.Contains(got.Notes, "Mendaftar lagi") {
		t.Fatalf("notes = %q", got.Notes)
	}

	// A blank card gets the line alone, with no leading newline.
	empty := models.StudentCrm{Name: "Citra", Phone: "6281299990000", Status: "lead", Notes: "  ", Source: models.LeadSourceManual}
	db.Select(cols[0], cols[1:]...).Create(&empty)
	saveLeadSignup("10.1.1.3", "Citra", "6281299990000", 0, "", time.Now())
	var blank models.StudentCrm
	db.First(&blank, empty.ID)
	if !strings.HasPrefix(blank.Notes, "[") {
		t.Fatalf("notes on a blank card = %q", blank.Notes)
	}
}

// Instructor fields longer than their columns get a 400 naming the problem.
func TestPass7InstructorFieldLengths(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	for body, want := range map[string]string{
		`{"name":"A","username":"a1","password":"rahasia","whatsapp":"` + strings.Repeat("8", 25) + `"}`: "WhatsApp paling banyak 24 karakter",
		`{"name":"A","username":"a2","password":"rahasia","gender":"` + strings.Repeat("g", 17) + `"}`:   "tidak dikenal",
		`{"name":"A","username":"a3","password":"rahasia","vehicle":"` + strings.Repeat("v", 65) + `"}`:  "kendaraan paling banyak",
	} {
		pplExpect(t, pplCreateIns(t, body, pplAs(o.mgr)), http.StatusBadRequest, want)
	}
}
