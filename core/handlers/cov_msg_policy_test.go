package handlers

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"handayani-core/models"
)

type msgPolicyResponse struct {
	Data struct {
		models.WhatsAppSendPolicy
		Defaults    models.WhatsAppSendPolicy `json:"defaults"`
		Queued      int64                     `json:"queued"`
		OldestQueue *time.Time                `json:"oldestQueuedAt"`
		SentMinute  int                       `json:"sentLastMinute"`
		SentHour    int                       `json:"sentLastHour"`
		SentToday   int                       `json:"sentToday"`
		FailedToday int64                     `json:"failedToday"`
		BlockedTodo int64                     `json:"blockedToday"`
		OptOutCount int64                     `json:"optOutCount"`
		Hold        string                    `json:"hold"`
		HoldUntil   *time.Time                `json:"holdUntil"`
		LastSentAt  *time.Time                `json:"lastSentAt"`
		QuietActive bool                      `json:"quietHoursActive"`
	} `json:"data"`
}

func msgGetPolicy(t *testing.T) msgPolicyResponse {
	t.Helper()
	w := callHandler(t, GetSendPolicy, http.MethodGet, "/policy", "/policy", "", msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var out msgPolicyResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The status payload reports what the queue is doing now, not only the
// configured numbers.
func TestMsgGetSendPolicyReportsLiveQueue(t *testing.T) {
	db := msgDB(t)
	p := msgOpenPolicy(t, db)
	p.Paused = true
	db.Save(&p)

	now := time.Now()
	sentAt := now.Add(-30 * time.Second)
	oldest := now.Add(-time.Hour)
	for _, r := range []models.WhatsAppMessageLog{
		{Direction: "outbound", Status: statusSent, SentAt: &sentAt},
		{Direction: "outbound", Status: statusQueued, CreatedAt: oldest},
		{Direction: "outbound", Status: statusQueued},
		{Direction: "outbound", Status: statusFailed},
		{Direction: "outbound", Status: statusBlocked},
		{Direction: "inbound", Status: statusQueued}, // inbound never counts
	} {
		if err := db.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&models.WhatsAppOptOut{PhoneNumber: "62811"})

	got := msgGetPolicy(t).Data
	if !got.Paused || got.Defaults.MaxPerDay != defaultSendPolicy().MaxPerDay {
		t.Fatalf("policy/defaults = %+v / %+v", got.WhatsAppSendPolicy, got.Defaults)
	}
	if got.Queued != 2 || got.FailedToday != 1 || got.BlockedTodo != 1 || got.OptOutCount != 1 {
		t.Fatalf("counts = queued %d failed %d blocked %d optouts %d", got.Queued, got.FailedToday, got.BlockedTodo, got.OptOutCount)
	}
	if got.SentMinute != 1 || got.SentHour != 1 || got.SentToday != 1 {
		t.Fatalf("windows = %d/%d/%d", got.SentMinute, got.SentHour, got.SentToday)
	}
	if got.OldestQueue == nil || !got.OldestQueue.Equal(oldest) {
		t.Fatalf("oldest queued = %v, want %v", got.OldestQueue, oldest)
	}
	if got.LastSentAt == nil || !got.LastSentAt.Equal(sentAt) {
		t.Fatalf("last sent = %v, want %v", got.LastSentAt, sentAt)
	}
	// Paused is reported as the reason nothing leaves, with when it is next
	// looked at.
	if got.Hold != holdPaused || got.HoldUntil == nil || !got.HoldUntil.After(now) {
		t.Fatalf("hold = %q until %v", got.Hold, got.HoldUntil)
	}
}

func TestMsgGetSendPolicyIdle(t *testing.T) {
	db := msgDB(t)
	msgOpenPolicy(t, db)
	got := msgGetPolicy(t).Data
	if got.Hold != "" || got.HoldUntil != nil || got.OldestQueue != nil || got.LastSentAt != nil || got.Queued != 0 {
		t.Fatalf("idle status = %+v", got)
	}
	if got.QuietActive {
		t.Fatal("quiet hours reported active with them switched off")
	}
}

// Every field can be patched on its own, the result is validated, and the
// worker is woken so the change takes effect at once.
func TestMsgUpdateSendPolicyPatchesEveryField(t *testing.T) {
	db := msgDB(t)
	body := `{"paused":true,"maxPerMinute":5,"maxPerHour":70,"maxPerDay":400,"minGapSeconds":9,
		"jitterSeconds":3,"maxPerContactPerDay":7,"quietHoursEnabled":false,"quietStartMinutes":1200,"quietEndMinutes":360}`
	w := callHandler(t, UpdateSendPolicy, http.MethodPut, "/policy", "/policy", body, msgManager)
	if w.Code != http.StatusOK || decodeJSON(t, w)["message"] != "Batas pengiriman tersimpan." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var p models.WhatsAppSendPolicy
	db.First(&p, models.WhatsAppSendPolicyRowID)
	want := models.WhatsAppSendPolicy{ID: 1, Paused: true, MaxPerMinute: 5, MaxPerHour: 70, MaxPerDay: 400,
		MinGapSeconds: 9, JitterSeconds: 3, MaxPerContactPerDay: 7, QuietHoursEnabled: false,
		QuietStartMinutes: 1200, QuietEndMinutes: 360}
	p.UpdatedAt = time.Time{}
	if p != want {
		t.Fatalf("stored = %+v, want %+v", p, want)
	}
	select {
	case <-sendSignal:
	default:
		t.Fatal("saving the policy did not wake the sender")
	}

	// A patch of one field leaves the rest alone.
	callHandler(t, UpdateSendPolicy, http.MethodPut, "/policy", "/policy", `{"paused":false}`, msgManager)
	db.First(&p, models.WhatsAppSendPolicyRowID)
	if p.Paused || p.MaxPerDay != 400 || p.MinGapSeconds != 9 {
		t.Fatalf("after single-field patch = %+v", p)
	}
}

func TestMsgUpdateSendPolicyRejects(t *testing.T) {
	db := msgDB(t)
	for body, want := range map[string]string{
		`{"paused":`:         requestUnreadableText,
		`{"maxPerMinute":0}`: "Batas per menit harus antara 1 dan 60.",
	} {
		w := callHandler(t, UpdateSendPolicy, http.MethodPut, "/policy", "/policy", body, msgManager)
		if w.Code != http.StatusBadRequest || decodeJSON(t, w)["error"] != want {
			t.Fatalf("%s: got %d %s", body, w.Code, w.Body.String())
		}
	}
	var n int64
	db.Model(&models.WhatsAppSendPolicy{}).Count(&n)
	if n != 0 {
		t.Fatal("an invalid policy was saved")
	}
	if len(sendSignal) != 0 {
		t.Fatal("a rejected policy woke the sender")
	}
}

func TestMsgUpdateSendPolicySaveFailure(t *testing.T) {
	db := msgDB(t)
	msgFailWrites(t, db, "whats_app_send_policies")
	w := callHandler(t, UpdateSendPolicy, http.MethodPut, "/policy", "/policy", `{"paused":true}`, msgManager)
	if w.Code != http.StatusInternalServerError || decodeJSON(t, w)["error"] != "Batas pengiriman belum tersimpan. Coba lagi sebentar lagi." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestMsgListOptOutsNewestFirst(t *testing.T) {
	db := msgDB(t)
	base := time.Now()
	db.Create(&models.WhatsAppOptOut{PhoneNumber: "62811", CreatedAt: base.Add(-time.Hour)})
	db.Create(&models.WhatsAppOptOut{PhoneNumber: "62822", CreatedAt: base})

	w := callHandler(t, ListOptOuts, http.MethodGet, "/optouts", "/optouts", "", msgManager)
	var out struct{ Data []models.WhatsAppOptOut }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 2 || out.Data[0].PhoneNumber != "62822" || out.Data[1].PhoneNumber != "62811" {
		t.Fatalf("list = %+v", out.Data)
	}
}

// A number typed by staff is normalised the same way messages are addressed,
// so the opt-out actually suppresses them.
func TestMsgCreateOptOutNormalisesAndSuppresses(t *testing.T) {
	db := msgDB(t)
	ins := seedInstructor(t, db, "ins")
	student := models.Student{Name: "Dewi", InstructorID: ins.ID, WhatsApp: "081234567890", Gender: "female", IsActive: true}
	db.Create(&student)

	w := callHandler(t, CreateOptOut, http.MethodPost, "/optouts", "/optouts",
		`{"phone":"(0812) 3456-7890","note":"  minta lewat telepon  "}`, msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var rec models.WhatsAppOptOut
	db.First(&rec)
	if rec.PhoneNumber != "6281234567890" || rec.Source != "manual" || rec.Note != "minta lewat telepon" ||
		rec.ContactType != ContactStudent || rec.ContactName != "Dewi" {
		t.Fatalf("stored = %+v", rec)
	}
	if _, err := SendAndLog("6281234567890@c.us", "pengingat", NotifySessionReminder, nil); err != ErrOptedOut {
		t.Fatalf("automated send after a manual opt-out returned %v, want ErrOptedOut", err)
	}
}

func TestMsgCreateOptOutRejects(t *testing.T) {
	db := msgDB(t)
	for body, want := range map[string]string{
		`{"phone":`:         "Isi nomor WhatsApp yang ingin dihentikan.",
		`{"phone":"   "}`:   "Isi nomor WhatsApp yang ingin dihentikan.",
		`{"phone":"abc"}`:   "Nomor WhatsApp belum sesuai. Tulis paling banyak 15 angka, misalnya 0812 3456 7890.",
		`{"phone":"1@lid"}`: "Nomor WhatsApp belum sesuai. Tulis paling banyak 15 angka, misalnya 0812 3456 7890.",
	} {
		w := callHandler(t, CreateOptOut, http.MethodPost, "/optouts", "/optouts", body, msgManager)
		if w.Code != http.StatusBadRequest || decodeJSON(t, w)["error"] != want {
			t.Fatalf("%s: got %d %s", body, w.Code, w.Body.String())
		}
	}
	var n int64
	db.Model(&models.WhatsAppOptOut{}).Count(&n)
	if n != 0 {
		t.Fatalf("rejected input stored %d opt-out(s)", n)
	}
}

func TestMsgCreateOptOutSaveFailure(t *testing.T) {
	db := msgDB(t)
	msgFailOn(t, db, "create", "whats_app_opt_outs")
	w := callHandler(t, CreateOptOut, http.MethodPost, "/optouts", "/optouts", `{"phone":"0812345"}`, msgManager)
	if w.Code != http.StatusInternalServerError || decodeJSON(t, w)["error"] != "Nomor belum tersimpan. Coba lagi sebentar lagi." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestMsgDeleteOptOut(t *testing.T) {
	db := msgDB(t)
	keep := models.WhatsAppOptOut{PhoneNumber: "62811"}
	drop := models.WhatsAppOptOut{PhoneNumber: "62822"}
	db.Create(&keep)
	db.Create(&drop)

	w := callHandler(t, DeleteOptOut, http.MethodDelete, "/optouts/:id", "/optouts/2", "", msgManager)
	if w.Code != http.StatusOK || decodeJSON(t, w)["message"] != "Nomor ini bisa menerima notifikasi lagi." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var rows []models.WhatsAppOptOut
	db.Find(&rows)
	if len(rows) != 1 || rows[0].ID != keep.ID {
		t.Fatalf("remaining = %+v", rows)
	}

	// An id that is not a number is a 404, and deletes nothing.
	w = callHandler(t, DeleteOptOut, http.MethodDelete, "/optouts/:id", "/optouts/1=1", "", msgManager)
	if w.Code != http.StatusNotFound {
		t.Fatalf("non-numeric id: %d %s", w.Code, w.Body.String())
	}
	var left int64
	db.Model(&models.WhatsAppOptOut{}).Count(&left)
	if left != 1 {
		t.Fatalf("a non-numeric id deleted rows: %d left", left)
	}

	msgFailOn(t, db, "delete", "whats_app_opt_outs")
	w = callHandler(t, DeleteOptOut, http.MethodDelete, "/optouts/:id", "/optouts/1", "", msgManager)
	if w.Code != http.StatusInternalServerError || decodeJSON(t, w)["error"] != "Nomor belum terhapus dari daftar. Coba lagi sebentar lagi." {
		t.Fatalf("failing delete: %d %s", w.Code, w.Body.String())
	}
}

// An opt-in from an id that is not a phone number cannot clear anyone's
// opt-out.
func TestMsgClearOptOutIgnoresNonPhoneID(t *testing.T) {
	db := msgDB(t)
	db.Create(&models.WhatsAppOptOut{PhoneNumber: "62"})
	clearOptOut("1234@lid")
	var n int64
	db.Model(&models.WhatsAppOptOut{}).Count(&n)
	if n != 1 {
		t.Fatal("an @lid opt-in removed an opt-out")
	}
}
