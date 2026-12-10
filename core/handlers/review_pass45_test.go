package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"gorm.io/gorm"
)

const p45OptOutTable = "whats_app_opt_outs"

// The opt-out check ignored its read error and answered "not opted out", so
// the worker's last check before sending let a message through to someone
// who had replied STOP whenever that one read failed. It now holds the pass.
func TestPass45UnreadableOptOutHoldsTheSend(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	f := msgInstallWAHA(t, okSend)
	if _, err := recordOptOut("6281299990000", "keyword", ""); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Minute)
	row := models.WhatsAppMessageLog{Direction: "outbound", ChatID: "6281299990000@c.us",
		Content: "pengingat", Context: ContextWelcome, Status: statusQueued, ScheduledAt: &due}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	failing := true
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool { return failing && tx.Statement.Table == p45OptOutTable })
	if got := drainOnce(time.Now()); got != idleWait {
		t.Fatalf("wait = %v, want %v", got, idleWait)
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("%d message(s) sent to an opted-out number while the list could not be read", n)
	}
	db.First(&row, row.ID)
	if row.Status != statusQueued {
		t.Fatalf("status = %q: a failed read must neither send nor drop the message", row.Status)
	}

	// Once the list reads again the opt-out is honoured as before.
	failing = false
	drainOnce(time.Now())
	db.First(&row, row.ID)
	if row.Status != statusBlocked || len(f.requests()) != 0 {
		t.Fatalf("after recovery: status %q, %d sent", row.Status, len(f.requests()))
	}
}

// At enqueue a failed read is not taken for an opt-out either: the message is
// queued, and the worker checks again before it sends.
func TestPass45UnreadableOptOutStillQueues(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool { return tx.Statement.Table == p45OptOutTable })

	rec, err := SendAndLog("6281299990001@c.us", "halo", ContextWelcome, nil)
	if err != nil {
		t.Fatalf("enqueue failed: %v", err)
	}
	if rec.Status != statusQueued {
		t.Fatalf("status = %q, want %q", rec.Status, statusQueued)
	}
}

// The opt-out list ignored its read error and answered an empty list, which
// the screen shows as "nobody has unsubscribed".
func TestPass45OptOutListReportsAFailedRead(t *testing.T) {
	db := msgDB(t)
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool { return tx.Statement.Table == p45OptOutTable })
	pplExpect(t, callHandler(t, ListOptOuts, http.MethodGet, "/x", "/x", "", asUser{ID: 1, Role: "manager"}),
		http.StatusInternalServerError, optOutListReadFailedText)
}

// phone_number is 24 wide and note 255: a longer value failed on Postgres as
// a bare "Nomor belum tersimpan. Coba lagi sebentar lagi.". A number longer than E.164's 15 digits is not a
// number WhatsApp can have anyway.
func TestPass45OptOutInputFitsItsColumns(t *testing.T) {
	msgDB(t)
	mgr := asUser{ID: 1, Role: "manager"}
	add := func(body string) *httptest.ResponseRecorder {
		return callHandler(t, CreateOptOut, http.MethodPost, "/x", "/x", body, mgr)
	}
	pplExpect(t, add(`{"phone":"0812`+strings.Repeat("9", 20)+`"}`), http.StatusBadRequest, "Nomor WhatsApp belum sesuai")
	pplExpect(t, add(`{"phone":"081234567890","note":"`+strings.Repeat("n", maxOptOutNoteRunes+1)+`"}`),
		http.StatusBadRequest, "Catatan paling banyak")
	pplExpect(t, add(`{"phone":"081234567890","note":"minta lewat telepon"}`), http.StatusOK, "")
}
