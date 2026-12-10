package handlers

// Regression tests for the eighth 2026-12-07 review: office edits and
// deletes, office assignment, notification settings, and session input.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"

	"gorm.io/gorm"
)

// An office edit that lands just after a delete no longer brings the office
// back, and a deleted office is not editable.
func TestPass8UpdateOfficeDoesNotReviveADeletedOffice(t *testing.T) {
	db := newTestDB(t)
	super := pplSuper(t, db, "root")
	office := pplOffice(t, db, "Kantor A", -3.98, 122.5, 300, "08:00")
	stuBeforeFirstUpdate(t, db, "office_locations", func(tx *gorm.DB) {
		tx.Exec("UPDATE office_locations SET is_active = ? WHERE id = ?", false, office.ID)
	})
	w := callHandler(t, UpdateOffice, http.MethodPut, "/offices/:id", fmt.Sprintf("/offices/%d", office.ID),
		`{"name":"Kantor A Baru"}`, pplAs(super))
	pplExpect(t, w, http.StatusNotFound, "Kantor tidak ditemukan")
	var got models.OfficeLocation
	db.First(&got, office.ID)
	if got.IsActive || got.Name != "Kantor A" {
		t.Fatalf("after the edit: active %v, name %q", got.IsActive, got.Name)
	}

	// Already deleted when the edit arrives: 404, nothing written.
	w = callHandler(t, UpdateOffice, http.MethodPut, "/offices/:id", fmt.Sprintf("/offices/%d", office.ID),
		`{"name":"Lagi"}`, pplAs(super))
	pplExpect(t, w, http.StatusNotFound, "Kantor tidak ditemukan")
}

// Deleting an office writes only the flag, so an edit saved meanwhile stays.
func TestPass8DeleteOfficeKeepsAConcurrentEdit(t *testing.T) {
	db := newTestDB(t)
	super := pplSuper(t, db, "root")
	office := pplOffice(t, db, "Kantor A", -3.98, 122.5, 300, "08:00")
	stuBeforeFirstUpdate(t, db, "office_locations", func(tx *gorm.DB) {
		tx.Exec("UPDATE office_locations SET name = 'Kantor A Baru' WHERE id = ?", office.ID)
	})
	w := callHandler(t, DeleteOffice, http.MethodDelete, "/offices/:id", fmt.Sprintf("/offices/%d", office.ID), "", pplAs(super))
	pplExpect(t, w, http.StatusOK, "")
	var got models.OfficeLocation
	db.First(&got, office.ID)
	if got.IsActive || got.Name != "Kantor A Baru" {
		t.Fatalf("after the delete: active %v, name %q", got.IsActive, got.Name)
	}
}

// A deleted office cannot be assigned to a manager.
func TestPass8AssignRefusesADeletedOffice(t *testing.T) {
	db := newTestDB(t)
	super := pplSuper(t, db, "root")
	mgr := pplUser(t, db, "mgr", "manager", nil)
	office := pplOffice(t, db, "Tutup", 1, 1, 100, "08:00")
	db.Model(&office).Update("is_active", false)
	w := callHandler(t, AssignOfficeToManager, http.MethodPost, "/offices/assign", "/offices/assign",
		fmt.Sprintf(`{"manager_id":%d,"office_id":%d}`, mgr.ID, office.ID), pplAs(super))
	pplExpect(t, w, http.StatusNotFound, "Kantor tidak ditemukan")
	var n int64
	db.Model(&models.ManagerOffice{}).Count(&n)
	if n != 0 {
		t.Fatalf("%d assignment(s) to a deleted office", n)
	}
}

// Saving one field of a notification leaves the others, including a change
// another manager saved meanwhile and the dispatcher's sent-day marker.
func TestPass8UpdateNotificationWritesOnlyWhatWasSent(t *testing.T) {
	db, _ := msgNotifySetup(t)
	msgEnable(t, db, NotifyDailySchedule, 6*60, "")
	sent := "2026-03-10"
	db.Model(&models.NotificationSchedule{}).Where("notification_type = ?", NotifyDailySchedule).
		Update("last_sent_date", sent)
	stuBeforeFirstUpdate(t, db, "notification_schedules", func(tx *gorm.DB) {
		tx.Exec("UPDATE notification_schedules SET template_text = ? WHERE notification_type = ?",
			"{instruktur}\n{jadwal}", NotifyDailySchedule)
	})
	w := callHandler(t, UpdateNotification, http.MethodPut, "/notifications/:type", "/notifications/"+NotifyDailySchedule,
		`{"leadTimeMinutes":420}`, asUser{ID: 1, Role: "manager"})
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	var row models.NotificationSchedule
	db.Where("notification_type = ?", NotifyDailySchedule).First(&row)
	if row.LeadTimeMinutes != 420 || !row.Enabled || row.TemplateText != "{instruktur}\n{jadwal}" ||
		row.LastSentDate == nil || *row.LastSentDate != sent {
		t.Fatalf("stored %+v", row)
	}
}

// Session writes are checked: times, order, status, counts and lengths.
func TestPass8SessionInputIsChecked(t *testing.T) {
	stuRegisterToChar(t)
	newTestDB(t)
	times := `"startTime":"2026-12-03T09:00","endTime":"2026-12-03T10:00"`
	for body, want := range map[string]string{
		`{}`: "Isi tanggal dan jam",
		`{"startTime":"kemarin","endTime":"2026-12-03T10:00"}`:             "Isi tanggal dan jam",
		`{"startTime":"2026-12-03T10:00","endTime":"2026-12-03T10:00"}`:    "setelah waktu mulai",
		`{` + times + `,"status":"ongoing"}`:                               "Status sesi tidak dikenal. Pilih status yang tersedia.",
		`{` + times + `,"sessionNumber":-1}`:                               "minimal 1",
		`{` + times + `,"studentName":"` + strings.Repeat("a", 129) + `"}`: "Nama terlalu panjang",
	} {
		w := stuCall(t, CreateSession, http.MethodPost, "/sessions", "/sessions", body)
		if w.Code != http.StatusBadRequest || !strings.Contains(stuErrorText(t, w), want) {
			t.Errorf("%.60s: %d %s, want %q", body, w.Code, w.Body.String(), want)
		}
	}
	if w := stuCall(t, CreateSession, http.MethodPost, "/sessions", "/sessions", `{`+times+`}`); w.Code != http.StatusCreated {
		t.Fatalf("valid create: %d %s", w.Code, w.Body.String())
	}
	if w := stuCall(t, DeleteSession, http.MethodDelete, "/sessions/:id", "/sessions/9999", ""); w.Code != http.StatusNotFound {
		t.Fatalf("deleting a missing session: %d", w.Code)
	}
}
