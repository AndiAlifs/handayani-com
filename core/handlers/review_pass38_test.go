package handlers

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
)

// The SPA's interceptor treats any 401 as a dead session: it clears the token
// and opens the login page. These handlers answered 401 for any error reading
// the signed-in user's own row, so a database stutter signed people out, an
// employee in the middle of clocking in among them.
func TestPass38FailedReadOfTheSignedInUserDoesNotSignThemOut(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	stuFailWhen(t, db, "query", stuOnTable("users"))

	cases := []struct {
		name string
		h    gin.HandlerFunc
		body string
		as   asUser
	}{
		{"records", GetAllRecords, "", pplAs(o.mgr)},
		{"leave requests", GetAllLeaveRequests, "", pplAs(o.mgr)},
		{"pending clock-ins", GetPendingClockIns, "", pplAs(o.mgr)},
		{"employees", GetAllEmployees, "", pplAs(o.mgr)},
		{"team board", GetDailyAttendanceDashboard, "", pplAs(o.mgr)},
		{"minimum hours", GetMinimumWorkHours, "", pplAs(o.mgr)},
		{"save minimum hours", UpdateMinimumWorkHours, `{"minimum_work_hours":8}`, pplAs(o.mgr)},
		{"clock in", ClockIn, `{"latitude":-3.99,"longitude":122.5}`, pplAs(o.empA)},
	}
	for _, tc := range cases {
		method := http.MethodGet
		if tc.body != "" {
			method = http.MethodPost
		}
		w := callHandler(t, tc.h, method, "/x", "/x", tc.body, tc.as)
		if w.Code == http.StatusUnauthorized {
			t.Errorf("%s: a failed read answered 401, which signs the user out", tc.name)
			continue
		}
		pplExpect(t, w, http.StatusServiceUnavailable, currentUserUnavailableText)
	}
}

// An account that really is gone still gets 401.
func TestPass38MissingSignedInUserIsStillUnauthorized(t *testing.T) {
	newTestDB(t)
	for _, h := range []gin.HandlerFunc{GetAllRecords, GetMinimumWorkHours} {
		pplExpect(t, callHandler(t, h, http.MethodGet, "/x", "/x", "", pplGhost), http.StatusUnauthorized, "")
	}
}

// Which offices a manager covers, and which staff are in them, decides what
// every manager list shows. Those reads ignored their error, so a failed one
// answered an empty list: the attendance report, the approval queues and the
// team board read as "nothing here" when nothing had been read.
func TestPass38FailedScopeReadIsNotAnEmptyList(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	pplAttendance(t, db, o.empA.ID, pplToday(7, 0), "pending")

	t.Run("offices", func(t *testing.T) {
		stuFailWhen(t, db, "query", stuOnTable("manager_offices"))
		for name, h := range map[string]gin.HandlerFunc{
			"records": GetAllRecords, "leave requests": GetAllLeaveRequests,
			"pending clock-ins": GetPendingClockIns, "employees": GetAllEmployees,
			"team board": GetDailyAttendanceDashboard,
		} {
			w := callHandler(t, h, http.MethodGet, "/x", "/x", "", pplAs(o.mgr))
			if w.Code != http.StatusInternalServerError {
				t.Errorf("%s: %d %s, want 500", name, w.Code, w.Body.String())
				continue
			}
			pplExpect(t, w, http.StatusInternalServerError, managerScopeReadFailedText)
		}
	})

	t.Run("staff", func(t *testing.T) {
		for name, h := range map[string]gin.HandlerFunc{
			"records": GetAllRecords, "leave requests": GetAllLeaveRequests,
			"pending clock-ins": GetPendingClockIns,
		} {
			// The first users read is the manager's own row; the second is
			// the staff of their offices.
			t.Run(name, func(t *testing.T) {
				stuFailWhen(t, db, "query", stuNth(2, stuOnTable("users")))
				w := callHandler(t, h, http.MethodGet, "/x", "/x", "", pplAs(o.mgr))
				pplExpect(t, w, http.StatusInternalServerError, managerScopeReadFailedText)
			})
		}
	})
}
