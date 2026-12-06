package handlers

import (
	"net/http"
	"testing"

	"handayani-core/models"
)

// An edit to one field used to Save the whole row read at its start, so a
// change another manager saved in between was reverted.
func TestPass15EmployeeProfileEditKeepsAConcurrentChange(t *testing.T) {
	db := newTestDB(t)
	pplPayrollUsers(t, db, 5)
	p := models.EmployeeProfile{UserID: 5, BankAccountNo: "0011", Pph21Category: "pegawai_tetap", IsActive: true}
	db.Create(&p)
	stuMeanwhile(t, db, stuOnTable("employee_profiles"), func() {
		stuDB().Exec("UPDATE employee_profiles SET bank_account_no = ?, is_active = ? WHERE id = ?", "0099", false, p.ID)
	})

	w := pplPay(t, UpdateEmployeeProfile, "PUT", "/p/:id", "/p/"+pplID(p.ID), `{"nik":"7401"}`)
	pplExpect(t, w, http.StatusOK, "")
	var got models.EmployeeProfile
	db.First(&got, p.ID)
	if got.NIK != "7401" || got.BankAccountNo != "0099" || got.IsActive {
		t.Fatalf("the edit reverted the concurrent change: %+v", got)
	}
}

func TestPass15PayrollRowsAreChecked(t *testing.T) {
	db := newTestDB(t)
	pplPayrollUsers(t, db, 5)
	db.Create(&models.PayComponent{ID: 3, Code: "GP", Name: "Gaji Pokok", ComponentType: "earning", DefaultCalc: "fixed"})

	comp := func(user, body string) (int, string) {
		w := pplPay(t, UpsertEmployeeCompensation, "POST", "/e/:id/comp", "/e/"+user+"/comp", body)
		return w.Code, w.Body.String()
	}
	assign := func(user, body string) (int, string) {
		w := pplPay(t, AssignEmployeeComponent, "POST", "/e/:id/c", "/e/"+user+"/c", body)
		return w.Code, w.Body.String()
	}
	profile := func(body string) (int, string) {
		w := pplPay(t, CreateEmployeeProfile, "POST", "/p", "/p", body)
		return w.Code, w.Body.String()
	}

	refused := []struct {
		name string
		call func() (int, string)
		code int
	}{
		{"negative salary", func() (int, string) { return comp("5", `{"payBasis":"monthly_fixed","baseSalary":-1}`) }, http.StatusBadRequest},
		{"negative rate", func() (int, string) { return comp("5", `{"payBasis":"per_hour","rate":-50000}`) }, http.StatusBadRequest},
		{"compensation ending before it starts", func() (int, string) {
			return comp("5", `{"payBasis":"per_hour","rate":1,"effectiveFrom":"2026-02-01T00:00:00Z","effectiveTo":"2026-01-01T00:00:00Z"}`)
		}, http.StatusBadRequest},
		{"compensation for nobody", func() (int, string) { return comp("99", `{"payBasis":"per_hour","rate":1}`) }, http.StatusNotFound},
		{"negative component amount", func() (int, string) { return assign("5", `{"componentId":3,"amount":-100}`) }, http.StatusBadRequest},
		{"component ending before it starts", func() (int, string) {
			return assign("5", `{"componentId":3,"amount":1,"effectiveFrom":"2026-02-01T00:00:00Z","effectiveTo":"2026-01-01T00:00:00Z"}`)
		}, http.StatusBadRequest},
		{"component for nobody", func() (int, string) { return assign("99", `{"componentId":3,"amount":1}`) }, http.StatusNotFound},
		{"profile for nobody", func() (int, string) { return profile(`{"userId":99}`) }, http.StatusBadRequest},
	}
	for _, tc := range refused {
		if code, body := tc.call(); code != tc.code {
			t.Errorf("%s: %d %s, want %d", tc.name, code, body, tc.code)
		}
	}
	for table, model := range map[string]interface{}{
		"employee_compensations": &models.EmployeeCompensation{},
		"employee_components":    &models.EmployeeComponent{},
		"employee_profiles":      &models.EmployeeProfile{},
	} {
		var n int64
		db.Model(model).Count(&n)
		if n != 0 {
			t.Errorf("a refused row was stored in %s (%d)", table, n)
		}
	}

	// A second profile for the same user is a conflict, not a 500.
	if code, body := profile(`{"userId":5}`); code != http.StatusCreated {
		t.Fatalf("first profile: %d %s", code, body)
	}
	if code, body := profile(`{"userId":5}`); code != http.StatusConflict {
		t.Fatalf("second profile: %d %s", code, body)
	}
}
