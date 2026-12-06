package handlers

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/waha"
)

func TestMsgLoadSendPolicyDefaultsAndPerFieldFallback(t *testing.T) {
	db := msgDB(t)
	if got := loadSendPolicy(); got != defaultSendPolicy() {
		t.Fatalf("no row: %+v, want the defaults", got)
	}

	// A row written before the caps existed reads them as zero, which the
	// evaluator would treat as "no limit". Each falls back on its own; the
	// fields that were set survive.
	db.Create(&models.WhatsAppSendPolicy{ID: models.WhatsAppSendPolicyRowID, Paused: true, MinGapSeconds: 3})
	got := loadSendPolicy()
	d := defaultSendPolicy()
	if got.MaxPerMinute != d.MaxPerMinute || got.MaxPerHour != d.MaxPerHour ||
		got.MaxPerDay != d.MaxPerDay || got.MaxPerContactPerDay != d.MaxPerContactPerDay {
		t.Fatalf("caps did not fall back: %+v", got)
	}
	if !got.Paused || got.MinGapSeconds != 3 {
		t.Fatalf("explicit fields were overwritten: %+v", got)
	}
}

func TestMsgClampWait(t *testing.T) {
	for in, want := range map[time.Duration]time.Duration{
		0:                minWait,
		-time.Hour:       minWait,
		30 * time.Second: 30 * time.Second,
		time.Hour:        maxWait,
	} {
		if got := clampWait(in); got != want {
			t.Errorf("clampWait(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestMsgDrainOnceIdleOnEmptyQueue(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	f := msgInstallWAHA(t, okSend)
	if got := drainOnce(time.Now()); got != idleWait {
		t.Fatalf("empty queue wait = %v, want %v", got, idleWait)
	}
	if len(f.requests()) != 0 {
		t.Fatal("WAHA was called with nothing queued")
	}
}

func TestMsgDrainOnceIdleWhenQueueUnreadable(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	if err := db.Migrator().DropTable(&models.WhatsAppMessageLog{}); err != nil {
		t.Fatal(err)
	}
	if got := drainOnce(time.Now()); got != idleWait {
		t.Fatalf("wait = %v, want %v", got, idleWait)
	}
}

// A panic inside a pass is recovered so the single worker goroutine survives.
func TestMsgDrainOnceRecoversFromPanic(t *testing.T) {
	msgDB(t)
	saved := database.DB
	database.DB = nil // every query now panics
	defer func() { database.DB = saved }()
	if got := drainOnce(time.Now()); got != idleWait {
		t.Fatalf("wait after a panic = %v, want %v", got, idleWait)
	}
}

// Attempts are paced before the queue is even read, so a wake-up signal
// cannot skip the gap.
func TestMsgDrainOncePacesFromLastAttempt(t *testing.T) {
	db := msgDB(t)
	p := msgOpenPolicy(t, db)
	p.MinGapSeconds = 20
	db.Save(&p)
	f := msgInstallWAHA(t, okSend)
	SendAndLog("62812@c.us", "hi", ContextManual, nil)

	now := time.Now()
	lastAttemptAt.Store(now.Add(-5 * time.Second).UnixNano())
	if got := drainOnce(now); got != 15*time.Second {
		t.Fatalf("wait = %v, want the 15s left of the gap", got)
	}
	if len(f.requests()) != 0 {
		t.Fatal("sent inside the gap")
	}
}

// One over-messaged contact is deferred on its own; the message behind it
// still goes out.
func TestMsgDrainOnceDefersCappedContactOnly(t *testing.T) {
	db := msgDB(t)
	p := msgOpenPolicy(t, db)
	p.MaxPerContactPerDay = 1
	db.Save(&p)
	f := msgInstallWAHA(t, okSend)
	events := msgSubscribe(t)

	// Kept clear of midnight: the earlier send below is "an hour ago", and in
	// the first hour of the day that lands on yesterday and no longer counts
	// toward today's per-contact cap, so the test failed between 00:00 and 01:00.
	now := time.Now()
	if now.Sub(startOfDay(now)) < 2*time.Hour {
		now = startOfDay(now).Add(2 * time.Hour)
	}
	sentAt := now.Add(-time.Hour)
	db.Create(&models.WhatsAppMessageLog{Direction: "outbound", ChatID: "62811@c.us", Status: statusSent, SentAt: &sentAt})
	early := now.Add(-2 * time.Minute)
	later := now.Add(-time.Minute)
	capped := models.WhatsAppMessageLog{Direction: "outbound", ChatID: "62811@c.us", Content: "lagi", Status: statusQueued, ScheduledAt: &early}
	other := models.WhatsAppMessageLog{Direction: "outbound", ChatID: "62822@c.us", Content: "halo", Status: statusQueued, ScheduledAt: &later}
	db.Create(&capped)
	db.Create(&other)

	if got := drainOnce(now); got != afterSend {
		t.Fatalf("wait = %v, want %v after a send", got, afterSend)
	}
	db.First(&capped, capped.ID)
	if capped.Status != statusQueued || capped.ScheduledAt == nil || !capped.ScheduledAt.Equal(startOfNextDay(now)) {
		t.Fatalf("capped row = %+v, want it held until tomorrow", capped)
	}
	if capped.ErrorDetail == nil || *capped.ErrorDetail != "ditahan: "+holdPerContact {
		t.Fatalf("capped reason = %v", capped.ErrorDetail)
	}
	if ev := msgNextEvent(t, events, "message"); ev["chatId"] != "62811@c.us" || ev["errorDetail"] != "ditahan: "+holdPerContact {
		t.Fatalf("pushed = %v", ev)
	}
	db.First(&other, other.ID)
	if other.Status != statusSent {
		t.Fatalf("the message behind the capped one = %q, want sent", other.Status)
	}
	if r := f.requests(); len(r) != 1 || r[0].Body["chatId"] != "62822@c.us" {
		t.Fatalf("WAHA requests = %+v", r)
	}

	// With only capped messages left, the pass idles.
	lastAttemptAt.Store(0)
	capped.ScheduledAt = &early
	db.Model(&capped).Update("scheduled_at", &early)
	if got := drainOnce(now); got != idleWait {
		t.Fatalf("all deferred: wait = %v, want %v", got, idleWait)
	}
}

// An opt-out that arrives while a message is still queued (held by quiet hours
// or a retry backoff) stops it: the worker re-checks before sending, blocks the
// row, and moves on to the next one.
func TestMsgDrainOnceBlocksMessageQueuedBeforeOptOut(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	f := msgInstallWAHA(t, okSend)

	now := time.Now()
	early := now.Add(-2 * time.Minute)
	later := now.Add(-time.Minute)
	payload := "aGk="
	stale := models.WhatsAppMessageLog{Direction: "outbound", ChatID: "6281234567@c.us", Content: "pengingat",
		Context: ContextWelcome, Status: statusQueued, ScheduledAt: &early, MediaPayload: &payload}
	other := models.WhatsAppMessageLog{Direction: "outbound", ChatID: "62822@c.us", Content: "halo",
		Context: ContextWelcome, Status: statusQueued, ScheduledAt: &later}
	db.Create(&stale)
	db.Create(&other)
	if _, err := recordOptOut("081234567", "keyword", "STOP"); err != nil {
		t.Fatal(err)
	}

	if got := drainOnce(now); got != afterSend {
		t.Fatalf("wait = %v, want %v after sending the next row", got, afterSend)
	}
	db.First(&stale, stale.ID)
	if stale.Status != statusBlocked || stale.ErrorDetail == nil || *stale.ErrorDetail != ErrOptedOut.Error() ||
		stale.MediaPayload != nil {
		t.Fatalf("opted-out row = %+v, want blocked", stale)
	}
	if r := f.requests(); len(r) != 1 || r[0].Body["chatId"] != "62822@c.us" {
		t.Fatalf("WAHA requests = %+v, want only the other contact", r)
	}
}

// Without a WAHA client the message stays queued for a retry, not dropped.
func TestMsgSendQueuedWithoutClientRetries(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	msgUseClient(t, nil)
	SendAndLog("62812@c.us", "hi", ContextManual, nil)

	drainOnce(time.Now())
	got := lastLog(t)
	if got.Status != statusQueued || got.Attempts != 1 || got.ErrorDetail == nil || *got.ErrorDetail != ErrWANotConfigured.Error() {
		t.Fatalf("row = %+v", got)
	}
	if got.ScheduledAt == nil || !got.ScheduledAt.After(time.Now()) {
		t.Fatalf("retry not backed off: %v", got.ScheduledAt)
	}
}

// A queued image goes out as an inline file, and its bytes are dropped from
// the row once sent.
func TestMsgQueuedImageIsSentAndPayloadCleared(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	f := msgInstallWAHA(t, okSend)
	png := []byte{0x89, 'P', 'N', 'G', 1, 2, 3}

	rec, err := SendImageAndLog("62812@c.us", "QR Anda", "qr.png", "image/png", png, NotifyWelcome, msgUint(9))
	if err != nil {
		t.Fatal(err)
	}
	if rec.MessageType != "image" || rec.MediaFilename != "qr.png" || rec.MediaMimeType != "image/png" ||
		rec.MediaPayload == nil || *rec.MediaPayload != base64.StdEncoding.EncodeToString(png) ||
		rec.Content != "QR Anda" || rec.Status != statusQueued || rec.ContextRefID == nil || *rec.ContextRefID != 9 {
		t.Fatalf("queued = %+v", rec)
	}

	drainOnce(time.Now())
	r := f.requests()
	if len(r) != 1 || r[0].Path != "/api/sendImage" || r[0].Body["caption"] != "QR Anda" {
		t.Fatalf("WAHA requests = %+v", r)
	}
	file := r[0].Body["file"].(map[string]any)
	if file["data"] != base64.StdEncoding.EncodeToString(png) || file["filename"] != "qr.png" || file["mimetype"] != "image/png" {
		t.Fatalf("file = %v", file)
	}
	var got models.WhatsAppMessageLog
	db.First(&got, rec.ID)
	if got.Status != statusSent || got.MediaPayload != nil || got.WahaMessageID == nil || *got.WahaMessageID != "MSG_OK" {
		t.Fatalf("after send = %+v", got)
	}
}

func TestMsgQueuedImageFailuresRetry(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	f := msgInstallWAHA(t, msgWAHADown)

	// A payload that is not valid base64 never reaches WAHA.
	bad := models.WhatsAppMessageLog{Direction: "outbound", ChatID: "62811@c.us", MessageType: "image",
		Status: statusQueued, MediaPayload: msgStr("!!not base64!!")}
	db.Create(&bad)
	drainOnce(time.Now())
	db.First(&bad, bad.ID)
	if bad.Attempts != 1 || bad.ErrorDetail == nil || !strings.Contains(*bad.ErrorDetail, "illegal base64") {
		t.Fatalf("bad payload row = %+v", bad)
	}
	if len(f.requests()) != 0 {
		t.Fatal("an undecodable image was sent to WAHA")
	}

	// A WAHA failure on the image is retried like a text failure.
	lastAttemptAt.Store(0)
	SendImageAndLog("62822@c.us", "cap", "a.png", "image/png", []byte{1}, ContextManual, nil)
	drainOnce(time.Now())
	got := lastLog(t)
	if got.Attempts != 1 || got.Status != statusQueued || got.ErrorDetail == nil || !strings.Contains(*got.ErrorDetail, "500") {
		t.Fatalf("WAHA-failed image = %+v", got)
	}
	if r := f.requests(); len(r) != 1 || r[0].Path != "/api/sendImage" {
		t.Fatalf("WAHA requests = %+v", r)
	}
}

// One worker turn: a drain pass, then a wait that a signal cuts short.
func TestMsgSenderStepWaitsForSignalOrDeadline(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	msgInstallWAHA(t, okSend)

	var waits []time.Duration
	never := func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		return make(chan time.Time)
	}
	signalSender()
	senderStep(time.Now(), never) // returns only because of the signal
	if len(waits) != 1 || waits[0] != idleWait {
		t.Fatalf("waits = %v, want one idle wait", waits)
	}

	msgDrainSignal()
	SendAndLog("62812@c.us", "hi", ContextManual, nil) // signals again
	msgDrainSignal()
	fired := func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		return ch
	}
	senderStep(time.Now(), fired) // returns because the deadline fired
	if len(waits) != 2 || waits[1] != afterSend {
		t.Fatalf("waits = %v, want the post-send wait second", waits)
	}
	if got := lastLog(t); got.Status != statusSent {
		t.Fatalf("status = %q, want the pass to have sent", got.Status)
	}
}

func TestMsgResolveContact(t *testing.T) {
	db := msgDB(t)
	ins := seedInstructor(t, db, "ins")
	db.Create(&models.Student{Name: "Sari", InstructorID: ins.ID, WhatsApp: "081200000001", Gender: "female", IsActive: true})
	named := models.User{Username: "mgr", FullName: "Bu Manajer", Role: "manager", WhatsApp: "6281200000002", PasswordHash: "x"}
	bare := models.User{Username: "pak_ins", Role: "instructor", WhatsApp: "081200000003", PasswordHash: "x"}
	db.Create(&named)
	db.Create(&bare)
	db.Create(&models.StudentCrm{Name: "Calon", Phone: "6281200000004"})

	cases := []struct {
		in, typ, name string
	}{
		{"6281200000001@c.us", ContactStudent, "Sari"},
		{"6281200000002@c.us", "manager", "Bu Manajer"},
		{"6281200000003", "instructor", "pak_ins"}, // no full name: username
		{"081200000004", ContactLead, "Calon"},
		{"6289999999@c.us", ContactUnknown, ""},
		{"6281200000001@lid", ContactUnknown, ""}, // a linked-device id is not a number
	}
	for _, tc := range cases {
		got := ResolveContact(tc.in)
		if got.Type != tc.typ || got.Name != tc.name || (tc.typ == ContactUnknown) != (got.ID == nil) {
			t.Errorf("ResolveContact(%q) = %+v, want %s/%s", tc.in, got, tc.typ, tc.name)
		}
	}
}

func TestMsgIsOptedOutIgnoresNonPhoneID(t *testing.T) {
	db := msgDB(t)
	db.Create(&models.WhatsAppOptOut{PhoneNumber: "62"})
	if out, _ := readOptOut("1@lid"); out {
		t.Fatal("an @lid id was matched against the opt-out list")
	}
}

// A row that cannot be written is reported, not silently dropped, and does
// not wake the worker.
func TestMsgEnqueueReportsWriteFailure(t *testing.T) {
	db := msgDB(t)
	msgFailOn(t, db, "create", "whats_app_message_logs")
	if _, err := SendAndLog("62812@c.us", "hi", ContextManual, nil); err == nil {
		t.Fatal("expected the write failure")
	}
	if len(sendSignal) != 0 {
		t.Fatal("a failed enqueue woke the worker")
	}
}

// The two remaining rule branches: a quiet-hours hold, and a window that does
// not wrap midnight.
func TestMsgQuietHoursRules(t *testing.T) {
	p := models.WhatsAppSendPolicy{QuietHoursEnabled: true, QuietStartMinutes: 12 * 60, QuietEndMinutes: 14 * 60}
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.Local)

	if !inQuietHours(p, day.Add(13*time.Hour)) || inQuietHours(p, day.Add(15*time.Hour)) || inQuietHours(p, day.Add(11*time.Hour)) {
		t.Fatal("a 12:00-14:00 window is wrong")
	}
	v := evaluateSendPolicy(p, sendWindow{}, day.Add(13*time.Hour), 0)
	if v.Send || v.Reason != holdQuietHours || v.Scope != deferGlobal || !v.RetryAt.Equal(day.Add(14*time.Hour)) {
		t.Fatalf("verdict = %+v", v)
	}
}

// waha's normaliser and the handlers' must agree, or a number typed in one
// place is stored in a form the other never matches.
func TestMsgPhoneNormalisersAgree(t *testing.T) {
	for _, in := range []string{"0812-3456-7890", "+62 812 3456 7890", "(0812) 3456-7890", "0062 812 3456",
		"812345", "+62 0812 345", "6281234"} {
		if a, b := waha.NormalizePhone(in), normalizeWhatsApp(in); a != b {
			t.Errorf("%q: waha %q vs handlers %q", in, a, b)
		}
	}
}
