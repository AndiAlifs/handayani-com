package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"handayani-core/models"
	"handayani-core/waha"

	"gorm.io/gorm"
)

func p41ResetWA(t *testing.T) {
	t.Cleanup(func() {
		waMu.Lock()
		waCfg, waClient = waha.Config{}, nil
		waMu.Unlock()
	})
}

// A failed read of the stored WAHA settings was taken for "no row". The form
// sends both secrets blank, meaning "unchanged", so the save that followed
// wrote the stored API key and HMAC key over with nothing, and WhatsApp went
// unauthenticated against WAHA with no sign of why.
func TestPass41FailedReadDoesNotWipeStoredSecrets(t *testing.T) {
	db := newTestDB(t)
	p41ResetWA(t)
	t.Setenv("WAHA_URL", "http://env-host:3000")
	if err := db.Create(&models.WhatsAppConfig{
		ID: models.WhatsAppConfigRowID, BaseURL: "http://waha.local", APIKey: "stored-key", HMACKey: "stored-hmac",
	}).Error; err != nil {
		t.Fatal(err)
	}
	ReloadWAConfig()

	failing := true
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool {
		return failing && tx.Statement.Table == "whats_app_configs"
	})

	w := callHandler(t, UpdateWhatsAppConfig, http.MethodPut, "/x", "/x",
		`{"baseUrl":"http://waha.local","sessionName":"default"}`, asUser{ID: 1, Role: "manager"})
	pplExpect(t, w, http.StatusInternalServerError, waConfigReadFailedText)
	pplExpect(t, callHandler(t, TestWhatsAppConfig, http.MethodPost, "/x", "/x",
		`{"baseUrl":"http://waha.local"}`, asUser{ID: 1, Role: "manager"}), http.StatusInternalServerError, waConfigReadFailedText)
	pplExpect(t, callHandler(t, GetWhatsAppConfig, http.MethodGet, "/x", "/x", "", asUser{ID: 1, Role: "manager"}),
		http.StatusInternalServerError, waConfigReadFailedText)

	// A reload during the outage keeps the live host rather than falling
	// back to the environment's.
	ReloadWAConfig()
	if got := WA().BaseURL; got != "http://waha.local" {
		t.Errorf("live WAHA host after a failed reload = %q, want the stored one", got)
	}
	if got := WAHMACKey(); got != "stored-hmac" {
		t.Errorf("live HMAC key after a failed reload = %q, want the stored one", got)
	}

	failing = false
	var rec models.WhatsAppConfig
	if err := db.First(&rec, models.WhatsAppConfigRowID).Error; err != nil {
		t.Fatal(err)
	}
	if rec.APIKey != "stored-key" || rec.HMACKey != "stored-hmac" {
		t.Fatalf("stored secrets after a failed read: api %q, hmac %q", rec.APIKey, rec.HMACKey)
	}
}

// The client appends "/api/..." to the base URL, so one entered with a
// trailing slash, as a browser's address bar copies it, sent every call to
// "//api/...", which WAHA's router does not match.
func TestPass41TrailingSlashIsNormalised(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	if _, err := waha.New(waha.Config{BaseURL: srv.URL + "/", Session: "default"}).ListSessions(); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "/api/sessions" {
		t.Fatalf("WAHA saw %v, want [/api/sessions]", paths)
	}

	rec := applyWAConfigReq(models.WhatsAppConfig{}, waConfigReq{BaseURL: " https://waha.example.com// "})
	if rec.BaseURL != "https://waha.example.com" {
		t.Fatalf("stored base URL = %q", rec.BaseURL)
	}
}

// The whats_app_configs columns are 255 (host, keys) and 64 (session) wide.
func TestPass41ConfigFieldsFitTheirColumns(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	cases := map[string]waConfigReq{
		"host":    {BaseURL: "https://" + long(250) + ".com"},
		"session": {SessionName: long(maxWASessionRunes + 1)},
		"api key": {APIKey: long(maxWAKeyRunes + 1)},
		"hmac":    {HMACKey: long(maxWAKeyRunes + 1)},
	}
	for name, req := range cases {
		if msg := validateWAConfig(req); msg == "" {
			t.Errorf("%s over its column width was accepted", name)
		}
	}
	if msg := validateWAConfig(waConfigReq{BaseURL: "https://waha.example.com", SessionName: "default"}); msg != "" {
		t.Errorf("a normal config was refused: %q", msg)
	}
}
