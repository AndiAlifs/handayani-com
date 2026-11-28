package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"handayani-core/models"
)

// msgQueryLog runs GetMessageLog with the query string and returns the ids, in
// response order.
func msgQueryLog(t *testing.T, query string) []uint {
	t.Helper()
	w := callHandler(t, GetMessageLog, http.MethodGet, "/messages", "/messages?"+query, "", msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: status %d", query, w.Code)
	}
	var rows []models.WhatsAppMessageLog
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatalf("%s: %v (%s)", query, err, w.Body.String())
	}
	ids := make([]uint, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

func msgSameIDs(got []uint, want ...uint) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// Every filter narrows server-side, newest first, and the cursor pages back.
func TestMsgGetMessageLogFilters(t *testing.T) {
	db := msgDB(t)
	seed := []models.WhatsAppMessageLog{
		{ID: 1, Direction: "outbound", PhoneNumber: "6281234500001", ContactName: "Aulia", ContactType: "student",
			Status: "sent", Context: "welcome", Content: "Selamat datang Aulia"},
		{ID: 2, Direction: "inbound", PhoneNumber: "6281234500002", ContactName: "Budi", ContactType: "lead",
			Status: "delivered", Context: "chatbot", Content: "berapa harga SIM A?"},
		{ID: 3, Direction: "outbound", PhoneNumber: "6285500000003", ContactName: "Instruktur 0812", ContactType: "instructor",
			Status: "failed", Context: "daily_schedule", Content: "Jadwal Anda hari ini"},
		{ID: 4, Direction: "outbound", PhoneNumber: "6281234500004", ContactName: "Citra", ContactType: "student",
			Status: "queued", Context: "session_reminder", Content: "pengingat kelas"},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		query string
		want  []uint
	}{
		{"", []uint{4, 3, 2, 1}},
		// A local-format number finds rows stored as 62…, and the same box
		// also matches a contact name that happens to contain it.
		{"phone=0812-345", []uint{4, 2, 1}},
		{"phone=0812", []uint{4, 3, 2, 1}},
		// A name has no digits; it still filters, on contact_name.
		{"phone=aulia", []uint{1}},
		{"contactType=Student", []uint{4, 1}},
		{"direction=inbound", []uint{2}},
		{"status=failed", []uint{3}},
		{"status=queued", []uint{4}},
		{"context=chatbot", []uint{2}},
		{"q=SIM", []uint{2}},
		{"before=3", []uint{2, 1}},
		{"limit=2", []uint{4, 3}},
		{"limit=1&before=4", []uint{3}},
		{"direction=outbound&status=sent&context=welcome&contactType=student&q=Aulia", []uint{1}},
		// Unknown enum values are ignored rather than matching nothing.
		{"direction=sideways&status=exploded", []uint{4, 3, 2, 1}},
	}
	for _, tc := range cases {
		if got := msgQueryLog(t, tc.query); !msgSameIDs(got, tc.want...) {
			t.Errorf("?%s = %v, want %v", tc.query, got, tc.want)
		}
	}
}

// The page size is capped whatever the client asks for, and an empty log is
// an empty array rather than null.
func TestMsgGetMessageLogCapsPageAndReturnsArray(t *testing.T) {
	db := msgDB(t)
	w := callHandler(t, GetMessageLog, http.MethodGet, "/messages", "/messages", "", msgManager)
	if w.Body.String() != "[]" {
		t.Fatalf("empty log = %s, want []", w.Body.String())
	}

	rows := make([]models.WhatsAppMessageLog, messagePageMax+5)
	for i := range rows {
		rows[i] = models.WhatsAppMessageLog{Direction: "outbound", Content: fmt.Sprint(i)}
	}
	if err := db.CreateInBatches(rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	if got := msgQueryLog(t, "limit=100000"); len(got) != messagePageMax {
		t.Fatalf("returned %d rows, want the %d cap", len(got), messagePageMax)
	}
	if got := msgQueryLog(t, ""); len(got) != messagePageDefault {
		t.Fatalf("returned %d rows by default, want %d", len(got), messagePageDefault)
	}
}
