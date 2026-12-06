package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"handayani-core/models"
)

// A follow-up that names only the fields it changed keeps the rest of the
// card as stored: the line a repeat website sign-up appended to the notes,
// and the course it filled in, survive a status change made from a board
// loaded before the sign-up.
func TestPass22CrmUpdateWritesOnlyTheSentFields(t *testing.T) {
	db := newTestDB(t)
	card := models.StudentCrm{Name: "Budi", Phone: "6281234567890", Status: "lead",
		CourseID: 8, CourseName: "Mobil Manual", ProgressScore: 10,
		Notes: "Lama.\n[07/12] Mendaftar lagi lewat website", Source: models.LeadSourceWebsite}
	if err := db.Create(&card).Error; err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/crm/%d", card.ID)

	w := stuCall(t, UpdateStudentCrm, http.MethodPut, "/crm/:id", path, `{"status":"active"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status-only update: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentCrm
	db.First(&got, card.ID)
	if got.Status != "active" || got.Name != "Budi" || got.Phone != "6281234567890" ||
		got.CourseID != 8 || got.CourseName != "Mobil Manual" || got.ProgressScore != 10 ||
		got.Notes != card.Notes || got.Source != models.LeadSourceWebsite {
		t.Fatalf("after a status-only update: %+v", got)
	}
	// The answer is the whole card, so the board can replace its copy.
	var out models.StudentCrm
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Notes != card.Notes || out.Status != "active" || out.ID != card.ID {
		t.Fatalf("response: %s", w.Body.String())
	}

	// A field that is sent is written, even when it empties it.
	if w := stuCall(t, UpdateStudentCrm, http.MethodPut, "/crm/:id", path, `{"notes":""}`); w.Code != http.StatusOK {
		t.Fatalf("clearing the notes: %d %s", w.Code, w.Body.String())
	}
	db.First(&got, card.ID)
	if got.Notes != "" || got.Status != "active" || got.CourseName != "Mobil Manual" {
		t.Fatalf("after clearing the notes: %+v", got)
	}

	// The rules still apply to what is sent.
	if w := stuCall(t, UpdateStudentCrm, http.MethodPut, "/crm/:id", path, `{"name":"  "}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a blank name: %d %s", w.Code, w.Body.String())
	}
	// A blank status still leaves the card in its column.
	if w := stuCall(t, UpdateStudentCrm, http.MethodPut, "/crm/:id", path, `{"status":"","progressScore":40}`); w.Code != http.StatusOK {
		t.Fatalf("blank status: %d %s", w.Code, w.Body.String())
	}
	db.First(&got, card.ID)
	if got.Status != "active" || got.ProgressScore != 40 {
		t.Fatalf("after a blank status: %+v", got)
	}
	if w := stuCall(t, UpdateStudentCrm, http.MethodPut, "/crm/:id", "/crm/9999", `{"status":"active"}`); w.Code != http.StatusNotFound {
		t.Fatalf("a missing card: %d", w.Code)
	}
}
