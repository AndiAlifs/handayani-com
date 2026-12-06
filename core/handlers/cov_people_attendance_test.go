package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"gorm.io/gorm"
)

func pplClockIn(t *testing.T, u models.User, lat, lng float64) *httptest.ResponseRecorder {
	t.Helper()
	return callHandler(t, ClockIn, http.MethodPost, "/clock-in", "/clock-in",
		fmt.Sprintf(`{"latitude":%v,"longitude":%v}`, lat, lng), pplAs(u))
}

func pplTodayRow(t *testing.T, db *gorm.DB, userID uint) models.Attendance {
	t.Helper()
	var a models.Attendance
	if err := db.Where("user_id = ?", userID).Order("id DESC").First(&a).Error; err != nil {
		t.Fatalf("no attendance row for user %d: %v", userID, err)
	}
	return a
}

// An instructor's clock-in is always approved and never late or radius-checked:
// they teach on the road, not at an office.
func TestPplClockInInstructor(t *testing.T) {
	db := newTestDB(t)
	ins := pplUser(t, db, "guru", "instructor", nil)
	w := pplClockIn(t, ins, 0, 0)
	pplExpect(t, w, http.StatusOK, "")
	body := decodeJSON(t, w)
	if body["message"] != "Berhasil melakukan clock-in instruktur - Tanpa Lokasi GPS" || body["status"] != "approved" ||
		body["outside_radius"] != false || body["is_late"] != false {
		t.Errorf("response: %v", body)
	}
	if a := pplTodayRow(t, db, ins.ID); a.Status != "approved" || a.IsLate {
		t.Errorf("stored %+v", a)
	}

	ins2 := pplUser(t, db, "guru2", "instructor", nil)
	w = pplClockIn(t, ins2, -3.9, 122.5)
	if decodeJSON(t, w)["message"] != "Berhasil melakukan clock-in instruktur" {
		t.Errorf("with GPS: %s", w.Body.String())
	}

	// The second clock-in of the day is refused by the pre-check.
	pplExpect(t, pplClockIn(t, ins, 0, 0), http.StatusConflict, "sudah melakukan clock-in hari ini")
}

// When two requests race past the pre-check, the unique index is the
// authority: its violation reads as the same 409, anything else as a 500.
func TestPplClockInInsertFailures(t *testing.T) {
	dup := errors.New("Error 1062 (23000): Duplicate entry '7-2026-11-28' for key 'uniq_attendance_per_day'")
	for _, role := range []string{"instructor", "employee"} {
		for _, tc := range []struct {
			err  error
			code int
			msg  string
		}{
			{dup, http.StatusConflict, "sudah melakukan clock-in"},
			{errors.New("disk full"), http.StatusInternalServerError, "Failed to save attendance record"},
		} {
			t.Run(role+"/"+tc.msg, func(t *testing.T) {
				db := newTestDB(t)
				u := pplUser(t, db, "u", role, nil)
				pplUser(t, db, "mgr", "manager", nil)
				err := tc.err
				if e := db.Callback().Create().Before("gorm:create").Register("ppl_att_fail", func(tx *gorm.DB) {
					if tx.Statement.Table == "attendances" {
						_ = tx.AddError(err)
					}
				}); e != nil {
					t.Fatal(e)
				}
				pplExpect(t, pplClockIn(t, u, 0, 0), tc.code, tc.msg)
			})
		}
	}
}

func TestPplClockInEmployee(t *testing.T) {
	t.Run("bad body and unknown user", func(t *testing.T) {
		db := newTestDB(t)
		u := pplUser(t, db, "e", "employee", nil)
		pplExpect(t, callHandler(t, ClockIn, http.MethodPost, "/c", "/c", "", pplAs(u)), http.StatusBadRequest, "")
		pplExpect(t, callHandler(t, ClockIn, http.MethodPost, "/c", "/c", `{}`, asUser{ID: 999, Role: "employee"}),
			http.StatusUnauthorized, "User tidak ditemukan")
	})
	t.Run("no manager anywhere", func(t *testing.T) {
		db := newTestDB(t)
		u := pplUser(t, db, "e", "employee", nil)
		pplExpect(t, pplClockIn(t, u, 0, 0), http.StatusInternalServerError, "Manager tidak ditemukan")
	})
	t.Run("manager has no offices", func(t *testing.T) {
		db := newTestDB(t)
		pplUser(t, db, "mgr", "manager", nil)
		u := pplUser(t, db, "e", "employee", nil)
		pplExpect(t, pplClockIn(t, u, -3.9, 122.5), http.StatusBadRequest, "Lokasi kantor belum diatur")
	})
	t.Run("no GPS is accepted but flagged", func(t *testing.T) {
		db := newTestDB(t)
		pplUser(t, db, "mgr", "manager", nil)
		u := pplUser(t, db, "e", "employee", nil)
		w := pplClockIn(t, u, 0, 0)
		pplExpect(t, w, http.StatusOK, "")
		body := decodeJSON(t, w)
		if body["message"] != "Berhasil melakukan clock-in - Tanpa Lokasi GPS" || body["outside_radius"] != true ||
			body["office_used"] != "" || body["distance_meters"] != float64(-1) {
			t.Errorf("response: %v", body)
		}
		if a := pplTodayRow(t, db, u.ID); a.ApprovedOfficeID != nil {
			t.Errorf("no-GPS clock-in approved by office %v", *a.ApprovedOfficeID)
		}
	})
	t.Run("inside the radius of the employee's manager's office", func(t *testing.T) {
		db := newTestDB(t)
		pplUser(t, db, "first_mgr", "manager", nil) // the fallback must not be used
		mgr := pplUser(t, db, "mgr", "manager", nil)
		far := pplOffice(t, db, "Jauh", -6.17, 106.79, 300, "23:59")
		near := pplOffice(t, db, "Dekat", -3.98929, 122.50396, 300, "23:59")
		pplAssign(t, db, mgr.ID, far.ID)
		pplAssign(t, db, mgr.ID, near.ID)
		u := pplUser(t, db, "e", "employee", &near.ID)

		w := pplClockIn(t, u, -3.98930, 122.50397)
		pplExpect(t, w, http.StatusOK, "")
		body := decodeJSON(t, w)
		// 23:59 can never be strictly before the current minute, so not late.
		if body["message"] != "Berhasil melakukan clock-in" || body["outside_radius"] != false ||
			body["office_used"] != "Dekat" || body["is_late"] != false {
			t.Errorf("response: %v", body)
		}
		if a := pplTodayRow(t, db, u.ID); a.ApprovedOfficeID == nil || *a.ApprovedOfficeID != near.ID || a.Distance > 5 {
			t.Errorf("stored %+v", a)
		}
	})
	t.Run("late against the office start time", func(t *testing.T) {
		now := time.Now()
		if now.Hour() == 0 && now.Minute() == 0 {
			t.Skip("at 00:00 nobody can be late for a 00:00 start")
		}
		db := newTestDB(t)
		mgr := pplUser(t, db, "mgr", "manager", nil)
		office := pplOffice(t, db, "Pagi", -3.98929, 122.50396, 300, "00:00")
		pplAssign(t, db, mgr.ID, office.ID)
		u := pplUser(t, db, "e", "employee", &office.ID)
		w := pplClockIn(t, u, -3.98929, 122.50396)
		body := decodeJSON(t, w)
		mins := now.Hour()*60 + now.Minute()
		if body["is_late"] != true || body["minutes_late"].(float64) < float64(mins) ||
			!strings.Contains(body["message"].(string), " - Terlambat ") {
			t.Errorf("response: %v", body)
		}
		if a := pplTodayRow(t, db, u.ID); !a.IsLate || a.MinutesLate < mins {
			t.Errorf("stored %+v", a)
		}
	})
	t.Run("unparsable start time computes no lateness", func(t *testing.T) {
		db := newTestDB(t)
		mgr := pplUser(t, db, "mgr", "manager", nil)
		office := pplOffice(t, db, "Rusak", -3.98929, 122.50396, 300, "8 pagi")
		pplAssign(t, db, mgr.ID, office.ID)
		u := pplUser(t, db, "e", "employee", &office.ID)
		if body := decodeJSON(t, pplClockIn(t, u, -3.98929, 122.50396)); body["is_late"] != false || body["outside_radius"] != false {
			t.Errorf("response: %v", body)
		}
	})
	t.Run("outside every radius reports the closest office", func(t *testing.T) {
		db := newTestDB(t)
		mgr := pplUser(t, db, "mgr", "manager", nil)
		a := pplOffice(t, db, "Kendari", -3.98929, 122.50396, 50, "00:00")
		b := pplOffice(t, db, "Makassar", -5.15187, 119.44655, 50, "00:00")
		pplAssign(t, db, mgr.ID, b.ID)
		pplAssign(t, db, mgr.ID, a.ID)
		// An employee whose office has no manager falls back to the first manager.
		orphanOffice := pplOffice(t, db, "Tanpa Manajer", 0, 0, 50, "08:00")
		u := pplUser(t, db, "e", "employee", &orphanOffice.ID)
		w := pplClockIn(t, u, -3.995, 122.51) // ~1 km from Kendari
		body := decodeJSON(t, w)
		if body["message"] != "Berhasil melakukan clock-in - Masuk diluar radius kantor" || body["outside_radius"] != true ||
			body["office_used"] != "Kendari" || body["is_late"] != false {
			t.Errorf("response: %v", body)
		}
		row := pplTodayRow(t, db, u.ID)
		if row.ApprovedOfficeID != nil || row.Distance < 500 || row.Distance > 2000 {
			t.Errorf("stored %+v", row)
		}
	})
}

func TestPplClockOut(t *testing.T) {
	db := newTestDB(t)
	u := pplUser(t, db, "e", "employee", nil)
	call := func(body string) *httptest.ResponseRecorder {
		return callHandler(t, ClockOut, http.MethodPost, "/clock-out", "/clock-out", body, pplAs(u))
	}
	pplExpect(t, call(""), http.StatusBadRequest, "")
	pplExpect(t, call(`{}`), http.StatusBadRequest, "belum melakukan clock-in")

	in := time.Now().Add(-2 * time.Hour)
	if in.Day() != time.Now().Day() {
		in = pplToday(0, 0)
	}
	// An already-closed duplicate from before the unique index must not hide
	// the open row: the open one is picked first.
	closedAt := in.Add(time.Minute)
	db.Create(&models.Attendance{UserID: u.ID, ClockInTime: in.Add(30 * time.Second), ClockOutTime: &closedAt, Status: "approved"})
	open := pplAttendance(t, db, u.ID, in, "approved")

	w := call(`{"latitude":-3.9,"longitude":122.5}`)
	pplExpect(t, w, http.StatusOK, "")
	var got models.Attendance
	db.First(&got, open.ID)
	wantHours := time.Since(in).Hours()
	if got.ClockOutTime == nil || got.WorkHours == nil || *got.WorkHours < wantHours-0.01 || *got.WorkHours > wantHours+0.01 ||
		got.LatitudeOut == nil || *got.LatitudeOut != -3.9 {
		t.Errorf("stored %+v", got)
	}
	if hours := decodeJSON(t, w)["work_hours"].(string); !strings.Contains(hours, ".") {
		t.Errorf("work_hours = %q, want two decimals", hours)
	}
	pplExpect(t, call(`{}`), http.StatusBadRequest, "sudah melakukan clock-out")

	// No GPS: the clock-out location stays empty rather than 0,0.
	u2 := pplUser(t, db, "e2", "employee", nil)
	open2 := pplAttendance(t, db, u2.ID, pplToday(0, 0), "approved")
	pplExpect(t, callHandler(t, ClockOut, http.MethodPost, "/c", "/c", `{}`, pplAs(u2)), http.StatusOK, "")
	var got2 models.Attendance
	db.First(&got2, open2.ID)
	if got2.ClockOutTime == nil || got2.LatitudeOut != nil || got2.LongitudeOut != nil {
		t.Errorf("no-GPS clock-out: %+v", got2)
	}

	u3 := pplUser(t, db, "e3", "employee", nil)
	pplAttendance(t, db, u3.ID, pplToday(0, 0), "approved")
	pplFailTable(t, db, "update", "attendances")
	pplExpect(t, callHandler(t, ClockOut, http.MethodPost, "/c", "/c", `{}`, pplAs(u3)), http.StatusInternalServerError, "Gagal menyimpan clock-out")
}

func TestPplTodayAttendanceAndHistory(t *testing.T) {
	db := newTestDB(t)
	office := pplOffice(t, db, "Kantor", 1, 1, 100, "08:00")
	u := pplUser(t, db, "e", "employee", nil)
	other := pplUser(t, db, "x", "employee", nil)

	w := callHandler(t, GetTodayAttendance, http.MethodGet, "/t", "/t", "", pplAs(u))
	if body := decodeJSON(t, w); body["data"] != nil || body["message"] != "Belum melakukan clock-in hari ini" {
		t.Errorf("before clock-in: %v", body)
	}
	today := pplAttendance(t, db, u.ID, pplToday(0, 5), "approved")
	w = callHandler(t, GetTodayAttendance, http.MethodGet, "/t", "/t", "", pplAs(u))
	if data, _ := decodeJSON(t, w)["data"].(map[string]interface{}); data == nil || data["id"] != float64(today.ID) {
		t.Errorf("after clock-in: %s", w.Body.String())
	}

	for d := 1; d <= 3; d++ {
		db.Create(&models.Attendance{UserID: u.ID, ClockInTime: pplToday(7, 0).AddDate(0, 0, -d), Status: "approved", ApprovedOfficeID: &office.ID})
	}
	pplAttendance(t, db, other.ID, pplToday(7, 0), "approved")
	w = callHandler(t, GetMyAttendanceHistory, http.MethodGet, "/h", "/h?limit=2&offset=1", "", pplAs(u))
	pplExpect(t, w, http.StatusOK, "")
	body := decodeJSON(t, w)
	rows := body["data"].([]interface{})
	if body["total"] != float64(4) || body["limit"] != float64(2) || body["offset"] != float64(1) || len(rows) != 2 {
		t.Fatalf("history page: %v", body)
	}
	first := rows[0].(map[string]interface{})
	if first["approved_office"].(map[string]interface{})["name"] != "Kantor" {
		t.Errorf("office not preloaded: %v", first)
	}
	w = callHandler(t, GetMyAttendanceHistory, http.MethodGet, "/h", "/h", "", pplAs(u))
	if body := decodeJSON(t, w); body["limit"] != float64(50) || len(body["data"].([]interface{})) != 4 {
		t.Errorf("default page: %v", body)
	}
	// GORM reads -1 as "no limit"; the page is bounded instead.
	w = callHandler(t, GetMyAttendanceHistory, http.MethodGet, "/h", "/h?limit=-1&offset=-5", "", pplAs(u))
	if body := decodeJSON(t, w); body["limit"] != float64(50) || body["offset"] != float64(0) {
		t.Errorf("negative page: %v", body)
	}
	w = callHandler(t, GetMyAttendanceHistory, http.MethodGet, "/h", "/h?limit=100000", "", pplAs(u))
	if body := decodeJSON(t, w); body["limit"] != float64(200) {
		t.Errorf("huge page: %v", body)
	}

	pplFailIf(t, db, "query", func(tx *gorm.DB) bool {
		return tx.Statement.Table == "attendances" && len(tx.Statement.Preloads) > 0
	})
	pplExpect(t, callHandler(t, GetMyAttendanceHistory, http.MethodGet, "/h", "/h", "", pplAs(u)),
		http.StatusInternalServerError, "Gagal mengambil data absensi")
}
