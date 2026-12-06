package handlers

import (
	"fmt"
	"net/http"
	"testing"

	"handayani-core/models"
)

// A manager who is also staff of an office they manage cannot decide their
// own leave or clock-in, and does not see them in their approval lists. The
// super admin, with nobody above them, still can.
func TestPass25ManagersCannotApproveTheirOwnRequests(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	// The branch head works at the office they manage.
	db.Model(&models.User{}).Where("id = ?", o.mgr.ID).Update("office_id", o.officeA.ID)
	db.Model(&models.User{}).Where("id = ?", o.super.ID).Update("office_id", o.officeA.ID)

	day := pplToday(0, 0)
	ownLeave := models.LeaveRequest{UserID: o.mgr.ID, StartDate: day, EndDate: day, Reason: "Keluarga", Status: "pending"}
	db.Create(&ownLeave)
	staffLeave := models.LeaveRequest{UserID: o.empA.ID, StartDate: day, EndDate: day, Reason: "Sakit", Status: "pending"}
	db.Create(&staffLeave)
	superLeave := models.LeaveRequest{UserID: o.super.ID, StartDate: day, EndDate: day, Reason: "Dinas", Status: "pending"}
	db.Create(&superLeave)
	ownClockIn := pplAttendance(t, db, o.mgr.ID, pplToday(7, 0), "pending")
	staffClockIn := pplAttendance(t, db, o.empA.ID, pplToday(7, 0), "pending")
	superClockIn := pplAttendance(t, db, o.super.ID, pplToday(7, 0), "pending")

	approve := `{"status":"approved"}`
	leave := func(id uint, as asUser) int {
		return callHandler(t, UpdateLeaveStatus, http.MethodPatch, "/leave/:id", fmt.Sprintf("/leave/%d", id), approve, as).Code
	}
	clockIn := func(id uint, as asUser) int {
		return callHandler(t, UpdateClockInStatus, http.MethodPatch, "/clockin/:id", fmt.Sprintf("/clockin/%d", id), approve, as).Code
	}

	// Their own lists leave their own requests out.
	for _, h := range []struct {
		name string
		call func() []interface{}
	}{
		{"leave", func() []interface{} {
			return pplData(t, callHandler(t, GetAllLeaveRequests, http.MethodGet, "/x", "/x", "", pplAs(o.mgr)))
		}},
		{"clock-in", func() []interface{} {
			return pplData(t, callHandler(t, GetPendingClockIns, http.MethodGet, "/x", "/x", "", pplAs(o.mgr)))
		}},
	} {
		for _, row := range h.call() {
			if uint(row.(map[string]interface{})["user_id"].(float64)) == o.mgr.ID {
				t.Errorf("%s list shows the manager their own request", h.name)
			}
		}
	}

	if got := leave(ownLeave.ID, pplAs(o.mgr)); got != http.StatusForbidden {
		t.Errorf("own leave: %d, want 403", got)
	}
	if got := clockIn(ownClockIn.ID, pplAs(o.mgr)); got != http.StatusForbidden {
		t.Errorf("own clock-in: %d, want 403", got)
	}
	var l models.LeaveRequest
	db.First(&l, ownLeave.ID)
	var a models.Attendance
	db.First(&a, ownClockIn.ID)
	if l.Status != "pending" || a.Status != "pending" {
		t.Fatalf("own requests decided: leave %q, clock-in %q", l.Status, a.Status)
	}

	// Their staff's requests, as before.
	if got := leave(staffLeave.ID, pplAs(o.mgr)); got != http.StatusOK {
		t.Errorf("staff leave: %d", got)
	}
	if got := clockIn(staffClockIn.ID, pplAs(o.mgr)); got != http.StatusOK {
		t.Errorf("staff clock-in: %d", got)
	}
	// Another manager's, by the super admin; and the super admin's own.
	for name, got := range map[string]int{
		"manager's leave by the super admin":    leave(ownLeave.ID, pplAs(o.super)),
		"manager's clock-in by the super admin": clockIn(ownClockIn.ID, pplAs(o.super)),
		"super admin's own leave":               leave(superLeave.ID, pplAs(o.super)),
		"super admin's own clock-in":            clockIn(superClockIn.ID, pplAs(o.super)),
	} {
		if got != http.StatusOK {
			t.Errorf("%s: %d", name, got)
		}
	}
}
