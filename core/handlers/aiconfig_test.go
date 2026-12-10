package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupAIDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.AIConfig{}); err != nil {
		t.Fatal(err)
	}
	database.DB = db
}

// clearAIEnv blanks the three AI_* variables so a developer's own shell
// cannot change what a test sees.
func clearAIEnv(t *testing.T) {
	t.Helper()
	t.Setenv("AI_API_KEY", "")
	t.Setenv("AI_MODEL", "")
	t.Setenv("AI_BASE_URL", "")
}

// With nothing configured anywhere, the assistant must still have a usable
// persona, a contact number and a model name — the service falls back to a
// deterministic reply, and that reply has to name somebody to call.
func TestResolveAIConfigFallsBackToShippedDefaults(t *testing.T) {
	got := resolveAIConfig(models.AIConfig{}, aiEnv{})
	if got.Persona != DefaultAIPersona {
		t.Error("no persona with nothing stored")
	}
	if got.ContactInfo != DefaultAIContactInfo {
		t.Error("no contact info with nothing stored")
	}
	if got.Model == "" {
		t.Error("no model name with nothing stored or in the environment")
	}
	if got.APIKey != "" {
		t.Errorf("invented an API key: %q", got.APIKey)
	}
}

func TestResolveAIConfigDefaults(t *testing.T) {
	got := resolveAIConfig(models.AIConfig{}, aiEnv{})
	if got.BaseURL != DefaultAIBaseURL || got.Model != DefaultAIModel || got.APIKey != "" || got.KeySource != "unset" {
		t.Fatalf("defaults = %+v", got)
	}
}

func TestResolveAIConfigPrefersStoredOverEnv(t *testing.T) {
	rec := models.AIConfig{
		Model:         "m-stored",
		APIKey:        "stored-key",
		APIKeyBaseURL: DefaultAIBaseURL,
		Persona:       "Anda adalah Budi.",
		ContactInfo:   "0800-0000",
	}
	got := resolveAIConfig(rec, aiEnv{Model: "m-env", APIKey: "env-key"})
	if got.Model != "m-stored" || got.APIKey != "stored-key" || got.KeySource != "db" {
		t.Fatalf("stored values did not win: %+v", got)
	}
	if got.Persona != "Anda adalah Budi." || got.ContactInfo != "0800-0000" {
		t.Fatalf("stored copy did not win: %+v", got)
	}
}

// A blank stored field must REVERT to the environment, not blank out the live
// value — that is what makes clearing a box a safe way to undo an override.
func TestResolveAIConfigBlankStoredFieldRevertsToEnv(t *testing.T) {
	got := resolveAIConfig(models.AIConfig{Model: "   "}, aiEnv{Model: "m-env", APIKey: "env-key"})
	if got.Model != "m-env" {
		t.Errorf("model = %q, want the environment value", got.Model)
	}
	if got.APIKey != "env-key" || got.KeySource != "env" {
		t.Errorf("key = %q (%s), want the environment value", got.APIKey, got.KeySource)
	}
}

// The key goes only to the address it was saved for, and the environment key
// only to the environment (or default) address.
func TestResolveAIConfigKeyBoundToItsHost(t *testing.T) {
	cases := []struct {
		name                string
		rec                 models.AIConfig
		env                 aiEnv
		base, key, keySrc   string
	}{
		{"a: stored key bound to its stored base, trailing slash ignored",
			models.AIConfig{BaseURL: "https://api.groq.com/openai/v1/", APIKey: "k", APIKeyBaseURL: "https://api.groq.com/openai/v1"},
			aiEnv{}, "https://api.groq.com/openai/v1", "k", "db"},
		{"b: stored key never reaches another host",
			models.AIConfig{BaseURL: "https://evil.example/v1", APIKey: "k", APIKeyBaseURL: "https://openrouter.ai/api/v1"},
			aiEnv{}, "https://evil.example/v1", "", "unset"},
		{"c: legacy Gemini key with no binding reads as unset",
			models.AIConfig{APIKey: "gemini-key"},
			aiEnv{APIKey: ""}, DefaultAIBaseURL, "", "unset"},
		{"d: env key never reaches a stored base",
			models.AIConfig{BaseURL: "https://other.example/v1"},
			aiEnv{APIKey: "envk"}, "https://other.example/v1", "", "unset"},
		{"e: env key with no stored base",
			models.AIConfig{},
			aiEnv{APIKey: "envk"}, DefaultAIBaseURL, "envk", "env"},
		{"f: stored key bound to the env base wins over the env key",
			models.AIConfig{APIKey: "k", APIKeyBaseURL: "https://api.openai.com/v1"},
			aiEnv{BaseURL: "https://api.openai.com/v1", APIKey: "envk"}, "https://api.openai.com/v1", "k", "db"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveAIConfig(tc.rec, tc.env)
			if got.BaseURL != tc.base || got.APIKey != tc.key || got.KeySource != tc.keySrc {
				t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)",
					got.BaseURL, got.APIKey, got.KeySource, tc.base, tc.key, tc.keySrc)
			}
		})
	}
}

func TestAIConfigSourceReportsWhereValuesCameFrom(t *testing.T) {
	rec := models.AIConfig{Model: "x"}
	env := aiEnv{Model: "m-env", APIKey: "env-key"}
	src := aiConfigSource(rec, env, resolveAIConfig(rec, env))
	if src["model"] != "db" {
		t.Errorf("model source = %q, want db", src["model"])
	}
	if src["apiKey"] != "env" {
		t.Errorf("apiKey source = %q, want env", src["apiKey"])
	}
	if src["persona"] != "default" {
		t.Errorf("persona source = %q, want default", src["persona"])
	}
	if src["baseUrl"] != "default" {
		t.Errorf("baseUrl source = %q, want default", src["baseUrl"])
	}

	// No key anywhere must read as unset rather than as a default: there is no
	// sensible default for a credential, and "default" would imply one exists.
	src = aiConfigSource(models.AIConfig{}, aiEnv{}, resolveAIConfig(models.AIConfig{}, aiEnv{}))
	if src["apiKey"] != "unset" || src["model"] != "default" {
		t.Errorf("sources = %v, want apiKey unset and model default", src)
	}

	env = aiEnv{BaseURL: "https://api.openai.com/v1", Model: "m-env"}
	src = aiConfigSource(models.AIConfig{}, env, resolveAIConfig(models.AIConfig{}, env))
	if src["baseUrl"] != "env" || src["model"] != "env" {
		t.Errorf("sources = %v, want baseUrl env and model env", src)
	}

	rec = models.AIConfig{BaseURL: "https://x.example/v1", APIKey: "x", APIKeyBaseURL: "https://x.example/v1",
		Persona: "p", ContactInfo: "c"}
	src = aiConfigSource(rec, aiEnv{}, resolveAIConfig(rec, aiEnv{}))
	if src["baseUrl"] != "db" || src["apiKey"] != "db" || src["persona"] != "db" || src["contactInfo"] != "db" {
		t.Errorf("sources = %v, want every stored field as db", src)
	}
}

func TestAIEnvFromOSReadsTheAIVariables(t *testing.T) {
	t.Setenv("AI_BASE_URL", "https://b.example/v1")
	t.Setenv("AI_MODEL", "m")
	t.Setenv("AI_API_KEY", "k")
	if got := aiEnvFromOS(); got != (aiEnv{BaseURL: "https://b.example/v1", Model: "m", APIKey: "k"}) {
		t.Fatalf("aiEnvFromOS = %+v", got)
	}
}

func TestNormalizeAIBaseURL(t *testing.T) {
	if got := normalizeAIBaseURL("  https://api.openai.com/v1// "); got != "https://api.openai.com/v1" {
		t.Fatalf("normalize = %q", got)
	}
}

func TestValidateAIBaseURL(t *testing.T) {
	ok := map[string]string{
		"https://openrouter.ai/api/v1": "https://openrouter.ai/api/v1",
		"https://api.openai.com/v1/":   "https://api.openai.com/v1",
		"http://localhost:11434/v1":    "http://localhost:11434/v1",
		"http://127.0.0.1:1234/v1":     "http://127.0.0.1:1234/v1",
		"http://192.168.1.10:8000/v1":  "http://192.168.1.10:8000/v1",
		"http://ollama:11434/v1":       "http://ollama:11434/v1",
	}
	for in, want := range ok {
		got, msg := validateAIBaseURL(in)
		if msg != "" || got != want {
			t.Errorf("%q: got (%q, %q), want (%q, \"\")", in, got, msg, want)
		}
	}
	bad := []string{
		"ftp://x.example/v1",
		"http://example.com/v1",
		"https://user:pw@host.example/v1",
		"https://host.example/v1?x=1",
		"https://host.example/v1#frag",
		"https:///v1",
		"not a url",
		"http://[::1",
		"https://a.example/" + strings.Repeat("x", 260),
	}
	for _, in := range bad {
		if _, msg := validateAIBaseURL(in); msg != aiBaseURLInvalidMsg {
			t.Errorf("%q: msg = %q, want the invalid-URL copy", in, msg)
		}
	}
	if aiBaseURLInvalidMsg != "Alamat API belum sesuai. Gunakan alamat yang diawali https://. Awalan http:// hanya untuk alamat lokal." {
		t.Errorf("invalid-URL copy changed: %q", aiBaseURLInvalidMsg)
	}
}

func putAIConfig(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := gin.New()
	r.PUT("/config", UpdateAIConfig)
	req := httptest.NewRequest(http.MethodPut, "/config", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// Switching the assistant on with no key would answer every customer with the
// defer-to-human fallback, which is indistinguishable from the bot being
// broken. Refuse instead of shipping that experience.
func TestEnablingWithoutAKeyIsRefused(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAIDB(t)
	clearAIEnv(t)

	w := putAIConfig(t, `{"chatEnabled":true}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (%s)", w.Code, w.Body.String())
	}
	if AIChatEnabled() {
		t.Fatal("assistant was enabled despite having no model behind it")
	}
}

func TestEnablingWithAKeySucceeds(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAIDB(t)
	clearAIEnv(t)

	if w := putAIConfig(t, `{"chatEnabled":true,"apiKey":"abc123"}`); w.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", w.Code, w.Body.String())
	}
	if !AIChatEnabled() {
		t.Fatal("assistant not enabled after a key was supplied")
	}
}

// The form is never sent the current key, so an empty box must mean "leave it
// alone". Treating it as "clear it" would delete the key every time somebody
// edited the persona.
func TestBlankAPIKeyLeavesTheStoredKeyAlone(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAIDB(t)
	clearAIEnv(t)

	putAIConfig(t, `{"apiKey":"secret-key"}`)
	putAIConfig(t, `{"persona":"Anda adalah Yani yang sangat ramah.","apiKey":""}`)

	var rec models.AIConfig
	database.DB.First(&rec, models.AIConfigRowID)
	if rec.APIKey != "secret-key" {
		t.Fatalf("key = %q, want it untouched by a blank submission", rec.APIKey)
	}
	if !strings.Contains(rec.Persona, "sangat ramah") {
		t.Fatalf("persona was not saved: %q", rec.Persona)
	}
}

// The key must not be able to leave the building, whichever handler marshals
// the struct — and neither may the address it is bound to.
func TestAPIKeyIsNeverSerialized(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAIDB(t)
	clearAIEnv(t)
	putAIConfig(t, `{"apiKey":"super-secret-value"}`)

	r := gin.New()
	r.GET("/config", GetAIConfig)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/config", nil))

	body := w.Body.String()
	if strings.Contains(body, "super-secret-value") {
		t.Fatal("the API key was returned to the client")
	}
	if strings.Contains(body, "api_key_base_url") || strings.Contains(body, "apiKeyBaseUrl") || strings.Contains(body, "APIKeyBaseURL") {
		t.Fatalf("the key's binding was returned to the client: %s", body)
	}
	if !strings.Contains(body, `"apiKeySet":true`) {
		t.Fatalf("apiKeySet not reported: %s", body)
	}
}

func TestPersonaLengthIsBounded(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAIDB(t)
	long := strings.Repeat("a", personaLimit+1)
	if w := putAIConfig(t, `{"persona":"`+long+`"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for an over-long persona", w.Code)
	}
}

// The shipped persona must survive its own validation, and must actually name
// the assistant the welcome template introduces.
func TestDefaultPersonaIsUsable(t *testing.T) {
	if len([]rune(DefaultAIPersona)) > personaLimit {
		t.Error("the shipped persona is longer than a manager is allowed to save")
	}
	if !strings.Contains(DefaultAIPersona, "Yani") {
		t.Error("the shipped persona does not name Yani, who the welcome message introduces")
	}
}

// AIChatEnabled gates the webhook. With no row at all it must read false, or a
// fresh install would put a model in front of customers uninvited.
func TestAIChatDisabledWithNoRow(t *testing.T) {
	setupAIDB(t)
	if AIChatEnabled() {
		t.Fatal("auto-reply is on with nothing configured")
	}
}

// ==================== base URL and key binding ====================

var aiManager = asUser{ID: 1, Role: "manager"}

func aiGet(t *testing.T) (int, map[string]any) {
	t.Helper()
	w := callHandler(t, GetAIConfig, http.MethodGet, "/ai", "/ai", "", aiManager)
	return w.Code, decodeJSON(t, w)
}

func aiPut(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	w := callHandler(t, UpdateAIConfig, http.MethodPut, "/ai", "/ai", body, aiManager)
	return w.Code, decodeJSON(t, w)
}

func aiRow(t *testing.T) models.AIConfig {
	t.Helper()
	var rec models.AIConfig
	database.DB.First(&rec, models.AIConfigRowID)
	return rec
}

func TestGetAIConfigReportsBaseURLAndDefaults(t *testing.T) {
	newTestDB(t)
	clearAIEnv(t)
	code, got := aiGet(t)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, got)
	}
	data := got["data"].(map[string]any)
	src := data["source"].(map[string]any)
	if data["baseUrl"] != DefaultAIBaseURL || data["defaultBaseUrl"] != DefaultAIBaseURL ||
		data["defaultModel"] != DefaultAIModel || data["model"] != DefaultAIModel ||
		src["baseUrl"] != "default" || src["apiKey"] != "unset" || data["apiKeySet"] != false {
		t.Fatalf("view = %v", data)
	}
}

func TestUpdateAIConfigNewBaseURLNeedsAKey(t *testing.T) {
	db := newTestDB(t)
	clearAIEnv(t)
	db.Create(&models.AIConfig{ID: models.AIConfigRowID, APIKey: "k", APIKeyBaseURL: DefaultAIBaseURL})

	code, got := aiPut(t, `{"baseUrl":"https://api.groq.com/openai/v1"}`)
	if code != http.StatusBadRequest || got["error"] != "Alamat API berubah. Masukkan kunci API untuk alamat yang baru." {
		t.Fatalf("no key for the new address: got %d %v", code, got)
	}
	if rec := aiRow(t); rec.BaseURL != "" || rec.APIKey != "k" || rec.APIKeyBaseURL != DefaultAIBaseURL {
		t.Fatalf("a refused save changed the row: %+v", rec)
	}

	code, got = aiPut(t, `{"baseUrl":"https://api.groq.com/openai/v1","apiKey":"g"}`)
	if code != http.StatusOK {
		t.Fatalf("with a key: got %d %v", code, got)
	}
	rec := aiRow(t)
	if rec.BaseURL != "https://api.groq.com/openai/v1" || rec.APIKey != "g" || rec.APIKeyBaseURL != "https://api.groq.com/openai/v1" {
		t.Fatalf("stored = %+v", rec)
	}
	if data := got["data"].(map[string]any); data["apiKeySet"] != true || data["baseUrl"] != "https://api.groq.com/openai/v1" {
		t.Fatalf("view = %v", data)
	}
}

// An env-key setup must survive somebody saving the screen, even with the
// default address typed into the box.
func TestUpdateAIConfigKeepsEnvKeyWorking(t *testing.T) {
	db := newTestDB(t)
	clearAIEnv(t)
	t.Setenv("AI_API_KEY", "envk")

	code, got := aiPut(t, `{"baseUrl":"https://openrouter.ai/api/v1/","persona":"Halo"}`)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, got)
	}
	if rec := aiRow(t); rec.BaseURL != "" {
		t.Fatalf("the default address was pinned: %q", rec.BaseURL)
	}
	data := got["data"].(map[string]any)
	if data["source"].(map[string]any)["apiKey"] != "env" || data["apiKeySet"] != true {
		t.Fatalf("view = %v", data)
	}

	db.Model(&models.AIConfig{}).Where("id = ?", models.AIConfigRowID).
		Updates(map[string]any{"base_url": "https://x.example/v1", "api_key": "x", "api_key_base_url": "https://x.example/v1"})
	code, got = aiPut(t, `{"baseUrl":""}`)
	if code != http.StatusOK {
		t.Fatalf("clearing the address: got %d %v", code, got)
	}
	data = got["data"].(map[string]any)
	if data["source"].(map[string]any)["apiKey"] != "env" || data["baseUrl"] != DefaultAIBaseURL {
		t.Fatalf("view after clearing = %v", data)
	}
	if rec := aiRow(t); rec.BaseURL != "" {
		t.Fatalf("stored address not cleared: %q", rec.BaseURL)
	}
}

func TestUpdateAIConfigRejectsBadBaseURL(t *testing.T) {
	newTestDB(t)
	clearAIEnv(t)
	code, got := aiPut(t, `{"baseUrl":"http://example.com/v1"}`)
	if code != http.StatusBadRequest || got["error"] != "Alamat API belum sesuai. Gunakan alamat yang diawali https://. Awalan http:// hanya untuk alamat lokal." {
		t.Fatalf("got %d %v", code, got)
	}
}

func TestUpdateAIConfigModelLimit(t *testing.T) {
	newTestDB(t)
	clearAIEnv(t)
	code, got := aiPut(t, `{"model":"`+strings.Repeat("m", 129)+`"}`)
	if code != http.StatusBadRequest || got["error"] != "Nama model terlalu panjang. Periksa lagi nama modelnya." {
		t.Fatalf("129 characters: got %d %v", code, got)
	}
	code, got = aiPut(t, `{"model":"`+strings.Repeat("m", 128)+`"}`)
	if code != http.StatusOK {
		t.Fatalf("128 characters: got %d %v", code, got)
	}
	if aiModelNameLimit != 128 {
		t.Fatalf("aiModelNameLimit = %d", aiModelNameLimit)
	}
}

func TestSavingAKeyBindsItToTheCurrentBaseURL(t *testing.T) {
	newTestDB(t)
	clearAIEnv(t)
	if code, got := aiPut(t, `{"apiKey":"k"}`); code != http.StatusOK {
		t.Fatalf("got %d %v", code, got)
	}
	if rec := aiRow(t); rec.APIKey != "k" || rec.APIKeyBaseURL != DefaultAIBaseURL {
		t.Fatalf("stored = %+v", rec)
	}
}

// contact_info and api_key are varchar(255). Longer values used to reach
// Postgres and fail as a bare 500; they are refused with the field named.
func TestUpdateAIConfigShortFieldLimits(t *testing.T) {
	newTestDB(t)
	clearAIEnv(t)
	code, got := aiPut(t, `{"contactInfo":"`+strings.Repeat("0", 256)+`"}`)
	if code != http.StatusBadRequest || got["error"] != "Nomor kantor paling banyak 255 karakter." {
		t.Fatalf("256-character contact: got %d %v", code, got)
	}
	code, got = aiPut(t, `{"apiKey":"`+strings.Repeat("k", 256)+`"}`)
	if code != http.StatusBadRequest || got["error"] != "Kunci API paling banyak 255 karakter. Periksa lagi kunci yang Anda tempel." {
		t.Fatalf("256-character key: got %d %v", code, got)
	}
	if code, got := aiPut(t, `{"contactInfo":"`+strings.Repeat("0", 255)+`","apiKey":"`+strings.Repeat("k", 255)+`"}`); code != http.StatusOK {
		t.Fatalf("255 characters each: got %d %v", code, got)
	}
}
