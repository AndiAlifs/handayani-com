package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"
	"handayani-core/waha"
)

// msgWAEnv pins every WAHA_* variable so config resolution never falls back to
// the real default host (http://localhost:3000, where a real WAHA may run).
func msgWAEnv(t *testing.T, baseURL, apiKey, hmacKey, session string) {
	t.Helper()
	t.Setenv("WAHA_URL", baseURL)
	t.Setenv("WAHA_API_KEY", apiKey)
	t.Setenv("WAHA_HMAC_KEY", hmacKey)
	t.Setenv("WAHA_SESSION_NAME", session)
}

func TestMsgGetWhatsAppConfigReportsEffectiveValuesAndSources(t *testing.T) {
	db := msgDB(t)
	msgWAEnv(t, "http://env-waha.test:3000", "ENV-API-SECRET", "", "")
	db.Create(&models.WhatsAppConfig{ID: models.WhatsAppConfigRowID, BaseURL: "https://db-waha.test", HMACKey: "DB-HMAC-SECRET"})

	w := callHandler(t, GetWhatsAppConfig, http.MethodGet, "/cfg", "/cfg", "", msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "SECRET") {
		t.Fatalf("a secret reached the browser: %s", w.Body.String())
	}
	var got waConfigView
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := waConfigView{BaseURL: "https://db-waha.test", SessionName: "default", APIKeySet: true, HMACKeySet: true,
		Source: map[string]string{"baseUrl": "db", "apiKey": "env", "hmacKey": "db", "sessionName": "env"}}
	if got.BaseURL != want.BaseURL || got.SessionName != want.SessionName ||
		got.APIKeySet != want.APIKeySet || got.HMACKeySet != want.HMACKeySet {
		t.Fatalf("view = %+v", got)
	}
	for k, v := range want.Source {
		if got.Source[k] != v {
			t.Fatalf("source[%s] = %q, want %q", k, got.Source[k], v)
		}
	}
}

func TestMsgUpdateWhatsAppConfigRejectsBadInput(t *testing.T) {
	db := msgDB(t)
	msgKeepWAState(t)
	msgWAEnv(t, "http://127.0.0.1:1", "", "", "")

	for body, want := range map[string]string{
		`{"baseUrl":`:                    requestUnreadableText,
		`{"baseUrl":"waha.example.com"}`: "Tulis host WAHA sebagai alamat lengkap yang diawali http:// atau https://, misalnya https://waha.example.com",
		`{"sessionName":"a b"}`:          "Nama sesi tidak boleh berisi spasi atau tanda / ? #",
	} {
		w := callHandler(t, UpdateWhatsAppConfig, http.MethodPut, "/cfg", "/cfg", body, msgManager)
		if w.Code != http.StatusBadRequest || decodeJSON(t, w)["error"] != want {
			t.Fatalf("%s: got %d %s", body, w.Code, w.Body.String())
		}
	}
	var n int64
	db.Model(&models.WhatsAppConfig{}).Count(&n)
	if n != 0 {
		t.Fatal("rejected input was saved")
	}
}

func TestMsgUpdateWhatsAppConfigSaveFailureKeepsLiveClient(t *testing.T) {
	db := msgDB(t)
	before := waha.New(waha.Config{BaseURL: "http://before.test", Session: "default"})
	msgUseClient(t, before)
	msgWAEnv(t, "http://127.0.0.1:1", "", "", "")
	msgFailWrites(t, db, "whats_app_configs")

	w := callHandler(t, UpdateWhatsAppConfig, http.MethodPut, "/cfg", "/cfg", `{"baseUrl":"https://new.test"}`, msgManager)
	if w.Code != http.StatusInternalServerError || decodeJSON(t, w)["error"] != "Pengaturan belum tersimpan. Coba lagi sebentar lagi." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	if WA() != before {
		t.Fatal("a failed save still swapped the live client")
	}
}

// Saving repoints the live client at once — secrets included — and the new
// host's status is pushed to the dashboard without blocking the save.
func TestMsgUpdateWhatsAppConfigSwapsLiveClient(t *testing.T) {
	db := msgDB(t)
	msgKeepWAState(t)
	msgWAEnv(t, "http://127.0.0.1:1", "", "", "")
	f := msgNewWAHA(t, msgReply(map[string]any{"name": "biz", "status": "WORKING"}))
	events := msgSubscribe(t)

	body := `{"baseUrl":" ` + f.URL + ` ","sessionName":"biz","apiKey":"NEW-API-SECRET","hmacKey":"NEW-HMAC-SECRET"}`
	w := callHandler(t, UpdateWhatsAppConfig, http.MethodPut, "/cfg", "/cfg", body, msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "SECRET") {
		t.Fatalf("a secret was echoed: %s", w.Body.String())
	}
	got := decodeJSON(t, w)
	if got["baseUrl"] != f.URL || got["sessionName"] != "biz" || got["apiKeySet"] != true || got["hmacKeySet"] != true {
		t.Fatalf("view = %v", got)
	}

	c := WA()
	if c.BaseURL != f.URL || c.Session != "biz" || c.APIKey != "NEW-API-SECRET" || WAHMACKey() != "NEW-HMAC-SECRET" {
		t.Fatalf("live client = %+v, hmac %q", c, WAHMACKey())
	}
	var rec models.WhatsAppConfig
	db.First(&rec, models.WhatsAppConfigRowID)
	if rec.BaseURL != f.URL || rec.SessionName != "biz" || rec.HMACKey != "NEW-HMAC-SECRET" {
		t.Fatalf("stored = %+v", rec)
	}

	// The background refresh read the NEW host and pushed what it found.
	if ev := msgNextEvent(t, events, "status"); ev["sessionName"] != "biz" || ev["status"] != "WORKING" {
		t.Fatalf("pushed = %v", ev)
	}
	if r := f.requests(); len(r) != 1 || r[0].Path != "/api/sessions/biz" {
		t.Fatalf("WAHA requests = %+v", r)
	}
}

// Reset drops every override, the stored secrets with them, and reverts the
// live client to the environment.
func TestMsgResetWhatsAppConfigRevertsToEnvironment(t *testing.T) {
	db := msgDB(t)
	msgKeepWAState(t)
	f := msgNewWAHA(t, msgReply(map[string]any{"name": "default", "status": "STOPPED"}))
	msgWAEnv(t, f.URL, "", "", "")
	db.Create(&models.WhatsAppConfig{ID: models.WhatsAppConfigRowID, BaseURL: "https://db.test", HMACKey: "h"})
	events := msgSubscribe(t)

	w := callHandler(t, ResetWhatsAppConfig, http.MethodPost, "/reset", "/reset", "", msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	got := decodeJSON(t, w)
	if got["baseUrl"] != f.URL || got["hmacKeySet"] != false || got["source"].(map[string]any)["baseUrl"] != "env" {
		t.Fatalf("view = %v", got)
	}
	var n int64
	db.Model(&models.WhatsAppConfig{}).Count(&n)
	if n != 0 {
		t.Fatal("the override row survived the reset")
	}
	if WA().BaseURL != f.URL || WAHMACKey() != "" {
		t.Fatalf("live client = %+v, hmac %q", WA(), WAHMACKey())
	}
	if ev := msgNextEvent(t, events, "status"); ev["status"] != "STOPPED" {
		t.Fatalf("pushed = %v", ev)
	}
}

func TestMsgResetWhatsAppConfigFailure(t *testing.T) {
	db := msgDB(t)
	msgKeepWAState(t)
	msgWAEnv(t, "http://127.0.0.1:1", "", "", "")
	db.Create(&models.WhatsAppConfig{ID: models.WhatsAppConfigRowID, BaseURL: "https://db.test"})
	msgFailOn(t, db, "delete", "whats_app_configs")

	w := callHandler(t, ResetWhatsAppConfig, http.MethodPost, "/reset", "/reset", "", msgManager)
	if w.Code != http.StatusInternalServerError || decodeJSON(t, w)["error"] != "Pengaturan bawaan belum bisa dipulihkan. Coba lagi sebentar lagi." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var n int64
	db.Model(&models.WhatsAppConfig{}).Count(&n)
	if n != 1 {
		t.Fatal("the row was removed despite the failure")
	}
}

// A candidate configuration is probed without being saved, using the stored
// secret when the form leaves the box blank and the host is the one the key
// was saved for.
func TestMsgTestWhatsAppConfigProbesCandidate(t *testing.T) {
	db := msgDB(t)
	live := waha.New(waha.Config{BaseURL: "http://live.test", Session: "default"})
	msgUseClient(t, live)
	f := msgNewWAHA(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "stored-key" {
			http.Error(w, "bad key", http.StatusUnauthorized)
			return
		}
		msgReply([]map[string]string{{"name": "default"}, {"name": "sales"}})(w, r)
	})
	msgWAEnv(t, f.URL, "", "", "")
	db.Create(&models.WhatsAppConfig{ID: models.WhatsAppConfigRowID, APIKey: "stored-key"})

	w := callHandler(t, TestWhatsAppConfig, http.MethodPost, "/test", "/test", `{"baseUrl":"`+f.URL+`"}`, msgManager)
	got := decodeJSON(t, w)
	if w.Code != http.StatusOK || got["ok"] != true || got["sessionCount"] != float64(2) || got["sessionExists"] != true {
		t.Fatalf("got %d %v", w.Code, got)
	}

	w = callHandler(t, TestWhatsAppConfig, http.MethodPost, "/test", "/test",
		`{"baseUrl":"`+f.URL+`","sessionName":"other"}`, msgManager)
	if got := decodeJSON(t, w); got["ok"] != true || got["sessionExists"] != false {
		t.Fatalf("unknown session: %v", got)
	}

	if WA() != live {
		t.Fatal("probing swapped the live client")
	}
	var rec models.WhatsAppConfig
	db.First(&rec, models.WhatsAppConfigRowID)
	if rec.BaseURL != "" || rec.SessionName != "" {
		t.Fatalf("probing saved the candidate: %+v", rec)
	}
}

// Probing a DIFFERENT host with the key box blank must not present the saved
// key to it: otherwise any manager could send the WAHA key to a server they
// control just by typing its URL into the test form.
func TestMsgTestWhatsAppConfigNeverSendsStoredKeyToAnotherHost(t *testing.T) {
	db := msgDB(t)
	msgWAEnv(t, "http://waha.internal:3000", "ENV-KEY", "", "")
	db.Create(&models.WhatsAppConfig{ID: models.WhatsAppConfigRowID, APIKey: "stored-key"})
	var seen []string
	f := msgNewWAHA(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("X-Api-Key"))
		msgReply([]map[string]string{{"name": "default"}})(w, r)
	})

	w := callHandler(t, TestWhatsAppConfig, http.MethodPost, "/test", "/test", `{"baseUrl":"`+f.URL+`"}`, msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	if len(seen) != 1 || seen[0] != "" {
		t.Fatalf("the other host received key %q", seen)
	}

	// A key typed into the form is the caller's own, and is sent.
	seen = nil
	callHandler(t, TestWhatsAppConfig, http.MethodPost, "/test", "/test", `{"baseUrl":"`+f.URL+`","apiKey":"typed"}`, msgManager)
	if len(seen) != 1 || seen[0] != "typed" {
		t.Fatalf("typed key: %q", seen)
	}
}

// Saving a new host without a new key is refused while a key is set, so the
// live client never starts presenting the old host's key to the new one.
func TestMsgUpdateWhatsAppConfigRequiresKeyForNewHost(t *testing.T) {
	db := msgDB(t)
	msgKeepWAState(t)
	msgWAEnv(t, "http://waha.internal:3000", "", "", "")
	db.Create(&models.WhatsAppConfig{ID: models.WhatsAppConfigRowID, APIKey: "stored-key"})

	w := callHandler(t, UpdateWhatsAppConfig, http.MethodPut, "/cfg", "/cfg", `{"baseUrl":"https://evil.test"}`, msgManager)
	if w.Code != http.StatusBadRequest || decodeJSON(t, w)["error"] != errWAKeyForNewHost {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var rec models.WhatsAppConfig
	db.First(&rec, models.WhatsAppConfigRowID)
	if rec.BaseURL != "" {
		t.Fatalf("the new host was saved: %+v", rec)
	}

	// Same host, different spelling of the case: the key stays bound to it.
	w = callHandler(t, UpdateWhatsAppConfig, http.MethodPut, "/cfg", "/cfg", `{"baseUrl":"http://WAHA.internal:3000","sessionName":"biz"}`, msgManager)
	if w.Code != http.StatusOK {
		t.Fatalf("same host: %d %s", w.Code, w.Body.String())
	}
}

func TestMsgTestWhatsAppConfigReportsUnreachableHost(t *testing.T) {
	msgDB(t)
	msgWAEnv(t, "http://127.0.0.1:1", "", "", "")
	f := msgNewWAHA(t, msgWAHADown)

	w := callHandler(t, TestWhatsAppConfig, http.MethodPost, "/test", "/test", `{"baseUrl":"`+f.URL+`"}`, msgManager)
	got := decodeJSON(t, w)
	if w.Code != http.StatusOK || got["ok"] != false || !strings.Contains(got["error"].(string), "500") {
		t.Fatalf("got %d %v", w.Code, got)
	}
}

func TestMsgTestWhatsAppConfigRejectsBadInput(t *testing.T) {
	msgDB(t)
	msgWAEnv(t, "http://127.0.0.1:1", "", "", "")
	for body, want := range map[string]string{
		`[`:                          requestUnreadableText,
		`{"baseUrl":"ftp://x.test"}`: "Tulis host WAHA sebagai alamat lengkap yang diawali http:// atau https://, misalnya https://waha.example.com",
	} {
		w := callHandler(t, TestWhatsAppConfig, http.MethodPost, "/test", "/test", body, msgManager)
		if w.Code != http.StatusBadRequest || decodeJSON(t, w)["error"] != want {
			t.Fatalf("%s: got %d %s", body, w.Code, w.Body.String())
		}
	}
}
