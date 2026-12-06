package handlers

import (
	"testing"
	"time"

	"handayani-core/models"

	"gorm.io/gorm"
)

// The send-window counts ignored their errors, so a failed COUNT read as
// "nothing sent today" and the daily, hourly, per-minute and per-contact caps
// stopped applying: the ban protection failed open exactly while the
// database was in trouble.
func TestPass49UnreadableSendCountsHoldTheQueue(t *testing.T) {
	db := msgDB(t)
	p := msgOpenPolicy(t, db)
	p.MaxPerDay = 1
	if err := db.Save(&p).Error; err != nil {
		t.Fatal(err)
	}
	f := msgInstallWAHA(t, okSend)

	// Noon, so the day's cap is the only thing in the way.
	now := startOfDay(time.Now()).Add(12 * time.Hour)
	sentAt := now.Add(-2 * time.Hour)
	due := now.Add(-time.Minute)
	for _, row := range []models.WhatsAppMessageLog{
		{Direction: "outbound", ChatID: "62811@c.us", Status: statusSent, SentAt: &sentAt},
		{Direction: "outbound", ChatID: "62822@c.us", Content: "halo", Context: ContextWelcome, Status: statusQueued, ScheduledAt: &due},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	// Only the COUNTs fail; the queue itself still reads.
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool {
		_, isCount := tx.Statement.Dest.(*int64)
		return isCount && tx.Statement.Table == "whats_app_message_logs"
	})
	if got := drainOnce(now); got != idleWait {
		t.Fatalf("wait = %v, want %v", got, idleWait)
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("%d message(s) sent past the daily cap while the count could not be read", n)
	}
}
