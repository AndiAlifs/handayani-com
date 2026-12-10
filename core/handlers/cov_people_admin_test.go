package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// pplOrg is two offices, a regular manager over the first, a super admin, and
// one employee in each office.
type pplOrg struct {
	super, mgr, empA, empB models.User
	officeA, officeB       models.OfficeLocation
}

func pplSeedOrg(t *testing.T, db *gorm.DB) pplOrg {
	t.Helper()
	var o pplOrg
	o.officeA = pplOffice(t, db, "Kantor A", -3.98, 122.50, 300, "08:00")
	o.officeB = pplOffice(t, db, "Kantor B", -5.15, 119.44, 300, "08:00")
	o.super = pplSuper(t, db, "super")
	o.mgr = pplUser(t, db, "mgr", "manager", nil)
	pplAssign(t, db, o.mgr.ID, o.officeA.ID)
	o.empA = pplUser(t, db, "emp_a", "employee", &o.officeA.ID)
	o.empB = pplUser(t, db, "emp_b", "employee", &o.officeB.ID)
	return o
}

func pplAs(u models.User) asUser { return asUser{ID: u.ID, Role: u.Role} }

var pplGhost = asUser{ID: 9999, Role: "manager"}

// The three list screens (records, pending clock-ins, leave) all scope a
// regular manager to their offices' employees, and show a super admin
// everything.
func TestPplAdminListsAreOfficeScoped(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	pplAttendance(t, db, o.empA.ID, pplToday(7, 0), "pending")
	pplAttendance(t, db, o.empB.ID, pplToday(8, 0), "pending")
	pplAttendance(t, db, o.empA.ID, pplToday(7, 0).AddDate(0, 0, -1), "approved")
	day := pplToday(0, 0)
	db.Create(&models.LeaveRequest{UserID: o.empA.ID, StartDate: day, EndDate: day, Reason: "sakit", Status: "pending"})
	db.Create(&models.LeaveRequest{UserID: o.empB.ID, StartDate: day, EndDate: day, Reason: "cuti", Status: "pending"})

	get := func(h func(*gin.Context), as asUser) []interface{} {
		t.Helper()
		w := callHandler(t, h, http.MethodGet, "/x", "/x", "", as)
		pplExpect(t, w, http.StatusOK, "")
		return pplData(t, w)
	}

	if n := len(get(GetAllRecords, pplAs(o.super))); n != 3 {
		t.Errorf("super admin sees %d records, want 3", n)
	}
	recs := get(GetAllRecords, pplAs(o.mgr))
	if len(recs) != 2 {
		t.Fatalf("manager sees %d records, want their office's 2", len(recs))
	}
	first := recs[0].(map[string]interface{})
	if first["user"].(map[string]interface{})["username"] != "emp_a" {
		t.Errorf("record is not preloaded with its employee: %v", first["user"])
	}
	if !strings.HasPrefix(first["clock_in_time"].(string), pplToday(7, 0).Format("2006-01-02")) {
		t.Errorf("records are not newest first: %v", first["clock_in_time"])
	}

	if n := len(get(GetPendingClockIns, pplAs(o.super))); n != 2 {
		t.Errorf("super admin sees %d pending, want 2", n)
	}
	pend := get(GetPendingClockIns, pplAs(o.mgr))
	if len(pend) != 1 || pend[0].(map[string]interface{})["user_id"] != float64(o.empA.ID) {
		t.Errorf("manager's pending list = %v", pend)
	}

	if n := len(get(GetAllLeaveRequests, pplAs(o.super))); n != 2 {
		t.Errorf("super admin sees %d leaves, want 2", n)
	}
	leaves := get(GetAllLeaveRequests, pplAs(o.mgr))
	if len(leaves) != 1 {
		t.Fatalf("manager sees %d leaves, want 1", len(leaves))
	}
	lv := leaves[0].(map[string]interface{})
	user := lv["user"].(map[string]interface{})
	if lv["reason"] != "sakit" || lv["status"] != "pending" || user["username"] != "emp_a" ||
		user["full_name"] != "Nama emp_a" || lv["created_at"] == nil {
		t.Errorf("leave row = %v", lv)
	}

	// A manager with no office, and one whose office has no staff, see nothing.
	lonely := pplUser(t, db, "lonely", "manager", nil)
	empty := pplUser(t, db, "empty", "manager", nil)
	office := pplOffice(t, db, "Kantor Kosong", 1, 1, 100, "08:00")
	pplAssign(t, db, empty.ID, office.ID)
	for _, as := range []asUser{pplAs(lonely), pplAs(empty)} {
		for _, h := range []func(*gin.Context){GetAllRecords, GetPendingClockIns, GetAllLeaveRequests} {
			if got := get(h, as); len(got) != 0 {
				t.Errorf("manager %d sees %d rows with no staff in scope", as.ID, len(got))
			}
		}
	}

	// Unknown acting user.
	for _, h := range []func(*gin.Context){GetAllRecords, GetPendingClockIns, GetAllLeaveRequests} {
		pplExpect(t, callHandler(t, h, http.MethodGet, "/x", "/x", "", pplGhost), http.StatusUnauthorized, "Akun Anda tidak ditemukan")
	}
}

func TestPplAdminListsReportReadFailures(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	pplFailIf(t, db, "query", pplListQuery("attendances"))
	pplFailIf(t, db, "query", pplListQuery("leave_requests"))
	cases := []struct {
		h   func(*gin.Context)
		msg string
	}{
		{GetAllRecords, "Data absensi tidak bisa dimuat"},
		{GetPendingClockIns, "Daftar absen masuk yang menunggu persetujuan tidak bisa dimuat"},
		{GetAllLeaveRequests, "Data pengajuan cuti tidak bisa dimuat"},
	}
	for _, tc := range cases {
		for _, as := range []asUser{pplAs(o.super), pplAs(o.mgr)} {
			pplExpect(t, callHandler(t, tc.h, http.MethodGet, "/x", "/x", "", as), http.StatusInternalServerError, tc.msg)
		}
	}
}

func TestPplUpdateLeaveStatus(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	day := pplToday(0, 0)
	mk := func(userID uint, status string) models.LeaveRequest {
		l := models.LeaveRequest{UserID: userID, StartDate: day, EndDate: day, Reason: "r", Status: status}
		db.Create(&l)
		return l
	}
	leaveA := mk(o.empA.ID, "pending")
	leaveB := mk(o.empB.ID, "pending")
	done := mk(o.empA.ID, "approved")
	orphan := mk(4242, "pending")

	call := func(id interface{}, body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, UpdateLeaveStatus, http.MethodPatch, "/leave/:id", fmt.Sprintf("/leave/%v", id), body, as)
	}
	ok := `{"status":"approved"}`
	pplExpect(t, call("abc", ok, pplAs(o.mgr)), http.StatusNotFound, "")
	pplExpect(t, call(leaveA.ID, `{"status":"maybe"}`, pplAs(o.mgr)), http.StatusBadRequest, "")
	pplExpect(t, call(leaveA.ID, ok, pplGhost), http.StatusUnauthorized, "Akun Anda tidak ditemukan")
	pplExpect(t, call(99999, ok, pplAs(o.mgr)), http.StatusNotFound, "Pengajuan cuti tidak ditemukan")
	pplExpect(t, call(orphan.ID, ok, pplAs(o.super)), http.StatusNotFound, "Pengajuan cuti tidak ditemukan")
	pplExpect(t, call(leaveB.ID, ok, pplAs(o.mgr)), http.StatusForbidden, "di kantor Anda")
	pplExpect(t, call(done.ID, `{"status":"rejected"}`, pplAs(o.mgr)), http.StatusBadRequest, "sudah diputuskan")

	pplExpect(t, call(leaveA.ID, `{"status":"rejected"}`, pplAs(o.mgr)), http.StatusOK, "")
	var got models.LeaveRequest
	db.First(&got, leaveA.ID)
	if got.Status != "rejected" {
		t.Errorf("leave status %q after rejecting", got.Status)
	}

	pplFailTable(t, db, "update", "leave_requests")
	pplExpect(t, call(leaveB.ID, ok, pplAs(o.super)), http.StatusInternalServerError, "Keputusan cuti belum tersimpan")
}

func TestPplUpdateClockInStatus(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	attA := pplAttendance(t, db, o.empA.ID, pplToday(7, 0), "pending")
	attB := pplAttendance(t, db, o.empB.ID, pplToday(7, 0), "pending")
	done := pplAttendance(t, db, o.empA.ID, pplToday(7, 0).AddDate(0, 0, -1), "approved")
	orphan := pplAttendance(t, db, 4242, pplToday(7, 0), "pending")

	call := func(id interface{}, body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, UpdateClockInStatus, http.MethodPatch, "/clockin/:id", fmt.Sprintf("/clockin/%v", id), body, as)
	}
	ok := `{"status":"approved"}`
	pplExpect(t, call("1%20OR%201=1", ok, pplAs(o.mgr)), http.StatusNotFound, "")
	pplExpect(t, call(attA.ID, `{}`, pplAs(o.mgr)), http.StatusBadRequest, "")
	pplExpect(t, call(attA.ID, ok, pplGhost), http.StatusUnauthorized, "")
	pplExpect(t, call(99999, ok, pplAs(o.mgr)), http.StatusNotFound, "Data absen masuk tidak ditemukan")
	pplExpect(t, call(orphan.ID, ok, pplAs(o.super)), http.StatusNotFound, "Data absen masuk tidak ditemukan")
	pplExpect(t, call(attB.ID, ok, pplAs(o.mgr)), http.StatusForbidden, "di kantor Anda")
	pplExpect(t, call(done.ID, ok, pplAs(o.mgr)), http.StatusBadRequest, "Absen masuk ini sudah diputuskan")

	pplExpect(t, call(attA.ID, ok, pplAs(o.mgr)), http.StatusOK, "")
	var got models.Attendance
	db.First(&got, attA.ID)
	if got.Status != "approved" {
		t.Errorf("status %q after approving", got.Status)
	}

	pplFailTable(t, db, "update", "attendances")
	pplExpect(t, call(attB.ID, ok, pplAs(o.super)), http.StatusInternalServerError, "Keputusan absen masuk belum tersimpan")
}

func TestPplGetAllEmployees(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	get := func(as asUser) []interface{} {
		w := callHandler(t, GetAllEmployees, http.MethodGet, "/x", "/x", "", as)
		pplExpect(t, w, http.StatusOK, "")
		return pplData(t, w)
	}
	if n := len(get(pplAs(o.super))); n != 4 {
		t.Errorf("super admin sees %d users, want all 4", n)
	}
	mine := get(pplAs(o.mgr))
	if len(mine) != 1 {
		t.Fatalf("manager sees %d employees, want 1", len(mine))
	}
	emp := mine[0].(map[string]interface{})
	if emp["username"] != "emp_a" || emp["office"].(map[string]interface{})["name"] != "Kantor A" {
		t.Errorf("employee row = %v", emp)
	}
	if _, leaked := emp["PasswordHash"]; leaked {
		t.Error("password hash serialised")
	}
	lonely := pplUser(t, db, "lonely", "manager", nil)
	if n := len(get(pplAs(lonely))); n != 0 {
		t.Errorf("officeless manager sees %d employees", n)
	}
	pplExpect(t, callHandler(t, GetAllEmployees, http.MethodGet, "/x", "/x", "", pplGhost), http.StatusUnauthorized, "")

	pplFailIf(t, db, "query", pplListQuery("users"))
	for _, as := range []asUser{pplAs(o.super), pplAs(o.mgr)} {
		pplExpect(t, callHandler(t, GetAllEmployees, http.MethodGet, "/x", "/x", "", as), http.StatusInternalServerError, "Data karyawan tidak bisa dimuat")
	}
}

func TestPplCreateEmployee(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	inactive := pplOffice(t, db, "Tutup", 1, 1, 100, "08:00")
	db.Model(&inactive).Update("is_active", false)

	call := func(body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, CreateEmployee, http.MethodPost, "/employees", "/employees", body, as)
	}
	body := func(user, role string, office *uint) string {
		s := fmt.Sprintf(`{"username":%q,"full_name":"Baru","password":"rahasia1","role":%q`, user, role)
		if office != nil {
			s += fmt.Sprintf(`,"office_id":%d`, *office)
		}
		return s + "}"
	}

	pplExpect(t, call(`{"username":"x","password":"123","role":"employee"}`, pplAs(o.mgr)), http.StatusBadRequest, "")
	pplExpect(t, call(body("emp_a", "employee", nil), pplAs(o.mgr)), http.StatusConflict, "Username ini sudah dipakai")
	pplExpect(t, call(body("n1", "employee", nil), pplGhost), http.StatusUnauthorized, "")
	pplExpect(t, call(body("n1", "manager", nil), pplAs(o.mgr)), http.StatusForbidden, "Hanya super admin")
	pplExpect(t, call(body("n1", "employee", &inactive.ID), pplAs(o.super)), http.StatusBadRequest, "Kantor tidak ditemukan")
	pplExpect(t, call(body("n1", "employee", &o.officeB.ID), pplAs(o.mgr)), http.StatusForbidden, "di kantor yang Anda kelola")

	check := func(w *httptest.ResponseRecorder, wantRole string, wantOffice *uint) {
		t.Helper()
		pplExpect(t, w, http.StatusCreated, "")
		data := decodeJSON(t, w)["data"].(map[string]interface{})
		var u models.User
		db.Where("username = ?", data["username"]).First(&u)
		if u.Role != wantRole || (wantOffice == nil) != (u.OfficeID == nil) ||
			(wantOffice != nil && *u.OfficeID != *wantOffice) {
			t.Errorf("stored %+v, want role %s office %v", u, wantRole, wantOffice)
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("rahasia1")) != nil {
			t.Error("password not stored as a bcrypt hash of the input")
		}
		if wantOffice != nil && data["office"] == nil {
			t.Error("office not preloaded in the response")
		}
	}
	check(call(body("n_super", "manager", &o.officeB.ID), pplAs(o.super)), "manager", &o.officeB.ID)
	check(call(body("n_mine", "instructor", &o.officeA.ID), pplAs(o.mgr)), "instructor", &o.officeA.ID)
	// No office given: the manager's first office.
	check(call(body("n_auto", "employee", nil), pplAs(o.mgr)), "employee", &o.officeA.ID)
	// A super admin with no office of their own leaves it unset.
	check(call(body("n_none", "employee", nil), pplAs(o.super)), "employee", nil)

	long := fmt.Sprintf(`{"username":"n_long","password":%q,"role":"employee"}`, strings.Repeat("p", 73))
	pplExpect(t, call(long, pplAs(o.mgr)), http.StatusInternalServerError, "Karyawan belum tersimpan.")

	pplFailTable(t, db, "create", "users")
	pplExpect(t, call(body("n_fail", "employee", nil), pplAs(o.mgr)), http.StatusInternalServerError, "Karyawan belum tersimpan")
}

func TestPplUpdateEmployee(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	otherMgr := pplUser(t, db, "mgr2", "manager", &o.officeA.ID)
	inactive := pplOffice(t, db, "Tutup", 1, 1, 100, "08:00")
	db.Model(&inactive).Update("is_active", false)
	officeC := pplOffice(t, db, "Kantor C", 1, 1, 100, "08:00")
	pplAssign(t, db, o.mgr.ID, officeC.ID)

	call := func(id interface{}, body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, UpdateEmployee, http.MethodPut, "/employees/:id", fmt.Sprintf("/employees/%v", id), body, as)
	}
	empA := o.empA.ID
	pplExpect(t, call("x", `{}`, pplAs(o.mgr)), http.StatusNotFound, "")
	pplExpect(t, call(empA, `{"role":"boss"}`, pplAs(o.mgr)), http.StatusBadRequest, "")
	pplExpect(t, call(empA, `{}`, pplGhost), http.StatusUnauthorized, "")
	pplExpect(t, call(99999, `{}`, pplAs(o.mgr)), http.StatusNotFound, "Karyawan tidak ditemukan")
	pplExpect(t, call(o.empB.ID, `{}`, pplAs(o.mgr)), http.StatusForbidden, "di kantor Anda")
	pplExpect(t, call(otherMgr.ID, `{"password":"bajak123"}`, pplAs(o.mgr)), http.StatusForbidden, "akun manajer lain")
	pplExpect(t, call(empA, `{"username":"emp_b"}`, pplAs(o.mgr)), http.StatusConflict, "Username ini sudah dipakai")
	pplExpect(t, call(empA, `{"password":"123"}`, pplAs(o.mgr)), http.StatusBadRequest, "minimal 6")
	pplExpect(t, call(empA, fmt.Sprintf(`{"password":%q}`, strings.Repeat("p", 73)), pplAs(o.mgr)),
		http.StatusInternalServerError, "Perubahan data karyawan belum tersimpan.")
	pplExpect(t, call(empA, `{"role":"manager"}`, pplAs(o.mgr)), http.StatusForbidden, "mengubah peran")
	pplExpect(t, call(empA, fmt.Sprintf(`{"office_id":%d}`, inactive.ID), pplAs(o.super)), http.StatusBadRequest, "Kantor tidak ditemukan")
	pplExpect(t, call(empA, fmt.Sprintf(`{"office_id":%d}`, o.officeB.ID), pplAs(o.mgr)), http.StatusForbidden, "di kantor yang Anda kelola")

	// A regular manager edits their own employee: name, login, password, and
	// a move to another office they run. The same role is not a role change.
	w := call(empA, fmt.Sprintf(`{"username":"emp_a2","full_name":"Ani Baru","password":"barubaru","role":"employee","office_id":%d}`, officeC.ID), pplAs(o.mgr))
	pplExpect(t, w, http.StatusOK, "")
	var u models.User
	db.First(&u, empA)
	if u.Username != "emp_a2" || u.FullName != "Ani Baru" || *u.OfficeID != officeC.ID ||
		bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("barubaru")) != nil {
		t.Errorf("stored %+v", u)
	}
	if decodeJSON(t, w)["data"].(map[string]interface{})["office"] == nil {
		t.Error("office not preloaded in the response")
	}

	// A manager with no office of their own may still edit their own account
	// (TestPplUpdateEmployeeSelfWithoutOffice covers the limits); a super
	// admin may change roles and move anyone anywhere.
	pplExpect(t, call(o.mgr.ID, `{"full_name":"Saya Sendiri"}`, pplAs(o.mgr)), http.StatusOK, "")
	pplExpect(t, call(o.empB.ID, fmt.Sprintf(`{"role":"instructor","office_id":%d}`, o.officeA.ID), pplAs(o.super)), http.StatusOK, "")
	var moved models.User
	db.First(&moved, o.empB.ID)
	if moved.Role != "instructor" || *moved.OfficeID != o.officeA.ID {
		t.Errorf("super admin's change not stored: %+v", moved)
	}

	pplFailTable(t, db, "update", "users")
	pplExpect(t, call(o.empB.ID, `{"full_name":"Gagal"}`, pplAs(o.super)), http.StatusInternalServerError, "Perubahan data karyawan belum tersimpan")
}

// Demoting a super admin out of the manager role clears the flag, so promoting
// them back later does not silently restore super-admin power.
func TestPplUpdateEmployeeDemotionClearsSuperAdmin(t *testing.T) {
	db := newTestDB(t)
	boss := pplSuper(t, db, "boss")
	other := pplSuper(t, db, "other")
	call := func(id uint, body string) *httptest.ResponseRecorder {
		return callHandler(t, UpdateEmployee, http.MethodPut, "/employees/:id", fmt.Sprintf("/employees/%d", id), body, pplAs(boss))
	}

	pplExpect(t, call(other.ID, `{"role":"employee"}`), http.StatusOK, "")
	var u models.User
	db.First(&u, other.ID)
	if u.Role != "employee" || u.IsSuperAdmin {
		t.Fatalf("demoted account = role %q super %v, want employee without super admin", u.Role, u.IsSuperAdmin)
	}
	pplExpect(t, call(other.ID, `{"role":"manager"}`), http.StatusOK, "")
	db.First(&u, other.ID)
	if u.Role != "manager" || u.IsSuperAdmin {
		t.Fatalf("re-promoted account = role %q super %v, want a plain manager", u.Role, u.IsSuperAdmin)
	}
}

// A manager can edit their own account even though managers are otherwise a
// super admin's to manage — but only within their office scope.
func TestPplUpdateEmployeeSelfInScope(t *testing.T) {
	db := newTestDB(t)
	office := pplOffice(t, db, "Kantor", 1, 1, 100, "08:00")
	me := pplUser(t, db, "me", "manager", &office.ID)
	pplAssign(t, db, me.ID, office.ID)
	w := callHandler(t, UpdateEmployee, http.MethodPut, "/employees/:id", fmt.Sprintf("/employees/%d", me.ID),
		`{"full_name":"Nama Baru"}`, pplAs(me))
	pplExpect(t, w, http.StatusOK, "")
	var u models.User
	db.First(&u, me.ID)
	if u.FullName != "Nama Baru" {
		t.Errorf("own name not updated: %q", u.FullName)
	}
}

// A manager with no office of their own can still edit their own account,
// but not promote themselves or move into an office they do not manage.
func TestPplUpdateEmployeeSelfWithoutOffice(t *testing.T) {
	db := newTestDB(t)
	office := pplOffice(t, db, "Kantor", 1, 1, 100, "08:00")
	me := pplUser(t, db, "me", "manager", nil)
	self := fmt.Sprintf("/employees/%d", me.ID)
	call := func(body string) *httptest.ResponseRecorder {
		return callHandler(t, UpdateEmployee, http.MethodPut, "/employees/:id", self, body, pplAs(me))
	}
	pplExpect(t, call(`{"full_name":"Nama Baru"}`), http.StatusOK, "")
	var u models.User
	db.First(&u, me.ID)
	if u.FullName != "Nama Baru" {
		t.Errorf("own name not updated: %q", u.FullName)
	}
	pplExpect(t, call(`{"role":"employee"}`), http.StatusForbidden, "Hanya super admin")
	pplExpect(t, call(fmt.Sprintf(`{"office_id":%d}`, office.ID)), http.StatusForbidden, "di kantor yang Anda kelola")
}

func TestPplDeleteEmployee(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	call := func(id interface{}, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, DeleteEmployee, http.MethodDelete, "/employees/:id", fmt.Sprintf("/employees/%v", id), "", as)
	}
	pplExpect(t, call("-1", pplAs(o.mgr)), http.StatusNotFound, "")
	pplExpect(t, call(o.empA.ID, pplGhost), http.StatusUnauthorized, "")
	pplExpect(t, call(99999, pplAs(o.mgr)), http.StatusNotFound, "Karyawan tidak ditemukan")
	pplExpect(t, call(o.super.ID, pplAs(o.super)), http.StatusBadRequest, "Akun manajer tidak bisa dihapus")
	pplExpect(t, call(o.empB.ID, pplAs(o.mgr)), http.StatusForbidden, "di kantor Anda")

	// Everything the user owns goes with them, in one transaction.
	pplAttendance(t, db, o.empA.ID, pplToday(7, 0), "approved")
	db.Create(&models.LeaveRequest{UserID: o.empA.ID, StartDate: time.Now(), EndDate: time.Now(), Status: "pending"})
	pplAssign(t, db, o.empA.ID, o.officeA.ID) // left over from a former manager role
	pplExpect(t, call(o.empA.ID, pplAs(o.mgr)), http.StatusOK, "")
	for _, m := range []interface{}{&models.Attendance{}, &models.LeaveRequest{}} {
		var n int64
		db.Model(m).Where("user_id = ?", o.empA.ID).Count(&n)
		if n != 0 {
			t.Errorf("%d %T rows left behind", n, m)
		}
	}
	var assignments, users int64
	db.Model(&models.ManagerOffice{}).Where("manager_id = ?", o.empA.ID).Count(&assignments)
	db.Model(&models.User{}).Where("id = ?", o.empA.ID).Count(&users)
	if assignments != 0 || users != 0 {
		t.Errorf("left behind: %d office assignments, %d user rows", assignments, users)
	}
}

// The employee endpoint used to delete an instructor with none of
// DeleteInstructor's checks and leave their profile, schedule and course rows.
func TestPplDeleteEmployeeAppliesInstructorRules(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	call := func(id uint) *httptest.ResponseRecorder {
		return callHandler(t, DeleteEmployee, http.MethodDelete, "/employees/:id", fmt.Sprintf("/employees/%d", id), "", pplAs(o.mgr))
	}

	busy := pplUser(t, db, "sibuk", "instructor", &o.officeA.ID)
	seedStudent(t, db, "Aktif", busy.ID, 5)
	pplExpect(t, call(busy.ID), http.StatusConflict, "masih memegang murid aktif")

	free := pplUser(t, db, "bebas", "instructor", &o.officeA.ID)
	db.Create(&models.InstructorProfile{UserID: free.ID, IsPublic: true})
	db.Create(&models.InstructorScheduleSlot{InstructorID: free.ID, Day: "Senin", TimeSlot: "09.00 - 12.00", Status: slotAvailable})
	db.Create(&models.InstructorCourse{InstructorID: free.ID, CourseID: 2})
	pplExpect(t, call(free.ID), http.StatusOK, "")
	for _, c := range []struct {
		model interface{}
		col   string
	}{
		{&models.User{}, "id"}, {&models.InstructorProfile{}, "user_id"},
		{&models.InstructorScheduleSlot{}, "instructor_id"}, {&models.InstructorCourse{}, "instructor_id"},
	} {
		var n int64
		db.Model(c.model).Where(c.col+" = ?", free.ID).Count(&n)
		if n != 0 {
			t.Errorf("%T rows left behind: %d", c.model, n)
		}
	}
}

// Each step of the delete transaction rolls back on failure with its own
// message, and the user survives.
func TestPplDeleteEmployeeFailures(t *testing.T) {
	steps := []struct {
		table, msg string
	}{
		{"attendances", "riwayat absensinya tidak bisa dihapus"},
		{"leave_requests", "riwayat cutinya tidak bisa dihapus"},
		{"manager_offices", "penugasan kantornya tidak bisa dilepas"},
		{"users", "Karyawan belum terhapus"},
	}
	for _, s := range steps {
		t.Run(s.table, func(t *testing.T) {
			db := newTestDB(t)
			o := pplSeedOrg(t, db)
			pplFailTable(t, db, "delete", s.table)
			w := callHandler(t, DeleteEmployee, http.MethodDelete, "/employees/:id",
				fmt.Sprintf("/employees/%d", o.empA.ID), "", pplAs(o.super))
			pplExpect(t, w, http.StatusInternalServerError, s.msg)
			var n int64
			db.Model(&models.User{}).Where("id = ?", o.empA.ID).Count(&n)
			if n != 1 {
				t.Error("user deleted despite the failure")
			}
		})
	}
	t.Run("transaction cannot begin", func(t *testing.T) {
		db := newTestDB(t)
		o := pplSeedOrg(t, db)
		pplNoTx(t, db)
		w := callHandler(t, DeleteEmployee, http.MethodDelete, "/employees/:id",
			fmt.Sprintf("/employees/%d", o.empA.ID), "", pplAs(o.super))
		pplExpect(t, w, http.StatusInternalServerError, "Karyawan belum terhapus")
	})
}

func TestPplGetWorkHoursStatus(t *testing.T) {
	cases := []struct {
		hours *float64
		min   float64
		want  string
	}{
		{nil, 8, "-"},
		{pplPtr(8.0), 8, "Terpenuhi"},
		{pplPtr(9.0), 0, "Terpenuhi"}, // unset minimum falls back to 8
		{pplPtr(7.0), -1, "Tidak Terpenuhi (Kurang 1 jam)"},
		{pplPtr(6.0), 8, "Tidak Terpenuhi (Kurang 2 jam)"},
		{pplPtr(6.5), 8, "Tidak Terpenuhi (Kurang 1.5 jam)"},
	}
	for _, tc := range cases {
		if got := getWorkHoursStatus(tc.hours, tc.min); got != tc.want {
			t.Errorf("getWorkHoursStatus(%v, %v) = %q, want %q", tc.hours, tc.min, got, tc.want)
		}
	}
}

// Today's board: approved leave beats attendance, a pending leave does not
// count, late and on-time are told apart, and everyone else is absent.
func TestPplDailyAttendanceDashboard(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	onLeave := pplUser(t, db, "cuti", "employee", &o.officeA.ID)
	late := pplUser(t, db, "telat", "employee", &o.officeA.ID)
	pendingLeave := pplUser(t, db, "pending", "employee", &o.officeA.ID)
	day := pplToday(0, 0)
	db.Create(&models.LeaveRequest{UserID: onLeave.ID, StartDate: day, EndDate: day, Reason: "keluarga", Status: "approved"})
	db.Create(&models.LeaveRequest{UserID: pendingLeave.ID, StartDate: day, EndDate: day, Reason: "?", Status: "pending"})
	out := pplToday(16, 30)
	wh := 8.5
	db.Create(&models.Attendance{UserID: o.empA.ID, ClockInTime: pplToday(0, 1), ClockOutTime: &out, WorkHours: &wh, Status: "approved", ApprovedOfficeID: &o.officeA.ID})
	db.Create(&models.Attendance{UserID: late.ID, ClockInTime: pplToday(0, 2), IsLate: true, MinutesLate: 25, Status: "approved", ApprovedOfficeID: &o.officeA.ID})
	db.Model(&o.mgr).UpdateColumn("minimum_work_hours", 0)

	w := callHandler(t, GetDailyAttendanceDashboard, http.MethodGet, "/x", "/x", "", pplAs(o.mgr))
	pplExpect(t, w, http.StatusOK, "")
	body := decodeJSON(t, w)
	if body["minimum_work_hours"] != float64(8) {
		t.Errorf("minimum_work_hours = %v, want the fallback 8", body["minimum_work_hours"])
	}
	byUser := map[string]map[string]interface{}{}
	for _, row := range body["data"].([]interface{}) {
		r := row.(map[string]interface{})
		byUser[r["username"].(string)] = r
	}
	want := map[string]string{"emp_a": "present_ontime", "telat": "present_late", "cuti": "on_leave", "pending": "absent"}
	for user, status := range want {
		if byUser[user]["status"] != status {
			t.Errorf("%s is %v, want %s", user, byUser[user]["status"], status)
		}
	}
	if _, ok := byUser["emp_b"]; ok {
		t.Error("another office's employee is on the board")
	}
	if byUser["emp_a"]["work_hours_status"] != "Terpenuhi" || byUser["telat"]["minutes_late"] != float64(25) ||
		byUser["cuti"]["leave_reason"] != "keluarga" || byUser["telat"]["work_hours_status"] != "-" {
		t.Errorf("details: %v", byUser)
	}
	summary := body["summary"].(map[string]interface{})
	if summary["total"] != float64(4) || summary["present_ontime"] != float64(1) || summary["present_late"] != float64(1) ||
		summary["on_leave"] != float64(1) || summary["absent"] != float64(1) {
		t.Errorf("summary = %v", summary)
	}

	// A super admin sees every user, with their own minimum.
	db.Model(&o.super).UpdateColumn("minimum_work_hours", 9)
	w = callHandler(t, GetDailyAttendanceDashboard, http.MethodGet, "/x", "/x", "", pplAs(o.super))
	body = decodeJSON(t, w)
	if body["summary"].(map[string]interface{})["total"] != float64(7) || body["minimum_work_hours"] != float64(9) {
		t.Errorf("super admin board: %v", body["summary"])
	}

	lonely := pplUser(t, db, "lonely", "manager", nil)
	w = callHandler(t, GetDailyAttendanceDashboard, http.MethodGet, "/x", "/x", "", pplAs(lonely))
	body = decodeJSON(t, w)
	if len(body["data"].([]interface{})) != 0 || body["summary"].(map[string]interface{})["total"] != float64(0) {
		t.Errorf("officeless manager's board: %v", body)
	}
	pplExpect(t, callHandler(t, GetDailyAttendanceDashboard, http.MethodGet, "/x", "/x", "", pplGhost), http.StatusUnauthorized, "")

	pplFailIf(t, db, "query", pplListQuery("users"))
	for _, as := range []asUser{pplAs(o.super), pplAs(o.mgr)} {
		pplExpect(t, callHandler(t, GetDailyAttendanceDashboard, http.MethodGet, "/x", "/x", "", as),
			http.StatusInternalServerError, "Data karyawan tidak bisa dimuat")
	}
}
