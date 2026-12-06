package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"
)

// Text longer than its column is a 400 naming the field. On Postgres it was
// a bare 500 ("Failed to update course"); sqlite does not enforce varchar
// lengths, so these pin the check rather than the database.
func TestPass24CourseAndMechanismFieldLengths(t *testing.T) {
	db := newTestDB(t)
	course := models.Course{Category: "Mengemudi", ProgramType: "Reguler", Specifics: "Manual", Duration: "10 Pertemuan"}
	db.Create(&course)
	mech := models.Mechanism{RequirementName: "Surat Sehat", IssuingBody: "Puskesmas"}
	db.Create(&mech)
	coursePath := fmt.Sprintf("/courses/%d", course.ID)
	mechPath := fmt.Sprintf("/mechanisms/%d", mech.ID)

	long := func(n int) string { return strings.Repeat("é", n) } // counted in characters, not bytes
	courseBody := func(field, value string) string {
		b := map[string]string{"category": "Mengemudi", "programType": "Reguler", "specifics": "Manual", "remarks": ""}
		b[field] = value
		return `{"category":"` + b["category"] + `","programType":"` + b["programType"] +
			`","specifics":"` + b["specifics"] + `","remarks":"` + b["remarks"] + `","durationValue":10}`
	}
	for _, tc := range []struct {
		field, want string
		limit       int
	}{
		{"category", "Kategori terlalu panjang", 64},
		{"programType", "Jenis program terlalu panjang", 32},
		{"specifics", "Spesifikasi terlalu panjang", 255},
		{"remarks", "Keterangan terlalu panjang", 255},
	} {
		w := stuCall(t, CreateCourse, http.MethodPost, "/courses", "/courses", courseBody(tc.field, long(tc.limit+1)))
		if w.Code != http.StatusBadRequest || !strings.Contains(stuErrorText(t, w), tc.want) {
			t.Errorf("create, %s too long: %d %s", tc.field, w.Code, w.Body.String())
		}
		w = stuCall(t, UpdateCourse, http.MethodPut, "/courses/:id", coursePath, courseBody(tc.field, long(tc.limit+1)))
		if w.Code != http.StatusBadRequest || !strings.Contains(stuErrorText(t, w), tc.want) {
			t.Errorf("update, %s too long: %d %s", tc.field, w.Code, w.Body.String())
		}
		// Exactly at the limit is accepted. (A category at the limit would be
		// a category change, which has its own rules.)
		if tc.field != "category" {
			if w := stuCall(t, UpdateCourse, http.MethodPut, "/courses/:id", coursePath, courseBody(tc.field, long(tc.limit))); w.Code != http.StatusOK {
				t.Errorf("update, %s at the limit: %d %s", tc.field, w.Code, w.Body.String())
			}
		}
	}
	// Free-text duration, kept as sent when no number is given.
	w := stuCall(t, CreateCourse, http.MethodPost, "/courses", "/courses",
		`{"category":"Mengemudi","programType":"Reguler","specifics":"Manual","duration":"`+long(65)+`"}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(stuErrorText(t, w), "Durasi terlalu panjang") {
		t.Errorf("a long free-text duration: %d %s", w.Code, w.Body.String())
	}

	mechBody := func(name, issuer, notes string) string {
		return `{"requirementName":"` + name + `","issuingBody":"` + issuer + `","cost":0,"notes":"` + notes + `"}`
	}
	for _, tc := range []struct{ body, want string }{
		{mechBody(long(129), "Puskesmas", ""), "Nama persyaratan terlalu panjang"},
		{mechBody("Surat", long(129), ""), "Instansi penerbit terlalu panjang"},
		{mechBody("Surat", "Puskesmas", long(256)), "Catatan terlalu panjang"},
	} {
		if w := stuCall(t, CreateMechanism, http.MethodPost, "/mechanisms", "/mechanisms", tc.body); w.Code != http.StatusBadRequest || !strings.Contains(stuErrorText(t, w), tc.want) {
			t.Errorf("create mechanism: %d %s, want %q", w.Code, w.Body.String(), tc.want)
		}
		if w := stuCall(t, UpdateMechanism, http.MethodPut, "/mechanisms/:id", mechPath, tc.body); w.Code != http.StatusBadRequest || !strings.Contains(stuErrorText(t, w), tc.want) {
			t.Errorf("update mechanism: %d %s, want %q", w.Code, w.Body.String(), tc.want)
		}
	}
	if w := stuCall(t, UpdateMechanism, http.MethodPut, "/mechanisms/:id", mechPath,
		mechBody(long(128), long(128), long(255))); w.Code != http.StatusOK {
		t.Errorf("mechanism at the limits: %d %s", w.Code, w.Body.String())
	}
}
