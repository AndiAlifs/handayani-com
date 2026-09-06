package handlers

// Manager-only settings for the WhatsApp AI assistant, mounted under
// /api/admin/ai/config.
//
// Follows the WAHA connection settings exactly: resolution is "stored
// override, else environment", the key never travels back to the browser, and
// a blank field on PUT means "leave unchanged" so saving the form cannot wipe a
// secret the form was never shown.
//
// The row is read by the FastAPI service too — it does the actual model call —
// so this file only stores and reports. The one thing it reads back for itself
// is ChatEnabled, which gates the webhook's auto-reply.

import (
	"net/http"
	"os"
	"strings"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

// Shipped defaults. The persona is deliberately the same voice as the welcome
// template's "Saya Yani, asisten AI dari YPA Handayani" — a student who gets a
// welcome from Yani and a reply from someone else has met two assistants.
const (
	DefaultAIPersona = `Anda adalah Yani, asisten AI dari YPA Handayani Kendari.

Gaya bicara:
- Ramah, sopan, dan ringkas. Gunakan Bahasa Indonesia.
- Sapa penanya dengan "Kak" jika namanya tidak diketahui.
- Boleh memakai emoji sesekali, jangan berlebihan.

Anda membantu calon siswa dan siswa aktif soal kursus, harga, jadwal,
instruktur, dan mekanisme pembuatan SIM. Untuk hal di luar itu — keluhan,
permintaan khusus, atau urusan pembayaran — arahkan ke tim kantor.`

	DefaultAIContactInfo = "082191927620 atau 082193234971"
)

// AIChatEnabled reports whether inbound messages should be auto-answered.
//
// Read per webhook rather than cached: turning the assistant off is something a
// manager does when it has said something wrong, and that must not wait for a
// restart.
func AIChatEnabled() bool {
	var rec models.AIConfig
	if err := database.DB.Select("chat_enabled").First(&rec, models.AIConfigRowID).Error; err != nil {
		return false
	}
	return rec.ChatEnabled
}

// loadAIConfigRow reads the stored row, or a zero value when none exists.
func loadAIConfigRow() models.AIConfig {
	var rec models.AIConfig
	database.DB.First(&rec, models.AIConfigRowID)
	return rec
}

// resolvedAIConfig is the effective configuration: stored where set, else the
// environment, else the shipped default.
type resolvedAIConfig struct {
	Model       string
	APIKey      string
	Persona     string
	ContactInfo string
}

// resolveAIConfig applies the precedence rule. Pure, so the rule is testable
// without a database — the same reason mergeWAConfig is pure.
func resolveAIConfig(rec models.AIConfig, envModel, envKey string) resolvedAIConfig {
	out := resolvedAIConfig{
		Model:       strings.TrimSpace(envModel),
		APIKey:      strings.TrimSpace(envKey),
		Persona:     DefaultAIPersona,
		ContactInfo: DefaultAIContactInfo,
	}
	if v := strings.TrimSpace(rec.Model); v != "" {
		out.Model = v
	}
	if v := strings.TrimSpace(rec.APIKey); v != "" {
		out.APIKey = v
	}
	if v := strings.TrimSpace(rec.Persona); v != "" {
		out.Persona = v
	}
	if v := strings.TrimSpace(rec.ContactInfo); v != "" {
		out.ContactInfo = v
	}
	if out.Model == "" {
		// Matches the Python default, so "which model?" has one answer even
		// with nothing configured anywhere.
		out.Model = "gemini-2.5-flash"
	}
	return out
}

// aiConfigView is what the settings screen renders. The key appears only as a
// boolean; source says whether each live value came from the database, the
// environment or the shipped default, which "stored wins" otherwise makes
// impossible to tell.
type aiConfigView struct {
	ChatEnabled bool   `json:"chatEnabled"`
	Model       string `json:"model"`
	Persona     string `json:"persona"`
	ContactInfo string `json:"contactInfo"`
	APIKeySet   bool   `json:"apiKeySet"`
	// Ready is the honest answer to "will it actually reply?" — the switch
	// alone is not enough, because with no key the service falls back to a
	// deterministic defer-to-human message.
	Ready          bool              `json:"ready"`
	DefaultPersona string            `json:"defaultPersona"`
	DefaultContact string            `json:"defaultContactInfo"`
	Source         map[string]string `json:"source"`
}

func aiConfigSource(rec models.AIConfig, envModel, envKey string) map[string]string {
	pick := func(stored, env string, hasDefault bool) string {
		switch {
		case strings.TrimSpace(stored) != "":
			return "db"
		case strings.TrimSpace(env) != "":
			return "env"
		case hasDefault:
			return "default"
		}
		return "unset"
	}
	return map[string]string{
		"model":       pick(rec.Model, envModel, true),
		"apiKey":      pick(rec.APIKey, envKey, false),
		"persona":     pick(rec.Persona, "", true),
		"contactInfo": pick(rec.ContactInfo, "", true),
	}
}

// GetAIConfig reports the effective configuration.
func GetAIConfig(c *gin.Context) {
	rec := loadAIConfigRow()
	envModel, envKey := os.Getenv("GEMINI_MODEL"), os.Getenv("GEMINI_API_KEY")
	eff := resolveAIConfig(rec, envModel, envKey)

	c.JSON(http.StatusOK, gin.H{"data": aiConfigView{
		ChatEnabled:    rec.ChatEnabled,
		Model:          eff.Model,
		Persona:        eff.Persona,
		ContactInfo:    eff.ContactInfo,
		APIKeySet:      eff.APIKey != "",
		Ready:          rec.ChatEnabled && eff.APIKey != "",
		DefaultPersona: DefaultAIPersona,
		DefaultContact: DefaultAIContactInfo,
		Source:         aiConfigSource(rec, envModel, envKey),
	}})
}

type aiConfigInput struct {
	ChatEnabled *bool   `json:"chatEnabled"`
	Model       *string `json:"model"`
	Persona     *string `json:"persona"`
	ContactInfo *string `json:"contactInfo"`
	// APIKey blank means "leave unchanged" — the form never receives the
	// current key, so treating an empty box as "clear it" would delete the key
	// every time somebody edited the persona. Use the reset endpoint to clear.
	APIKey *string `json:"apiKey"`
}

// aiModelNameLimit mirrors the size:64 on AIConfig.Model.
const aiModelNameLimit = 64

// personaLimit keeps the editable block from crowding out the knowledge base in
// the prompt. Generous — the shipped persona is around 500 characters.
const personaLimit = 4000

// UpdateAIConfig saves the settings.
func UpdateAIConfig(c *gin.Context) {
	var in aiConfigInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Isian tidak valid"})
		return
	}

	rec := loadAIConfigRow()
	rec.ID = models.AIConfigRowID

	if in.ChatEnabled != nil {
		rec.ChatEnabled = *in.ChatEnabled
	}
	if in.Model != nil {
		v := strings.TrimSpace(*in.Model)
		if len(v) > aiModelNameLimit {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Nama model terlalu panjang."})
			return
		}
		rec.Model = v
	}
	if in.Persona != nil {
		v := strings.TrimSpace(*in.Persona)
		if len([]rune(v)) > personaLimit {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Persona terlalu panjang (maksimal 4000 karakter)."})
			return
		}
		// A blank save restores the shipped persona rather than sending the
		// model an empty instruction block.
		rec.Persona = v
	}
	if in.ContactInfo != nil {
		rec.ContactInfo = strings.TrimSpace(*in.ContactInfo)
	}
	if in.APIKey != nil {
		if v := strings.TrimSpace(*in.APIKey); v != "" {
			rec.APIKey = v
		}
	}

	// Refuse to switch the assistant on with no model behind it: it would
	// answer every customer with the defer-to-human fallback, which looks
	// exactly like the bot being broken.
	if rec.ChatEnabled {
		eff := resolveAIConfig(rec, os.Getenv("GEMINI_MODEL"), os.Getenv("GEMINI_API_KEY"))
		if eff.APIKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Masukkan API key terlebih dahulu — tanpa itu asisten hanya membalas pesan bawaan.",
			})
			return
		}
	}

	if err := database.DB.Save(&rec).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan pengaturan asisten"})
		return
	}
	GetAIConfig(c)
}

// ResetAIConfig clears the stored row, reverting to the environment and the
// shipped persona. This is also how the API key is cleared.
func ResetAIConfig(c *gin.Context) {
	if err := database.DB.Delete(&models.AIConfig{}, models.AIConfigRowID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengembalikan pengaturan"})
		return
	}
	GetAIConfig(c)
}

type aiTestInput struct {
	Message string `json:"message"`
}

// TestAIConfig asks the assistant a question and returns its answer, without
// sending anything on WhatsApp.
//
// The only way to find out whether a key works, a model name is valid and the
// persona reads well is to see a real answer. Doing that by messaging a real
// student to try it out is how you discover the model invents prices.
func TestAIConfig(c *gin.Context) {
	var in aiTestInput
	_ = c.ShouldBindJSON(&in)
	msg := strings.TrimSpace(in.Message)
	if msg == "" {
		msg = "Berapa biaya kursus SIM A dan berapa lama programnya?"
	}

	reply, err := callChatbotAI(msg)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"error": "Layanan AI tidak dapat dihubungi: " + truncateErrorDetail(err.Error()),
		})
		return
	}

	// A reply identical to the fallback means the AI service could not use a
	// model, whatever this gateway thinks is configured — worth saying plainly
	// rather than presenting a canned apology as a working answer.
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"question":  msg,
		"reply":     reply.Reply,
		"citations": reply.Citations,
		"grounded":  len(reply.Citations) > 0,
	}})
}
