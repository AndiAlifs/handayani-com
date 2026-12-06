package handlers

import (
	"net/http"
	"strings"
	"testing"
)

// A token right after a stray brace is still a token. "{nama {murid}" used
// to be read as one span of prose, so {murid} was never checked against the
// kind's placeholders and could be saved where nothing fills it.
func TestPass34TokenAfterAStrayBraceIsChecked(t *testing.T) {
	got := templateTokens("Halo {nama {murid}, jam {jam}")
	want := []string{"{murid}", "{jam}"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("tokens %v, want %v", got, want)
	}

	msgDB(t)
	// The website greeting offers {nama} and {kursus}, never {murid}.
	code, body := msgPutNotification(t, NotifyLeadWelcome, `{"templateText":"Halo {kursus {murid}"}`)
	if code != http.StatusBadRequest || !strings.Contains(body["error"].(string), "{murid}") {
		t.Fatalf("a hidden unknown token was saved: %d %v", code, body)
	}
}

// A template is one WhatsApp message, bounded like the textarea.
func TestPass34TemplateLengthIsBounded(t *testing.T) {
	msgDB(t)
	code, _ := msgPutNotification(t, NotifyLeadWelcome, `{"templateText":"`+strings.Repeat("a", 4001)+`"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("a 4001-character template: %d, want 400", code)
	}
	if code, body := msgPutNotification(t, NotifyLeadWelcome, `{"templateText":"`+strings.Repeat("é", 4000)+`"}`); code != http.StatusOK {
		t.Fatalf("4000 characters: %d %v", code, body)
	}
}
