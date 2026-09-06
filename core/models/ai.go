package models

import "time"

// AIConfig is the single-row, DB-backed configuration of the AI assistant that
// answers inbound WhatsApp messages.
//
// It exists for the same reason WhatsAppConfig does: the model and the key
// arrive as GEMINI_* environment variables, which means changing either needs a
// redeploy, and the persona lived in a Python string literal where nobody who
// writes the customer copy could reach it. A blank field falls back to the
// environment, so clearing one reverts it rather than breaking it.
//
// Read by BOTH services. Go owns the DDL (it is in AutoMigrate) and the FastAPI
// service reads this row over the shared database, the mirror image of
// knowledge.go where Python owns the tables and Go reads them.
//
// APIKey is json:"-": this struct must not be able to serialize the key, no
// matter which handler ends up marshalling it.
type AIConfig struct {
	ID uint `gorm:"primaryKey" json:"id"`

	// ChatEnabled is the auto-reply switch. Off by default, like every
	// notification kind: installing this must not put a model in front of
	// customers until somebody decides it should be there.
	ChatEnabled bool `json:"chatEnabled"`

	// Model and APIKey override GEMINI_MODEL and GEMINI_API_KEY when set.
	Model  string `gorm:"size:64" json:"model"`
	APIKey string `gorm:"size:255" json:"-"`

	// Persona is the editable part of the prompt — who the assistant is and how
	// it should speak.
	//
	// Deliberately NOT the whole prompt. The grounding rules ("answer only from
	// the knowledge base, never invent a price"), the knowledge base itself and
	// the JSON response contract stay in code, because a manager editing tone
	// must not be able to delete the sentence that stops the model inventing
	// course fees, or the contract the reply is parsed with.
	Persona string `gorm:"type:text" json:"persona"`

	// ContactInfo is the human fallback the assistant hands out when the answer
	// is not in the knowledge base, and the one in the deterministic reply used
	// when no model is configured. Editable because office numbers change and
	// it was hardcoded in two Python string literals.
	ContactInfo string `gorm:"size:255" json:"contactInfo"`

	UpdatedAt time.Time `json:"updatedAt"`
}

// AIConfigRowID is the fixed primary key of the one config row.
const AIConfigRowID = 1
