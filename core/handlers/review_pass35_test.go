package handlers

import (
	"net/http"
	"testing"

	"handayani-core/models"
)

// A clock-in outside every office radius is recorded with no office, and its
// lateness is never judged. The team board counted it "on time", so someone
// who clocked in from home at 11:00 showed as punctual. It is its own state
// now; an instructor, who clocks in with no office by design, is unaffected.
func TestPass35OutsideRadiusIsNotOnTime(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	ins := pplUser(t, db, "ins_a", "instructor", &o.officeA.ID)
	db.Create(&models.Attendance{UserID: o.empA.ID, ClockInTime: pplToday(0, 3), Status: "approved"}) // no office
	db.Create(&models.Attendance{UserID: ins.ID, ClockInTime: pplToday(0, 4), Status: "approved"})

	w := callHandler(t, GetDailyAttendanceDashboard, http.MethodGet, "/x", "/x", "", pplAs(o.mgr))
	pplExpect(t, w, http.StatusOK, "")
	body := decodeJSON(t, w)
	status := map[string]interface{}{}
	for _, row := range body["data"].([]interface{}) {
		r := row.(map[string]interface{})
		status[r["username"].(string)] = r["status"]
	}
	if status["emp_a"] != "present_outside" {
		t.Errorf("outside every radius: %v, want present_outside", status["emp_a"])
	}
	if status["ins_a"] != "present_ontime" {
		t.Errorf("an instructor: %v, want present_ontime", status["ins_a"])
	}
	summary := body["summary"].(map[string]interface{})
	if summary["present_outside"] != float64(1) || summary["present_ontime"] != float64(1) {
		t.Errorf("summary = %v", summary)
	}
}
