package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"handayani-core/models"
)

func pplOfficeCount(t *testing.T, list []interface{}) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for _, o := range list {
		names[o.(map[string]interface{})["name"].(string)] = true
	}
	return names
}

func TestPplGetAllOffices(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	closed := pplOffice(t, db, "Tutup", 1, 1, 100, "08:00")
	db.Model(&closed).Update("is_active", false)
	pplAssign(t, db, o.mgr.ID, closed.ID)

	get := func(as asUser) *httptest.ResponseRecorder {
		return callHandler(t, GetAllOffices, http.MethodGet, "/o", "/o", "", as)
	}
	if names := pplOfficeCount(t, pplData(t, get(pplAs(o.super)))); len(names) != 2 || names["Tutup"] {
		t.Errorf("super admin sees %v, want the two active offices", names)
	}
	if names := pplOfficeCount(t, pplData(t, get(pplAs(o.mgr)))); len(names) != 1 || !names["Kantor A"] {
		t.Errorf("manager sees %v, want their active office", names)
	}
	pplExpect(t, get(pplAs(o.empA)), http.StatusForbidden, "hanya bisa dibuka oleh manajer")
	pplExpect(t, get(pplGhost), http.StatusNotFound, "Akun Anda tidak ditemukan")
}

func TestPplCreateOffice(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	call := func(body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, CreateOffice, http.MethodPost, "/offices", "/offices", body, as)
	}
	valid := func(name string) string {
		return fmt.Sprintf(`{"name":%q,"address":"Jl. Uji","latitude":-3.9,"longitude":122.5,"allowed_radius_meters":150,"clock_in_time":"07:30"}`, name)
	}
	pplExpect(t, call(valid("X"), pplGhost), http.StatusNotFound, "Akun Anda tidak ditemukan")
	pplExpect(t, call(valid("X"), pplAs(o.empA)), http.StatusForbidden, "Hanya manajer")
	pplExpect(t, call(`{"name":"X"}`, pplAs(o.mgr)), http.StatusBadRequest, "")
	pplExpect(t, call(`{"name":"X","latitude":95,"longitude":122.5,"allowed_radius_meters":150,"clock_in_time":"07:30"}`, pplAs(o.mgr)),
		http.StatusBadRequest, "Koordinat kantor di luar jangkauan")

	w := call(valid("Kantor Baru"), pplAs(o.mgr))
	pplExpect(t, w, http.StatusCreated, "")
	id := uint(decodeJSON(t, w)["data"].(map[string]interface{})["id"].(float64))
	var stored models.OfficeLocation
	db.First(&stored, id)
	if stored.Name != "Kantor Baru" || stored.AllowedRadiusMeters != 150 || !stored.IsActive || stored.ClockInTime != "07:30" {
		t.Errorf("stored %+v", stored)
	}
	var n int64
	db.Model(&models.ManagerOffice{}).Where("manager_id = ? AND office_id = ?", o.mgr.ID, id).Count(&n)
	if n != 1 {
		t.Error("the new office was not assigned to its creator")
	}

	// Four offices is the cap.
	for i := 0; i < 2; i++ {
		pplExpect(t, call(valid(fmt.Sprintf("K%d", i)), pplAs(o.mgr)), http.StatusCreated, "")
	}
	pplExpect(t, call(valid("Kelima"), pplAs(o.mgr)), http.StatusBadRequest, "4 kantor, batas maksimalnya")

	pplFailTable(t, db, "create", "manager_offices")
	before := int64(0)
	db.Model(&models.OfficeLocation{}).Count(&before)
	pplExpect(t, call(valid("Yatim"), pplAs(o.super)), http.StatusInternalServerError, "tidak bisa ditugaskan kepada Anda")
	var after int64
	db.Model(&models.OfficeLocation{}).Count(&after)
	if after != before {
		t.Error("an office left behind with no manager after the assignment failed")
	}

	pplFailTable(t, db, "create", "office_locations")
	pplExpect(t, call(valid("Gagal"), pplAs(o.super)), http.StatusInternalServerError, "Kantor belum tersimpan")
}

func TestPplUpdateOffice(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	call := func(id interface{}, body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, UpdateOffice, http.MethodPut, "/offices/:id", fmt.Sprintf("/offices/%v", id), body, as)
	}
	pplExpect(t, call(o.officeA.ID, `{}`, pplGhost), http.StatusNotFound, "Akun Anda tidak ditemukan")
	pplExpect(t, call(o.officeB.ID, `{}`, pplAs(o.mgr)), http.StatusForbidden, "tidak termasuk kantor yang Anda kelola")
	pplExpect(t, call(99999, `{}`, pplAs(o.super)), http.StatusNotFound, "Kantor tidak ditemukan")
	pplExpect(t, call(o.officeA.ID, `[1]`, pplAs(o.mgr)), http.StatusBadRequest, "")
	// Judged after the merge: a radius of 0 would put nobody inside.
	pplExpect(t, call(o.officeA.ID, `{"allowed_radius_meters":0}`, pplAs(o.mgr)), http.StatusBadRequest, "Radius kantor")
	pplExpect(t, call(o.officeA.ID, `{"name":"   "}`, pplAs(o.mgr)), http.StatusBadRequest, "Nama kantor wajib diisi")
	pplExpect(t, call(o.officeA.ID, `{"clock_in_time":"8 pagi"}`, pplAs(o.mgr)), http.StatusBadRequest, "Jam masuk tidak terbaca")

	body := `{"name":"Kantor A2","address":"Jl. Baru","latitude":-4.0,"longitude":122.6,"allowed_radius_meters":75,"clock_in_time":"09:15"}`
	pplExpect(t, call(o.officeA.ID, body, pplAs(o.mgr)), http.StatusOK, "")
	var got models.OfficeLocation
	db.First(&got, o.officeA.ID)
	if got.Name != "Kantor A2" || got.Address != "Jl. Baru" || got.Latitude != -4.0 || got.Longitude != 122.6 ||
		got.AllowedRadiusMeters != 75 || got.ClockInTime != "09:15" {
		t.Errorf("stored %+v", got)
	}
	// A partial update leaves the rest alone.
	pplExpect(t, call(o.officeA.ID, `{"address":"Jl. Lain"}`, pplAs(o.mgr)), http.StatusOK, "")
	var partial models.OfficeLocation
	db.First(&partial, o.officeA.ID)
	if partial.Name != "Kantor A2" || partial.Address != "Jl. Lain" || partial.AllowedRadiusMeters != 75 {
		t.Errorf("partial update: %+v", partial)
	}

	pplFailTable(t, db, "update", "office_locations")
	pplExpect(t, call(o.officeB.ID, `{"name":"B2"}`, pplAs(o.super)), http.StatusInternalServerError, "Perubahan kantor belum tersimpan")
}

func TestPplAssignOfficeToManager(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	call := func(body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, AssignOfficeToManager, http.MethodPost, "/assign", "/assign", body, as)
	}
	body := func(mgr, office uint) string { return fmt.Sprintf(`{"manager_id":%d,"office_id":%d}`, mgr, office) }

	pplExpect(t, call(body(o.mgr.ID, o.officeB.ID), pplGhost), http.StatusNotFound, "Akun Anda tidak ditemukan")
	pplExpect(t, call(body(o.mgr.ID, o.officeB.ID), pplAs(o.mgr)), http.StatusForbidden, "Hanya super admin")
	pplExpect(t, call(`{"manager_id":1}`, pplAs(o.super)), http.StatusBadRequest, "")
	pplExpect(t, call(body(9999, o.officeB.ID), pplAs(o.super)), http.StatusNotFound, "Manajer tidak ditemukan")
	pplExpect(t, call(body(o.empA.ID, o.officeB.ID), pplAs(o.super)), http.StatusBadRequest, "Akun ini bukan manajer")
	pplExpect(t, call(body(o.mgr.ID, 9999), pplAs(o.super)), http.StatusNotFound, "Kantor tidak ditemukan")
	pplExpect(t, call(body(o.mgr.ID, o.officeA.ID), pplAs(o.super)), http.StatusBadRequest, "sudah ditugaskan")

	pplExpect(t, call(body(o.mgr.ID, o.officeB.ID), pplAs(o.super)), http.StatusCreated, "")
	var n int64
	db.Model(&models.ManagerOffice{}).Where("manager_id = ?", o.mgr.ID).Count(&n)
	if n != 2 {
		t.Errorf("manager has %d offices, want 2", n)
	}
	for i := 0; i < 2; i++ {
		extra := pplOffice(t, db, fmt.Sprintf("Extra%d", i), 1, 1, 100, "08:00")
		pplExpect(t, call(body(o.mgr.ID, extra.ID), pplAs(o.super)), http.StatusCreated, "")
	}
	fifth := pplOffice(t, db, "Kelima", 1, 1, 100, "08:00")
	pplExpect(t, call(body(o.mgr.ID, fifth.ID), pplAs(o.super)), http.StatusBadRequest, "4 kantor, batas maksimalnya")

	other := pplUser(t, db, "mgr2", "manager", nil)
	pplFailTable(t, db, "create", "manager_offices")
	pplExpect(t, call(body(other.ID, fifth.ID), pplAs(o.super)), http.StatusInternalServerError, "Penugasan kantor belum tersimpan")
}

func TestPplUnassignOfficeFromManager(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	call := func(body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, UnassignOfficeFromManager, http.MethodPost, "/unassign", "/unassign", body, as)
	}
	body := func(mgr, office uint) string { return fmt.Sprintf(`{"manager_id":%d,"office_id":%d}`, mgr, office) }

	pplExpect(t, call(body(o.mgr.ID, o.officeA.ID), pplGhost), http.StatusNotFound, "")
	pplExpect(t, call(body(o.mgr.ID, o.officeA.ID), pplAs(o.mgr)), http.StatusForbidden, "Hanya super admin")
	pplExpect(t, call(`{}`, pplAs(o.super)), http.StatusBadRequest, "")
	pplExpect(t, call(body(o.mgr.ID, o.officeA.ID), pplAs(o.super)), http.StatusBadRequest, "paling sedikit 1 kantor")

	pplAssign(t, db, o.mgr.ID, o.officeB.ID)
	pplExpect(t, call(body(o.mgr.ID, 9999), pplAs(o.super)), http.StatusNotFound, "Penugasan kantor ini tidak ditemukan")
	pplExpect(t, call(body(o.mgr.ID, o.officeA.ID), pplAs(o.super)), http.StatusOK, "")
	var left []models.ManagerOffice
	db.Where("manager_id = ?", o.mgr.ID).Find(&left)
	if len(left) != 1 || left[0].OfficeID != o.officeB.ID {
		t.Errorf("remaining assignments %+v, want only office B", left)
	}
}

func TestPplGetManagerAndEmployeeOffices(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)

	w := callHandler(t, GetManagerOffices, http.MethodGet, "/m", "/m", "", pplAs(o.mgr))
	if body := decodeJSON(t, w); body["count"] != float64(1) {
		t.Errorf("manager offices: %v", body)
	}

	emp := func(as asUser) *httptest.ResponseRecorder {
		return callHandler(t, GetEmployeeOffices, http.MethodGet, "/e", "/e", "", as)
	}
	pplExpect(t, emp(pplGhost), http.StatusNotFound, "Akun Anda tidak ditemukan")
	// emp_a's office is run by mgr: they see mgr's offices.
	if names := pplOfficeCount(t, pplData(t, emp(pplAs(o.empA)))); len(names) != 1 || !names["Kantor A"] {
		t.Errorf("emp_a sees %v", names)
	}
	// emp_b's office has no manager, so the first manager is used: the super
	// admin, who runs no office.
	if body := decodeJSON(t, emp(pplAs(o.empB))); body["count"] != float64(0) {
		t.Errorf("fallback manager without offices: %v", body)
	}

	db2 := newTestDB(t)
	lone := pplUser(t, db2, "lone", "employee", nil)
	pplExpect(t, emp(pplAs(lone)), http.StatusNotFound, "Belum ada manajer yang terdaftar")
}

func TestPplDeleteOffice(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	call := func(id interface{}, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, DeleteOffice, http.MethodDelete, "/offices/:id", fmt.Sprintf("/offices/%v", id), "", as)
	}
	pplExpect(t, call(o.officeA.ID, pplGhost), http.StatusNotFound, "Akun Anda tidak ditemukan")
	pplExpect(t, call(o.officeB.ID, pplAs(o.mgr)), http.StatusForbidden, "tidak termasuk kantor yang Anda kelola")
	pplExpect(t, call(99999, pplAs(o.super)), http.StatusNotFound, "Kantor tidak ditemukan")

	db.Create(&models.Attendance{UserID: o.empB.ID, ClockInTime: pplToday(7, 0), Status: "approved", ApprovedOfficeID: &o.officeB.ID})
	pplExpect(t, call(o.officeB.ID, pplAs(o.super)), http.StatusBadRequest, "riwayat absensi")

	// emp_a still works there: deleting would strand them outside every
	// manager's scope, with ClockIn judging them against a stranger's offices.
	pplExpect(t, call(o.officeA.ID, pplAs(o.mgr)), http.StatusBadRequest, "masih punya karyawan")
	db.Model(&models.User{}).Where("id = ?", o.empA.ID).Update("office_id", o.officeB.ID)

	pplExpect(t, call(o.officeA.ID, pplAs(o.mgr)), http.StatusOK, "")
	var got models.OfficeLocation
	db.First(&got, o.officeA.ID)
	var n int64
	db.Model(&models.ManagerOffice{}).Where("office_id = ?", o.officeA.ID).Count(&n)
	if got.IsActive || n != 0 {
		t.Errorf("office active=%v with %d assignments after delete; want a soft delete with none", got.IsActive, n)
	}

	third := pplOffice(t, db, "Ketiga", 1, 1, 100, "08:00")
	pplFailTable(t, db, "update", "office_locations")
	pplExpect(t, call(third.ID, pplAs(o.super)), http.StatusInternalServerError, "Kantor belum terhapus")
}
