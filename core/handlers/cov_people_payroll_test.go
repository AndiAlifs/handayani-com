package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var pplPayrollMgr = asUser{ID: 1, Role: "manager"}

func pplID(id uint) string { return strconv.FormatUint(uint64(id), 10) }

func pplPay(t *testing.T, h func(c *gin.Context), method, route, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return callHandler(t, h, method, route, path, body, pplPayrollMgr)
}

// pplPayrollUsers creates the users the payroll rows are written for: the
// handlers refuse a user id that does not exist.
func pplPayrollUsers(t *testing.T, db interface {
	Create(value interface{}) *gorm.DB
}, ids ...uint) {
	t.Helper()
	for _, id := range ids {
		if err := db.Create(&models.User{ID: id, Username: "pegawai" + pplID(id), Role: "employee"}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func pplJSONList(t *testing.T, w *httptest.ResponseRecorder) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("not a JSON list (%d): %s", w.Code, w.Body.String())
	}
	return out
}

func TestPplPayComponents(t *testing.T) {
	db := newTestDB(t)

	if list := pplJSONList(t, pplPay(t, ListPayComponents, "GET", "/c", "/c", "")); len(list) != 0 {
		t.Errorf("empty master lists %d", len(list))
	}

	create := func(body string) *httptest.ResponseRecorder {
		return pplPay(t, CreatePayComponent, "POST", "/c", "/c", body)
	}
	pplExpect(t, create(`{"code":1}`), http.StatusBadRequest, "")
	pplExpect(t, create(`{"name":"Gaji"}`), http.StatusBadRequest, "Kode dan nama komponen wajib diisi.")
	pplExpect(t, create(`{"code":"GJ","name":"Gaji","componentType":"bonus"}`), http.StatusBadRequest, "Jenis komponen belum sesuai.")
	pplExpect(t, create(`{"code":"GJ","name":"Gaji","componentType":"earning","defaultCalc":"formula"}`), http.StatusBadRequest, "Cara hitung komponen belum sesuai.")

	// The client's id is ignored and defaultCalc defaults to fixed.
	w := create(`{"id":77,"code":"GJ","name":"Gaji Pokok","componentType":"earning","taxable":true,"isBpjsBase":true}`)
	pplExpect(t, w, http.StatusCreated, "")
	var pc models.PayComponent
	db.Where("code = ?", "GJ").First(&pc)
	if pc.ID == 77 || pc.DefaultCalc != "fixed" || !pc.Taxable || !pc.IsBpjsBase {
		t.Errorf("stored %+v", pc)
	}
	// Codes are unique.
	pplExpect(t, create(`{"code":"GJ","name":"Lagi","componentType":"earning"}`), http.StatusInternalServerError, "Kode komponen mungkin sudah dipakai.")

	update := func(id, body string) *httptest.ResponseRecorder {
		return pplPay(t, UpdatePayComponent, "PUT", "/c/:id", "/c/"+id, body)
	}
	id := pplID(pc.ID)
	pplExpect(t, update("x", `{}`), http.StatusBadRequest, "tidak ditemukan")
	pplExpect(t, update(id, `[`), http.StatusBadRequest, "")
	pplExpect(t, update(id, `{"componentType":"bonus"}`), http.StatusBadRequest, "Jenis komponen belum sesuai.")
	pplExpect(t, update(id, `{"defaultCalc":"formula"}`), http.StatusBadRequest, "Cara hitung komponen belum sesuai.")
	// false flags are written, not skipped as zero values.
	pplExpect(t, update(id, `{"code":"GP","name":"Gaji","componentType":"earning","taxable":false,"isBpjsBase":false,"defaultCalc":"manual"}`), http.StatusOK, "")
	var upd models.PayComponent
	db.First(&upd, pc.ID)
	if upd.Code != "GP" || upd.Taxable || upd.IsBpjsBase || upd.DefaultCalc != "manual" {
		t.Errorf("after update %+v", upd)
	}
	if list := pplJSONList(t, pplPay(t, ListPayComponents, "GET", "/c", "/c", "")); len(list) != 1 || list[0]["code"] != "GP" {
		t.Errorf("list %v", list)
	}
	// A partial edit changes only what it sends; it used to blank the rest.
	pplExpect(t, update(id, `{"name":"Gaji Dasar","taxable":true}`), http.StatusOK, "")
	db.First(&upd, pc.ID)
	if upd.Code != "GP" || upd.Name != "Gaji Dasar" || upd.ComponentType != "earning" || !upd.Taxable || upd.IsBpjsBase || upd.DefaultCalc != "manual" {
		t.Errorf("after partial update %+v", upd)
	}
	pplExpect(t, update(id, `{"code":""}`), http.StatusBadRequest, "Kode dan nama komponen wajib diisi.")
	pplExpect(t, update("999", `{"name":"x"}`), http.StatusNotFound, "Komponen gaji tidak ditemukan.")

	del := func(id string) *httptest.ResponseRecorder {
		return pplPay(t, DeletePayComponent, "DELETE", "/c/:id", "/c/"+id, "")
	}
	pplExpect(t, del("x"), http.StatusBadRequest, "tidak ditemukan")
	if w := del(id); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
	var n int64
	db.Model(&models.PayComponent{}).Count(&n)
	if n != 0 {
		t.Error("component not deleted")
	}

	pplFailTable(t, db, "update", "pay_components")
	pplFailTable(t, db, "delete", "pay_components")
	pplFailTable(t, db, "query", "pay_components")
	pplExpect(t, update("1", `{"name":"x"}`), http.StatusInternalServerError, "Perubahan komponen gaji belum tersimpan.")
	pplExpect(t, del("1"), http.StatusInternalServerError, "Komponen gaji belum terhapus.")
	pplExpect(t, pplPay(t, ListPayComponents, "GET", "/c", "/c", ""), http.StatusInternalServerError, "Daftar komponen gaji tidak bisa dimuat.")
}

func TestPplEmployeeComponents(t *testing.T) {
	db := newTestDB(t)
	list := func(user string) *httptest.ResponseRecorder {
		return pplPay(t, ListEmployeeComponents, "GET", "/e/:id/c", "/e/"+user+"/c", "")
	}
	assign := func(user, body string) *httptest.ResponseRecorder {
		return pplPay(t, AssignEmployeeComponent, "POST", "/e/:id/c", "/e/"+user+"/c", body)
	}
	pplExpect(t, list("x"), http.StatusBadRequest, "tidak ditemukan")
	pplExpect(t, assign("x", `{}`), http.StatusBadRequest, "tidak ditemukan")
	pplExpect(t, assign("5", `{"componentId":"a"}`), http.StatusBadRequest, "")
	pplExpect(t, assign("5", `{"amount":100}`), http.StatusBadRequest, "Pilih komponen gaji terlebih dahulu.")
	pplPayrollUsers(t, db, 5, 6)
	pplExpect(t, assign("5", `{"componentId":3,"amount":1}`), http.StatusBadRequest, "Komponen gaji tidak ditemukan.")
	for _, cid := range []uint{3, 4, 8} {
		db.Create(&models.PayComponent{ID: cid, Code: "C" + pplID(cid), Name: "Komponen", ComponentType: "earning", DefaultCalc: "fixed"})
	}

	// The URL decides whose component it is, not the body.
	w := assign("5", `{"id":9,"userId":6,"componentId":3,"amount":250000}`)
	pplExpect(t, w, http.StatusCreated, "")
	assign("5", `{"componentId":4,"amount":1000}`)
	assign("6", `{"componentId":3,"amount":1}`)
	got := pplJSONList(t, list("5"))
	if len(got) != 2 || got[0]["userId"] != float64(5) || got[0]["amount"] != float64(250000) || got[0]["id"] == float64(9) {
		t.Errorf("employee 5's components: %v", got)
	}

	del := func(id string) *httptest.ResponseRecorder {
		return pplPay(t, DeleteEmployeeComponent, "DELETE", "/ec/:id", "/ec/"+id, "")
	}
	pplExpect(t, del("x"), http.StatusBadRequest, "tidak ditemukan")
	if w := del(pplID(uint(got[0]["id"].(float64)))); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
	if left := pplJSONList(t, list("5")); len(left) != 1 {
		t.Errorf("%d components left, want 1", len(left))
	}

	pplFailTable(t, db, "create", "employee_components")
	pplFailTable(t, db, "delete", "employee_components")
	pplFailTable(t, db, "query", "employee_components")
	pplExpect(t, assign("5", `{"componentId":8}`), http.StatusInternalServerError, "Komponen gaji karyawan belum tersimpan.")
	pplExpect(t, del("1"), http.StatusInternalServerError, "Komponen gaji karyawan belum terhapus.")
	pplExpect(t, list("5"), http.StatusInternalServerError, "Komponen gaji karyawan tidak bisa dimuat.")
}

func TestPplEmployeeProfiles(t *testing.T) {
	db := newTestDB(t)
	create := func(body string) *httptest.ResponseRecorder {
		return pplPay(t, CreateEmployeeProfile, "POST", "/p", "/p", body)
	}
	pplPayrollUsers(t, db, 5, 6)
	pplExpect(t, create(`{"userId":"x"}`), http.StatusBadRequest, "")
	pplExpect(t, create(`{"userId":5,"pph21Category":"lainnya"}`), http.StatusBadRequest, "Kategori PPh 21 belum sesuai.")
	pplExpect(t, create(`{"userId":5,"employmentType":"intern"}`), http.StatusBadRequest, "Status kepegawaian belum sesuai.")

	w := create(`{"id":40,"userId":5,"nik":"7401","bankName":"BRI","employmentType":"contract"}`)
	pplExpect(t, w, http.StatusCreated, "")
	var p models.EmployeeProfile
	db.Where("user_id = ?", 5).First(&p)
	if p.ID == 40 || p.Pph21Category != "pegawai_tetap" || p.NIK != "7401" || !p.IsActive {
		t.Errorf("stored %+v (category must default to pegawai_tetap)", p)
	}
	// One profile per user: a second one is a conflict, not a server fault.
	pplExpect(t, create(`{"userId":5}`), http.StatusConflict, "Karyawan ini sudah punya data penggajian.")

	update := func(id, body string) *httptest.ResponseRecorder {
		return pplPay(t, UpdateEmployeeProfile, "PUT", "/p/:id", "/p/"+id, body)
	}
	id := pplID(p.ID)
	pplExpect(t, update("x", `{}`), http.StatusBadRequest, "tidak ditemukan")
	pplExpect(t, update(id, `{"nik":5}`), http.StatusBadRequest, "")
	pplExpect(t, update(id, `{"pph21Category":"lainnya"}`), http.StatusBadRequest, "Kategori PPh 21 belum sesuai.")
	pplExpect(t, update(id, `{"employmentType":"intern"}`), http.StatusBadRequest, "Status kepegawaian belum sesuai.")
	pplExpect(t, update("9999", `{}`), http.StatusNotFound, "Data penggajian karyawan tidak ditemukan.")

	// A profile created inactive stays inactive (the column default used to
	// turn the false into true).
	pplExpect(t, create(`{"userId":6,"isActive":false}`), http.StatusCreated, "")
	var inactive models.EmployeeProfile
	db.Where("user_id = ?", 6).First(&inactive)
	if inactive.IsActive || inactive.Pph21Category != "pegawai_tetap" {
		t.Errorf("created inactive: %+v", inactive)
	}
	// The tax category cannot be blanked.
	pplExpect(t, update(id, `{"pph21Category":""}`), http.StatusBadRequest, "Kategori PPh 21 belum sesuai.")

	// Only the keys sent are written; an empty employmentType is allowed through.
	pplExpect(t, update(id, `{"npwp":"12.345","ptkpStatus":"K/1"}`), http.StatusOK, "")
	var partial models.EmployeeProfile
	db.First(&partial, p.ID)
	if partial.NIK != "7401" || partial.BankName != "BRI" || partial.NPWP != "12.345" || !partial.IsActive {
		t.Errorf("partial update clobbered fields: %+v", partial)
	}
	full := `{"nik":"7402","npwp":"","ptkpStatus":"TK/0","employmentType":"","pph21Category":"bukan_pegawai",
		"bankName":"BNI","bankAccountNo":"0099","bankAccountName":"Ani","bpjsKesehatanNo":"K1","bpjsTkNo":"T1",
		"email":"ani@example.test","whatsapp":"62812","joinDate":"2025-01-02T00:00:00Z","isActive":false}`
	w = update(id, full)
	pplExpect(t, w, http.StatusOK, "")
	var f models.EmployeeProfile
	db.First(&f, p.ID)
	if f.NIK != "7402" || f.NPWP != "" || f.PtkpStatus != "TK/0" || f.EmploymentType != "" || f.Pph21Category != "bukan_pegawai" ||
		f.BankName != "BNI" || f.BankAccountNo != "0099" || f.BankAccountName != "Ani" || f.BpjsKesehatanNo != "K1" ||
		f.BpjsTkNo != "T1" || f.Email != "ani@example.test" || f.WhatsApp != "62812" || f.JoinDate == nil ||
		f.JoinDate.Format("2006-01-02") != "2025-01-02" || f.IsActive || f.UserID != 5 {
		t.Errorf("full update: %+v", f)
	}

	if list := pplJSONList(t, pplPay(t, ListEmployeeProfiles, "GET", "/p", "/p", "")); len(list) != 2 {
		t.Errorf("list has %d profiles", len(list))
	}
	del := func(id string) *httptest.ResponseRecorder {
		return pplPay(t, DeleteEmployeeProfile, "DELETE", "/p/:id", "/p/"+id, "")
	}
	pplExpect(t, del("x"), http.StatusBadRequest, "tidak ditemukan")
	if w := del(id); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}

	db.Create(&models.EmployeeProfile{UserID: 8})
	pplFailTable(t, db, "update", "employee_profiles")
	pplExpect(t, update("2", `{"nik":"1"}`), http.StatusInternalServerError, "Perubahan data penggajian karyawan belum tersimpan.")
	pplFailTable(t, db, "delete", "employee_profiles")
	pplExpect(t, del("2"), http.StatusInternalServerError, "Data penggajian karyawan belum terhapus.")
	pplFailIf(t, db, "query", pplListQuery("employee_profiles"))
	pplExpect(t, pplPay(t, ListEmployeeProfiles, "GET", "/p", "/p", ""), http.StatusInternalServerError, "Data penggajian karyawan tidak bisa dimuat.")
}

func TestPplEmployeeCompensation(t *testing.T) {
	db := newTestDB(t)
	list := func(user string) *httptest.ResponseRecorder {
		return pplPay(t, ListEmployeeCompensations, "GET", "/e/:id/comp", "/e/"+user+"/comp", "")
	}
	upsert := func(user, body string) *httptest.ResponseRecorder {
		return pplPay(t, UpsertEmployeeCompensation, "POST", "/e/:id/comp", "/e/"+user+"/comp", body)
	}
	pplExpect(t, list("x"), http.StatusBadRequest, "tidak ditemukan")
	pplExpect(t, upsert("x", `{}`), http.StatusBadRequest, "tidak ditemukan")
	pplExpect(t, upsert("5", `{"rate":"a"}`), http.StatusBadRequest, "")
	pplExpect(t, upsert("5", `{"payBasis":"per_year"}`), http.StatusBadRequest, "Dasar pembayaran belum sesuai.")
	pplPayrollUsers(t, db, 5, 6)

	pplExpect(t, upsert("5", `{"userId":6,"payBasis":"monthly_fixed","baseSalary":3000000,"effectiveFrom":"2025-01-01T00:00:00Z"}`), http.StatusCreated, "")
	pplExpect(t, upsert("5", `{"payBasis":"per_session","rate":75000,"effectiveFrom":"2026-01-01T00:00:00Z"}`), http.StatusCreated, "")
	pplExpect(t, upsert("6", `{"payBasis":"per_hour","rate":1}`), http.StatusCreated, "")

	got := pplJSONList(t, list("5"))
	if len(got) != 2 || got[0]["payBasis"] != "per_session" || got[1]["baseSalary"] != float64(3000000) || got[1]["userId"] != float64(5) {
		t.Errorf("compensation history, newest first: %v", got)
	}

	pplFailTable(t, db, "create", "employee_compensations")
	pplFailTable(t, db, "query", "employee_compensations")
	pplExpect(t, upsert("5", `{"payBasis":"per_hour"}`), http.StatusInternalServerError, "Gaji pokok belum tersimpan.")
	pplExpect(t, list("5"), http.StatusInternalServerError, "Riwayat gaji pokok tidak bisa dimuat.")
}

// A component an employee still carries cannot be deleted: the assignment
// would be left pointing at nothing.
func TestPplDeletePayComponentRefusedWhileAssigned(t *testing.T) {
	db := newTestDB(t)
	pc := models.PayComponent{Code: "TT", Name: "Tunjangan Transport", ComponentType: "earning", DefaultCalc: "fixed"}
	db.Create(&pc)
	db.Create(&models.EmployeeComponent{UserID: 5, ComponentID: pc.ID, Amount: 100000})
	w := pplPay(t, DeletePayComponent, "DELETE", "/c/:id", "/c/"+pplID(pc.ID), "")
	pplExpect(t, w, http.StatusConflict, "masih dipakai karyawan")
	var n int64
	db.Model(&models.PayComponent{}).Where("id = ?", pc.ID).Count(&n)
	if n != 1 {
		t.Fatal("the assigned component was deleted")
	}
	db.Where("component_id = ?", pc.ID).Delete(&models.EmployeeComponent{})
	if w := pplPay(t, DeletePayComponent, "DELETE", "/c/:id", "/c/"+pplID(pc.ID), ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete once unassigned: %d", w.Code)
	}
}
