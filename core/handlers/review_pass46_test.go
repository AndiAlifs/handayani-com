package handlers

import (
	"net/http"
	"testing"

	"handayani-core/models"

	"gorm.io/gorm"
)

const p46AIConfigTable = "ai_configs"

// A failed read of the Asisten AI settings was taken for "no row". The
// on/off switch saves {chatEnabled} alone, so switching the assistant off —
// what a manager does in a hurry when it has said something wrong — wrote an
// empty row: the stored API key, persona, contact, model and address gone.
func TestPass46FailedReadDoesNotWipeTheAISettings(t *testing.T) {
	db := newTestDB(t)
	t.Setenv("AI_API_KEY", "")
	t.Setenv("AI_BASE_URL", "")
	t.Setenv("AI_MODEL", "")
	stored := models.AIConfig{
		ID: models.AIConfigRowID, ChatEnabled: true, BaseURL: "https://llm.example.com/v1",
		Model: "vendor/model", APIKey: "sk-stored", APIKeyBaseURL: "https://llm.example.com/v1",
		Persona: "Yani yang ramah", ContactInfo: "0812 0000 0000",
	}
	if err := db.Create(&stored).Error; err != nil {
		t.Fatal(err)
	}

	failing := true
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool { return failing && tx.Statement.Table == p46AIConfigTable })

	mgr := asUser{ID: 1, Role: "manager"}
	pplExpect(t, callHandler(t, UpdateAIConfig, http.MethodPut, "/x", "/x", `{"chatEnabled":false}`, mgr),
		http.StatusInternalServerError, aiConfigReadFailedText)
	pplExpect(t, callHandler(t, GetAIConfig, http.MethodGet, "/x", "/x", "", mgr),
		http.StatusInternalServerError, aiConfigReadFailedText)

	failing = false
	var got models.AIConfig
	if err := db.First(&got, models.AIConfigRowID).Error; err != nil {
		t.Fatal(err)
	}
	if got.APIKey != "sk-stored" || got.Persona != "Yani yang ramah" || got.ContactInfo != "0812 0000 0000" ||
		got.Model != "vendor/model" || got.BaseURL != "https://llm.example.com/v1" {
		t.Fatalf("stored settings after a failed read: %+v", got)
	}
}
