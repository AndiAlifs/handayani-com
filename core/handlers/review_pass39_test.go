package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"
)

// The payroll tables carry no foreign key to users, so deleting an account
// left its payroll profile (bank account, NPWP, BPJS numbers), compensation
// and component assignments behind, and the profile went on being listed as
// active for a person who no longer exists. Both delete paths: the employee
// one, and the instructor one DeleteEmployee hands instructors to.
func TestPass39DeletingAnAccountDeletesItsPayroll(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	instructor := pplUser(t, db, "pak_guru", "instructor", nil)

	for _, u := range []models.User{o.empA, instructor} {
		for _, row := range []interface{}{
			&models.EmployeeProfile{UserID: u.ID, BankAccountNo: "1234567890", NPWP: "01.234.567.8-901.000"},
			&models.EmployeeCompensation{UserID: u.ID, PayBasis: "monthly_fixed", BaseSalary: 3_000_000},
			&models.EmployeeComponent{UserID: u.ID, ComponentID: 1, Amount: 50_000},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		w := callHandler(t, DeleteEmployee, http.MethodDelete, "/employees/:id",
			fmt.Sprintf("/employees/%d", u.ID), "", pplAs(o.super))
		pplExpect(t, w, http.StatusOK, "")

		for _, model := range []interface{}{
			&models.EmployeeProfile{}, &models.EmployeeCompensation{}, &models.EmployeeComponent{},
		} {
			var n int64
			db.Model(model).Where("user_id = ?", u.ID).Count(&n)
			if n != 0 {
				t.Errorf("%s: %d %T rows left behind", u.Role, n, model)
			}
		}
	}
}

// The payroll step is part of the transaction: if it fails, nothing is gone.
func TestPass39PayrollDeleteFailureKeepsTheAccount(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	db.Create(&models.EmployeeProfile{UserID: o.empA.ID})
	pplFailTable(t, db, "delete", "employee_profiles")

	w := callHandler(t, DeleteEmployee, http.MethodDelete, "/employees/:id",
		fmt.Sprintf("/employees/%d", o.empA.ID), "", pplAs(o.super))
	pplExpect(t, w, http.StatusInternalServerError, "Failed to delete employee payroll data")
	var n int64
	db.Model(&models.User{}).Where("id = ?", o.empA.ID).Count(&n)
	if n != 1 {
		t.Fatal("the account was deleted although its payroll was not")
	}
}

// users.full_name is varchar(255): a longer name failed on Postgres as a bare
// "Failed to create employee". And an API call could store a username with
// spaces around it, which then could not sign in as typed.
func TestPass39EmployeeNamesAreTrimmedAndBounded(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	create := func(body string) (int, string) {
		w := callHandler(t, CreateEmployee, http.MethodPost, "/employees", "/employees", body, pplAs(o.mgr))
		return w.Code, w.Body.String()
	}

	long := strings.Repeat("a", maxFullNameRunes+1)
	if code, body := create(`{"username":"budi","full_name":"` + long + `","password":"rahasia","role":"employee"}`); code != http.StatusBadRequest || !strings.Contains(body, "Nama lengkap paling banyak") {
		t.Fatalf("long name on create: %d %s", code, body)
	}
	if code, body := create(`{"username":"   ","password":"rahasia","role":"employee"}`); code != http.StatusBadRequest || !strings.Contains(body, "Username wajib diisi") {
		t.Fatalf("blank username: %d %s", code, body)
	}
	if code, body := create(`{"username":"  budi  ","full_name":"  Budi Santoso ","password":"rahasia","role":"employee"}`); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	var u models.User
	if err := db.Where("username = ?", "budi").First(&u).Error; err != nil {
		t.Fatalf("username was not stored trimmed: %v", err)
	}
	if u.FullName != "Budi Santoso" {
		t.Errorf("full name stored as %q", u.FullName)
	}

	w := callHandler(t, UpdateEmployee, http.MethodPut, "/employees/:id",
		fmt.Sprintf("/employees/%d", u.ID), `{"full_name":"`+long+`"}`, pplAs(o.mgr))
	pplExpect(t, w, http.StatusBadRequest, "Nama lengkap paling banyak")
}
