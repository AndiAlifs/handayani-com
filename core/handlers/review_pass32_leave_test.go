package handlers

import (
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"
)

// A leave reason is trimmed, required in substance, and bounded.
func TestPass32LeaveReasonIsTrimmedRequiredAndBounded(t *testing.T) {
	db := newTestDB(t)
	empA := pplSeedOrg(t, db).empA
	submit := func(reason string) int {
		body := `{"start_date":"2026-12-20","end_date":"2026-12-21","reason":"` + reason + `"}`
		return callHandler(t, CreateLeaveRequest, http.MethodPost, "/leave", "/leave", body, pplAs(empA)).Code
	}
	for name, reason := range map[string]string{
		"only spaces": "     ",
		"too long":    strings.Repeat("a", 1001),
	} {
		if code := submit(reason); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if code := submit("  Acara keluarga  "); code != http.StatusCreated {
		t.Fatalf("a real reason: %d", code)
	}
	var saved models.LeaveRequest
	db.Where("user_id = ?", empA.ID).First(&saved)
	if saved.Reason != "Acara keluarga" {
		t.Fatalf("stored reason %q, want it trimmed", saved.Reason)
	}
}
