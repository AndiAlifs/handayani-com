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

// With nothing configured anywhere, the assistant must still have a usable
// persona, a contact number and a model name — the service falls back to a
// deterministic reply, and that reply has to name somebody to call.
func TestResolveAIConfigFallsBackToShippedDefaults(t *testing.T) {
	got := resolveAIConfig(models.AIConfig{}, "", "")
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

func TestResolveAIConfigPrefersStoredOverEnv(t *testing.T) {
	rec := models.AIConfig{
		Model:       "gemini-2.5-pro",
		APIKey:      "stored-key",
		Persona:     "Anda adalah Budi.",
		ContactInfo: "0800-0000",
	}
	got := resolveAIConfig(rec, "gemini-1.5-flash", "env-key")
	if got.Model != "gemini-2.5-pro" || got.APIKey != "stored-key" {
		t.Fatalf("stored values did not win: %+v", got)
	}
	if got.Persona != "Anda adalah Budi." || got.ContactInfo != "0800-0000" {
		t.Fatalf("stored copy did not win: %+v", got)
	}
}

// A blank stored field must REVERT to the environment, not blank out the live
// value — that is what makes clearing a box a safe way to undo an override.
func TestResolveAIConfigBlankStoredFieldRevertsToEnv(t *testing.T) {
	got := resolveAIConfig(models.AIConfig{Model: "   "}, "gemini-1.5-flash", "env-key")
	if got.Model != "gemini-1.5-flash" {
		t.Errorf("model = %q, want the environment value", got.Model)
	}
	if got.APIKey != "env-key" {
		t.Errorf("key = %q, want the environment value", got.APIKey)
	}
}

func TestAIConfigSourceReportsWhereValuesCameFrom(t *testing.T) {
	src := aiConfigSource(models.AIConfig{Model: "x"}, "gemini-1.5-flash", "env-key")
	if src["model"] != "db" {
		t.Errorf("model source = %q, want db", src["model"])
	}
	if src["apiKey"] != "env" {
		t.Errorf("apiKey source = %q, want env", src["apiKey"])
	}
	if src["persona"] != "default" {
		t.Errorf("persona source = %q, want default", src["persona"])
	}

	// No key anywhere must read as unset rather than as a default: there is no
	// sensible default for a credential, and "default" would imply one exists.
	src = aiConfigSource(models.AIConfig{}, "", "")
	if src["apiKey"] != "unset" {
		t.Errorf("apiKey source = %q, want unset", src["apiKey"])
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
	t.Setenv("GEMINI_API_KEY", "")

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
	t.Setenv("GEMINI_API_KEY", "")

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
	t.Setenv("GEMINI_API_KEY", "")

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
// the struct.
func TestAPIKeyIsNeverSerialized(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAIDB(t)
	t.Setenv("GEMINI_API_KEY", "")
	putAIConfig(t, `{"apiKey":"super-secret-value"}`)

	r := gin.New()
	r.GET("/config", GetAIConfig)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/config", nil))

	if strings.Contains(w.Body.String(), "super-secret-value") {
		t.Fatal("the API key was returned to the client")
	}
	if !strings.Contains(w.Body.String(), `"apiKeySet":true`) {
		t.Fatalf("apiKeySet not reported: %s", w.Body.String())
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
