package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"
)

// An office name or address longer than its column is refused with a reason,
// on create and on edit. Postgres refused it with a bare 500; sqlite stored it.
func TestPass33OfficeNameAndAddressFitTheirColumns(t *testing.T) {
	db := newTestDB(t)
	org := pplSeedOrg(t, db)
	body := func(name, address string) string {
		return fmt.Sprintf(`{"name":%q,"address":%q,"latitude":-5.1,"longitude":119.4,"allowed_radius_meters":100,"clock_in_time":"08:00"}`, name, address)
	}
	create := func(name, address string) int {
		return callHandler(t, CreateOffice, http.MethodPost, "/offices", "/offices", body(name, address), pplAs(org.mgr)).Code
	}
	if code := create(strings.Repeat("k", 101), ""); code != http.StatusBadRequest {
		t.Errorf("a 101-character name: %d, want 400", code)
	}
	if code := create("Kantor", strings.Repeat("a", 256)); code != http.StatusBadRequest {
		t.Errorf("a 256-character address: %d, want 400", code)
	}
	// Exactly at the limit, multi-byte included, and trimmed before counting.
	if code := create("  "+strings.Repeat("é", 100)+"  ", strings.Repeat("a", 255)); code != http.StatusCreated {
		t.Fatalf("names at the limit: %d", code)
	}
	var saved models.OfficeLocation
	db.Where("address = ?", strings.Repeat("a", 255)).First(&saved)
	if saved.Name != strings.Repeat("é", 100) {
		t.Fatalf("stored name %q, want it trimmed", saved.Name)
	}

	path := fmt.Sprintf("/offices/%d", org.officeA.ID)
	w := callHandler(t, UpdateOffice, http.MethodPut, "/offices/:id", path,
		fmt.Sprintf(`{"name":%q}`, strings.Repeat("k", 101)), pplAs(org.mgr))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("editing in a 101-character name: %d %s", w.Code, w.Body.String())
	}
}
