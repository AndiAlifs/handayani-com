package handlers

import (
	"net/http"
	"strings"
	"testing"
)

// A test message to a number that cannot be one is refused before anything
// is queued: a long number overflowed phone_number (varchar 24 on Postgres)
// and read as WAHA being down; a short one was queued for a chat that cannot
// exist.
func TestPass28SendTestMessageChecksTheNumber(t *testing.T) {
	db := msgDB(t)
	for _, phone := range []string{"0812", "123", strings.Repeat("8", 30), "abc"} {
		w := callHandler(t, SendTestMessage, http.MethodPost, "/send", "/send",
			`{"phone":"`+phone+`","text":"tes"}`, msgManager)
		if w.Code != http.StatusBadRequest || !strings.Contains(decodeJSON(t, w)["error"].(string), "Nomor WhatsApp belum sesuai") {
			t.Errorf("%q: %d %s", phone, w.Code, w.Body.String())
		}
	}
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("invalid numbers queued %d message(s)", len(rows))
	}
	// The shortest and longest real forms still go through.
	for _, phone := range []string{"0812345678", "+62 812 3456 7890 12"} {
		w := callHandler(t, SendTestMessage, http.MethodPost, "/send", "/send",
			`{"phone":"`+phone+`","text":"tes"}`, msgManager)
		if w.Code != http.StatusOK {
			t.Errorf("%q: %d %s", phone, w.Code, w.Body.String())
		}
	}
}
