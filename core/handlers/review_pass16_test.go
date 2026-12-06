package handlers

import (
	"fmt"
	"net/http"
	"testing"

	"handayani-core/models"
)

// The category switch sends only the flag. A write that leaves a field out
// must keep the stored value: before, every missing field was written back
// as its zero value, and the switch sent the row as the list had loaded it,
// which renamed a category back over a rename saved in between and took its
// courses with it.
func TestPass16CategoryWriteKeepsFieldsItLeavesOut(t *testing.T) {
	db := newTestDB(t)
	cat := models.CourseCategory{
		Name: "Mengemudi Mobil", NameEn: "Car Driving", Icon: "car", Tagline: "Belajar nyetir",
		ImageName: "manual.png", QuotaUnit: models.QuotaUnitHours, HoursPerMeeting: 1, SortOrder: 4, IsActive: true,
	}
	db.Create(&cat)
	db.Create(&models.Course{Category: "Mengemudi Mobil", Specifics: "Paket A"})

	w := callHandler(t, UpdateCourseCategory, http.MethodPut, "/c/:id", fmt.Sprintf("/c/%d", cat.ID),
		`{"id":`+fmt.Sprint(cat.ID)+`,"isActive":false}`, asUser{ID: 1, Role: "manager"})
	if w.Code != http.StatusOK {
		t.Fatalf("toggle: %d %s", w.Code, w.Body.String())
	}
	var got models.CourseCategory
	db.First(&got, cat.ID)
	if got.IsActive {
		t.Fatalf("the flag was not saved: %+v", got)
	}
	if got.Name != "Mengemudi Mobil" || got.NameEn != "Car Driving" || got.Icon != "car" ||
		got.Tagline != "Belajar nyetir" || got.ImageName != "manual.png" || got.SortOrder != 4 ||
		got.QuotaUnit != models.QuotaUnitHours || got.HoursPerMeeting != 1 {
		t.Fatalf("a field the request left out was overwritten: %+v", got)
	}
	var course models.Course
	db.Where("specifics = ?", "Paket A").First(&course)
	if course.Category != "Mengemudi Mobil" {
		t.Fatalf("the course lost its category: %q", course.Category)
	}

	// The full form still edits every field it sends.
	w = callHandler(t, UpdateCourseCategory, http.MethodPut, "/c/:id", fmt.Sprintf("/c/%d", cat.ID),
		`{"name":"Mobil","nameEn":"","icon":"car","tagline":"","taglineEn":"","imageName":"","quotaUnit":"jam","hoursPerMeeting":1,"sortOrder":1,"isActive":true}`,
		asUser{ID: 1, Role: "manager"})
	if w.Code != http.StatusOK {
		t.Fatalf("full edit: %d %s", w.Code, w.Body.String())
	}
	db.First(&got, cat.ID)
	if got.Name != "Mobil" || got.NameEn != "" || got.Tagline != "" || got.SortOrder != 1 || !got.IsActive {
		t.Fatalf("the full edit was not saved: %+v", got)
	}
}

// The material switch sends only is_active. Title and description were always
// written, so the switch put back the wording as the list had loaded it.
func TestPass16MaterialSwitchKeepsTheWording(t *testing.T) {
	db := newTestDB(t)
	m := models.CourseMaterial{CourseID: 1, SortOrder: 1, Title: "Parkir paralel", Description: "Versi baru", IsActive: true}
	db.Create(&m)

	w := stuAdmin(t, AdminUpdateMaterial, http.MethodPut, "/materials/:id", fmt.Sprintf("/materials/%d", m.ID),
		`{"is_active":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("toggle: %d %s", w.Code, w.Body.String())
	}
	var got models.CourseMaterial
	db.First(&got, m.ID)
	if got.IsActive || got.Title != "Parkir paralel" || got.Description != "Versi baru" {
		t.Fatalf("the switch changed more than the flag: %+v", got)
	}
}
