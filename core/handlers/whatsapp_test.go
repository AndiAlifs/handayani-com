package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/waha"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupWADB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// WhatsAppConfig too: ReloadWAConfig reads it, and a missing table is a
	// failed read, which keeps the live client instead of reloading.
	if err := db.AutoMigrate(&models.WhatsAppMessageLog{}, &models.WhatsAppSession{},
		&models.WhatsAppSendPolicy{}, &models.WhatsAppOptOut{}, &models.WhatsAppConfig{}); err != nil {
		t.Fatal(err)
	}
	database.DB = db
}

// openPolicy stores a policy that blocks nothing, so a queue test is not
// time-dependent. The shipped default has quiet hours ON, which would make
// these tests pass or fail depending on the hour they ran.
func openPolicy(t *testing.T) {
	t.Helper()
	p := defaultSendPolicy()
	p.QuietHoursEnabled = false
	p.MinGapSeconds, p.JitterSeconds = 0, 0
	if err := database.DB.Save(&p).Error; err != nil {
		t.Fatal(err)
	}
	// The attempt clock is process-global, so a previous test's send would
	// otherwise pace this one out.
	lastAttemptAt.Store(0)
	t.Cleanup(func() { lastAttemptAt.Store(0) })
}

// Attempts must be spaced whether or not they succeed. Pacing only successful
// sends left a run of failures firing as fast as the queue could be read,
// because each enqueue signal short-circuits the post-send wait.
func TestFailedAttemptsAreStillPaced(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupWADB(t)
	p := defaultSendPolicy()
	p.QuietHoursEnabled = false
	p.MinGapSeconds, p.JitterSeconds = 30, 0
	database.DB.Save(&p)
	lastAttemptAt.Store(0)
	t.Cleanup(func() { lastAttemptAt.Store(0) })

	calls := fakeWAHA(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	})
	for i := 0; i < 4; i++ {
		SendAndLog("62812345@c.us", "burst", ContextManual, nil)
	}

	// Four passes back to back, as four enqueue signals would produce.
	for i := 0; i < 4; i++ {
		drainOnce(time.Now())
	}
	if n := atomic.LoadInt32(calls); n != 1 {
		t.Fatalf("WAHA called %d times inside one 30s gap; want 1", n)
	}
}

// fakeWAHA stands in for WAHA, counting the calls it receives so a test can
// assert that nothing was sent as well as that something was.
func fakeWAHA(t *testing.T, handler http.HandlerFunc) *int32 {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	SetWAClient(waha.New(waha.Config{BaseURL: srv.URL, Session: "default"}))
	return &calls
}

func okSend(w http.ResponseWriter, _ *http.Request) {
	json.NewEncoder(w).Encode(map[string]any{"id": map[string]string{"_serialized": "MSG_OK"}})
}

func postSendTest(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := gin.New()
	r.POST("/send-test", SendTestMessage)
	req := httptest.NewRequest(http.MethodPost, "/send-test", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func lastLog(t *testing.T) models.WhatsAppMessageLog {
	t.Helper()
	var got models.WhatsAppMessageLog
	if err := database.DB.Order("id desc").First(&got).Error; err != nil {
		t.Fatalf("no log row: %v", err)
	}
	return got
}

// A send is now QUEUED by the handler, not delivered by it. The point of the
// queue is that nothing reaches WAHA from inside a request, so this asserts
// the absence of a call as much as the presence of a row.
func TestSendTestMessageQueuesWithoutCallingWAHA(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupWADB(t)
	openPolicy(t)
	calls := fakeWAHA(t, okSend)

	if w := postSendTest(t, `{"phone":"0812-3456-7890","text":"hi"}`); w.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", w.Code, w.Body.String())
	}
	if n := atomic.LoadInt32(calls); n != 0 {
		t.Fatalf("handler called WAHA %d times; the queue must own delivery", n)
	}

	got := lastLog(t)
	if got.Status != statusQueued || got.PhoneNumber != "6281234567890" {
		t.Fatalf("log = %+v", got)
	}
	if got.ScheduledAt == nil {
		t.Fatal("queued row has no scheduled_at, so the worker will never pick it up")
	}
	if got.SentAt != nil {
		t.Fatalf("sent_at set before sending: %v", got.SentAt)
	}
}

func TestDrainOnceSendsQueuedMessage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupWADB(t)
	openPolicy(t)
	fakeWAHA(t, okSend)

	if _, err := SendAndLog("62812345@c.us", "hi", ContextManual, nil); err != nil {
		t.Fatal(err)
	}
	drainOnce(time.Now())

	got := lastLog(t)
	if got.Status != statusSent {
		t.Fatalf("status = %q, want sent (%+v)", got.Status, got)
	}
	if got.WahaMessageID == nil || *got.WahaMessageID != "MSG_OK" {
		t.Fatalf("waha id = %v", got.WahaMessageID)
	}
	// sent_at is what every rate window counts on. Without it the throttle
	// measures nothing and the limits silently stop applying.
	if got.SentAt == nil {
		t.Fatal("sent_at not stamped; rate windows count on this column")
	}
}

// A failure keeps the message in the queue for another attempt, because WAHA
// gets restarted and a session-close notification caught mid-restart used to
// be lost outright.
func TestDrainOnceRetriesThenGivesUp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupWADB(t)
	openPolicy(t)
	fakeWAHA(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	})

	if _, err := SendAndLog("628999@c.us", "hi", ContextManual, nil); err != nil {
		t.Fatal(err)
	}

	for attempt := 1; attempt < maxSendAttempts; attempt++ {
		// Wind the schedule back so the backoff does not make the next pass a
		// no-op; the backoff itself is asserted below.
		database.DB.Model(&models.WhatsAppMessageLog{}).Where("1 = 1").
			Update("scheduled_at", time.Now().Add(-time.Minute))
		drainOnce(time.Now())

		got := lastLog(t)
		if got.Status != statusQueued {
			t.Fatalf("attempt %d: status = %q, want still queued", attempt, got.Status)
		}
		if got.Attempts != attempt {
			t.Fatalf("attempts = %d, want %d", got.Attempts, attempt)
		}
		if got.ScheduledAt == nil || !got.ScheduledAt.After(time.Now()) {
			t.Fatalf("attempt %d: retry not backed off (%v)", attempt, got.ScheduledAt)
		}
	}

	database.DB.Model(&models.WhatsAppMessageLog{}).Where("1 = 1").
		Update("scheduled_at", time.Now().Add(-time.Minute))
	drainOnce(time.Now())

	got := lastLog(t)
	if got.Status != statusFailed || got.ErrorDetail == nil {
		t.Fatalf("expected failed log after %d attempts, got %+v", maxSendAttempts, got)
	}
}

// Pausing must hold messages, not drop them: that is the difference between a
// kill switch you can use during an incident and one you cannot.
func TestPausedPolicyHoldsWithoutSending(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupWADB(t)
	p := defaultSendPolicy()
	p.Paused, p.QuietHoursEnabled = true, false
	database.DB.Save(&p)
	calls := fakeWAHA(t, okSend)

	SendAndLog("62812345@c.us", "hi", ContextManual, nil)
	drainOnce(time.Now())

	if n := atomic.LoadInt32(calls); n != 0 {
		t.Fatalf("paused policy still sent %d message(s)", n)
	}
	if got := lastLog(t); got.Status != statusQueued {
		t.Fatalf("status = %q, want the message held as queued", got.Status)
	}
}

// An opted-out number is suppressed at enqueue, and the suppression is
// RECORDED — a message deliberately not sent has to be as visible as one that
// was, or it looks like the system is broken.
func TestOptOutBlocksAutomatedButNotManual(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupWADB(t)
	openPolicy(t)
	fakeWAHA(t, okSend)

	if _, err := recordOptOut("62812345", "keyword", "STOP"); err != nil {
		t.Fatal(err)
	}

	if _, err := SendAndLog("62812345@c.us", "pengingat", NotifySessionReminder, nil); err != ErrOptedOut {
		t.Fatalf("automated send to an opted-out number returned %v, want ErrOptedOut", err)
	}
	if got := lastLog(t); got.Status != statusBlocked {
		t.Fatalf("status = %q, want blocked", got.Status)
	}

	if _, err := SendAndLog("62812345@c.us", "halo", ContextManual, nil); err != nil {
		t.Fatalf("manual send to an opted-out number was blocked: %v", err)
	}
	if got := lastLog(t); got.Status != statusQueued {
		t.Fatalf("manual status = %q, want queued", got.Status)
	}
}

// Opting back in has to actually work, or the keyword is a trap.
func TestOptInClearsOptOut(t *testing.T) {
	setupWADB(t)
	if _, err := recordOptOut("62812345", "keyword", "STOP"); err != nil {
		t.Fatal(err)
	}
	if out, _ := readOptOut("62812345@c.us"); !out {
		t.Fatal("opt-out not recorded")
	}
	clearOptOut("62812345@c.us")
	if out, _ := readOptOut("62812345@c.us"); out {
		t.Fatal("still opted out after opting back in")
	}
}

// Replying STOP twice must not error: WAHA redelivers webhooks.
func TestRecordOptOutIsIdempotent(t *testing.T) {
	setupWADB(t)
	if _, err := recordOptOut("62812345", "keyword", "STOP"); err != nil {
		t.Fatal(err)
	}
	if _, err := recordOptOut("62812345", "keyword", "BERHENTI"); err != nil {
		t.Fatalf("second opt-out failed: %v", err)
	}
	var n int64
	database.DB.Model(&models.WhatsAppOptOut{}).Count(&n)
	if n != 1 {
		t.Fatalf("opt-out rows = %d, want 1", n)
	}
}
