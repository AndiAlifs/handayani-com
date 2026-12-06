package handlers

import (
	"net/http"
	"testing"
	"time"

	"handayani-core/models"

	"gorm.io/gorm"
)

const p44PolicyTable = "whats_app_send_policies"

// A failed read of the send policy was taken for "no row" and answered with
// the defaults. The pause switch saves {paused} alone, so the save that
// followed wrote the defaults over every limit the manager had tuned.
func TestPass44FailedPolicyReadDoesNotResetTheLimits(t *testing.T) {
	db := msgDB(t)
	p := defaultSendPolicy()
	p.MaxPerMinute, p.MaxPerDay, p.QuietStartMinutes = 1, 40, 19*60
	if err := db.Save(&p).Error; err != nil {
		t.Fatal(err)
	}

	failing := true
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool {
		return failing && tx.Statement.Table == p44PolicyTable
	})

	mgr := asUser{ID: 1, Role: "manager"}
	pplExpect(t, callHandler(t, UpdateSendPolicy, http.MethodPut, "/x", "/x", `{"paused":true}`, mgr),
		http.StatusInternalServerError, sendPolicyReadFailedText)
	pplExpect(t, callHandler(t, GetSendPolicy, http.MethodGet, "/x", "/x", "", mgr),
		http.StatusInternalServerError, sendPolicyReadFailedText)

	failing = false
	var got models.WhatsAppSendPolicy
	if err := db.First(&got, models.WhatsAppSendPolicyRowID).Error; err != nil {
		t.Fatal(err)
	}
	if got.MaxPerMinute != 1 || got.MaxPerDay != 40 || got.QuietStartMinutes != 19*60 {
		t.Fatalf("tuned limits after a failed read: %+v", got)
	}
}

// The worker read a failed policy read as the defaults, which are unpaused:
// a manager's pause let a message out whenever that one read failed.
func TestPass44PausedQueueStaysHeldWhenThePolicyIsUnreadable(t *testing.T) {
	db := msgDB(t)
	p := msgOpenPolicy(t, db)
	p.Paused = true
	if err := db.Save(&p).Error; err != nil {
		t.Fatal(err)
	}
	f := msgInstallWAHA(t, okSend)
	// Noon: outside the defaults' quiet hours, so only the pause can hold it.
	now := startOfDay(time.Now()).Add(12 * time.Hour)
	due := now.Add(-time.Minute)
	if err := db.Create(&models.WhatsAppMessageLog{Direction: "outbound", ChatID: "62812@c.us",
		Content: "halo", Status: statusQueued, ScheduledAt: &due}).Error; err != nil {
		t.Fatal(err)
	}

	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool { return tx.Statement.Table == p44PolicyTable })
	if got := drainOnce(now); got != idleWait {
		t.Fatalf("wait = %v, want %v", got, idleWait)
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("%d message(s) sent while the pause could not be read", n)
	}
}
