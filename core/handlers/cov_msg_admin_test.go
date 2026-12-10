package handlers

import (
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

var msgManager = asUser{ID: 1, Role: "manager"}

// A live status read is cached locally and pushed to every open dashboard.
func TestMsgGetWhatsAppStatusSyncsLiveSession(t *testing.T) {
	db := msgDB(t)
	f := msgInstallWAHA(t, msgReply(map[string]any{
		"name": "default", "status": "WORKING",
		"me": map[string]string{"id": "628111@c.us", "pushName": "YPA"},
	}))
	events := msgSubscribe(t)

	w := callHandler(t, GetWhatsAppStatus, http.MethodGet, "/status", "/status", "", msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d %s", w.Code, w.Body.String())
	}
	got := decodeJSON(t, w)
	if got["status"] != "WORKING" || got["phoneNumber"] != "628111@c.us" || got["sessionName"] != "default" {
		t.Fatalf("response = %v", got)
	}
	if r := f.requests(); len(r) != 1 || r[0].Path != "/api/sessions/default" {
		t.Fatalf("WAHA requests = %+v", r)
	}

	var rec models.WhatsAppSession
	if err := db.Where("session_name = ?", "default").First(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if rec.Status != "WORKING" || rec.PhoneNumber != "628111@c.us" || rec.LastSyncedAt.IsZero() {
		t.Fatalf("cached row = %+v", rec)
	}
	if ev := msgNextEvent(t, events, "status"); ev["status"] != "WORKING" {
		t.Fatalf("pushed status = %v", ev)
	}

	// A later read updates the same row rather than adding another.
	callHandler(t, GetWhatsAppStatus, http.MethodGet, "/status", "/status", "", msgManager)
	var n int64
	db.Model(&models.WhatsAppSession{}).Count(&n)
	if n != 1 {
		t.Fatalf("session rows = %d, want 1", n)
	}
}

// WAHA being down never fails the page: the last known status is served, or a
// STOPPED placeholder when nothing is known.
func TestMsgGetWhatsAppStatusDegradesWhenWAHADown(t *testing.T) {
	db := msgDB(t)
	msgInstallWAHA(t, msgWAHADown)

	w := callHandler(t, GetWhatsAppStatus, http.MethodGet, "/status", "/status", "", msgManager)
	got := decodeJSON(t, w)
	if w.Code != http.StatusOK || got["status"] != "STOPPED" || got["sessionName"] != "default" {
		t.Fatalf("no cache: %d %v", w.Code, got)
	}
	var n int64
	db.Model(&models.WhatsAppSession{}).Count(&n)
	if n != 0 {
		t.Fatal("the placeholder must not be written to the cache")
	}

	db.Create(&models.WhatsAppSession{SessionName: "default", Status: "SCAN_QR_CODE", PhoneNumber: "628"})
	w = callHandler(t, GetWhatsAppStatus, http.MethodGet, "/status", "/status", "", msgManager)
	if got := decodeJSON(t, w); got["status"] != "SCAN_QR_CODE" || got["phoneNumber"] != "628" {
		t.Fatalf("cached: %v", got)
	}
}

// Each session control posts to its WAHA action and returns the synced row.
func TestMsgSessionControlsCallWAHA(t *testing.T) {
	db := msgDB(t)
	f := msgInstallWAHA(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sessions" { // StartSession registers first
			w.WriteHeader(http.StatusCreated)
			return
		}
		msgReply(map[string]any{"name": "default", "status": "STARTING"})(w, r)
	})

	for _, tc := range []struct {
		name string
		h    gin.HandlerFunc
		want []string
	}{
		{"start", StartWhatsApp, []string{"POST /api/sessions", "POST /api/sessions/default/start"}},
		{"stop", StopWhatsApp, []string{"POST /api/sessions/default/stop"}},
		{"restart", RestartWhatsApp, []string{"POST /api/sessions/default/restart"}},
		{"logout", LogoutWhatsApp, []string{"POST /api/sessions/default/logout"}},
	} {
		before := len(f.requests())
		w := callHandler(t, tc.h, http.MethodPost, "/x", "/x", "", msgManager)
		if w.Code != http.StatusOK || decodeJSON(t, w)["status"] != "STARTING" {
			t.Fatalf("%s: %d %s", tc.name, w.Code, w.Body.String())
		}
		var got []string
		for _, r := range f.requests()[before:] {
			got = append(got, r.Method+" "+r.Path)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("%s: WAHA calls = %v, want %v", tc.name, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s: WAHA calls = %v, want %v", tc.name, got, tc.want)
			}
		}
	}
	var rec models.WhatsAppSession
	db.Where("session_name = ?", "default").First(&rec)
	if rec.Status != "STARTING" {
		t.Fatalf("cached status = %q", rec.Status)
	}
}

func TestMsgSessionControlReportsWAHAFailure(t *testing.T) {
	db := msgDB(t)
	msgInstallWAHA(t, msgWAHADown)

	w := callHandler(t, StopWhatsApp, http.MethodPost, "/stop", "/stop", "", msgManager)
	if w.Code != http.StatusBadGateway || decodeJSON(t, w)["error"] != "Layanan WhatsApp belum bisa dihubungi. Coba lagi sebentar lagi." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var n int64
	db.Model(&models.WhatsAppSession{}).Count(&n)
	if n != 0 {
		t.Fatal("a failed action must not touch the cached status")
	}
}

func TestMsgGetWhatsAppQR(t *testing.T) {
	msgDB(t)
	msgInstallWAHA(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG-qr"))
	})
	w := callHandler(t, GetWhatsAppQR, http.MethodGet, "/qr", "/qr", "", msgManager)
	if w.Code != http.StatusOK || w.Body.String() != "\x89PNG-qr" || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("got %d %q %q", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}

	msgInstallWAHA(t, msgWAHADown)
	w = callHandler(t, GetWhatsAppQR, http.MethodGet, "/qr", "/qr", "", msgManager)
	if w.Code != http.StatusBadGateway || decodeJSON(t, w)["error"] != "Kode QR WhatsApp belum bisa dimuat. Coba lagi sebentar lagi." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestMsgSendTestMessageRejectsIncompleteInput(t *testing.T) {
	db := msgDB(t)
	for _, body := range []string{`not json`, `{"phone":"0812"}`, `{"text":"hi"}`} {
		w := callHandler(t, SendTestMessage, http.MethodPost, "/send", "/send", body, msgManager)
		if w.Code != http.StatusBadRequest || decodeJSON(t, w)["error"] != "Isi nomor WhatsApp dan teks pesan, lalu kirim lagi." {
			t.Fatalf("%s: got %d %s", body, w.Code, w.Body.String())
		}
	}
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("rejected input queued %d message(s)", len(rows))
	}
}

// A number typed with punctuation reaches the right chat id.
func TestMsgSendTestMessageNormalisesPunctuatedNumber(t *testing.T) {
	db := msgDB(t)
	w := callHandler(t, SendTestMessage, http.MethodPost, "/send", "/send",
		`{"phone":"(0812) 3456-7890","text":"tes"}`, msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	rows := msgLogs(t, db)
	if len(rows) != 1 || rows[0].ChatID != "6281234567890@c.us" || rows[0].Context != ContextManual {
		t.Fatalf("rows = %+v", rows)
	}
}

// A message that could not even be queued is an error naming that, not a
// silent success.
func TestMsgSendTestMessageReportsQueueFailure(t *testing.T) {
	db := msgDB(t)
	msgFailOn(t, db, "create", "whats_app_message_logs")

	w := callHandler(t, SendTestMessage, http.MethodPost, "/send", "/send",
		`{"phone":"081234567890","text":"hi"}`, msgManager)
	if w.Code != http.StatusInternalServerError || !strings.Contains(decodeJSON(t, w)["error"].(string), "antrean") {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}
