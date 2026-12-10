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
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Shipped defaults. The persona is deliberately the same voice as the welcome
// template's "Saya Yani, asisten AI dari YPA Handayani" — a student who gets a
// welcome from Yani and a reply from someone else has met two assistants.
const (
	DefaultAIPersona = `Anda adalah Yani, asisten AI dari YPA Handayani Kendari.

Gaya bicara:
- Ramah, sopan, dan ringkas. Gunakan Bahasa Indonesia.
- Sapa penanya dengan "Kak" jika namanya tidak diketahui. Gunakan "Anda", bukan "kamu".
- Tulis kalimat pendek dan aktif. Jangan mendesak penanya.
- Pakai paling banyak satu tanda seru. Emoji boleh sesekali, jangan berlebihan.

Anda membantu calon murid dan murid aktif soal kursus, harga, jadwal,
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

// loadAIConfigRow reads the stored row, or a zero value when none exists or
// the read fails. Only for a reply's contact line, where the default is a
// fine stand-in; the settings screen uses readAIConfigRow.
func loadAIConfigRow() models.AIConfig {
	rec, _ := readAIConfigRow()
	return rec
}

// readAIConfigRow tells a failed read apart from no row. Taken for "no row",
// a failed read put the defaults on the screen and, through the on/off
// switch's one-field save, wrote an empty row over the stored API key,
// persona, contact, model and address.
func readAIConfigRow() (models.AIConfig, error) {
	var rec models.AIConfig
	err := database.DB.First(&rec, models.AIConfigRowID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.AIConfig{}, nil
	}
	if err != nil {
		return models.AIConfig{}, err
	}
	return rec, nil
}

// aiConfigReadFailedText answers a failed read of the stored settings.
const aiConfigReadFailedText = "Pengaturan asisten AI belum bisa dimuat. Coba muat ulang halaman."

// The provider used when neither the settings screen nor the environment
// names one. The Python service ships the same two values; any
// OpenAI-compatible /chat/completions endpoint works.
const (
	DefaultAIBaseURL = "https://openrouter.ai/api/v1"
	DefaultAIModel   = "openai/gpt-4o-mini"
)

// aiEnv is the deployment's configuration: AI_BASE_URL, AI_MODEL, AI_API_KEY.
type aiEnv struct{ BaseURL, Model, APIKey string }

func aiEnvFromOS() aiEnv {
	return aiEnv{
		BaseURL: os.Getenv("AI_BASE_URL"),
		Model:   os.Getenv("AI_MODEL"),
		APIKey:  os.Getenv("AI_API_KEY"),
	}
}

// normalizeAIBaseURL makes "https://x/v1/ " and "https://x/v1" the same
// address, which matters because the key is bound to the exact string.
func normalizeAIBaseURL(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}

// resolvedAIConfig is the effective configuration: stored where set, else the
// environment, else the shipped default.
type resolvedAIConfig struct {
	BaseURL     string
	Model       string
	APIKey      string
	KeySource   string // "db" | "env" | "unset"
	Persona     string
	ContactInfo string
}

// resolveAIConfig applies the precedence rule. Pure, so the rule is testable
// without a database — the same reason mergeWAConfig is pure.
//
// The key is bound to its address: a stored key is used only with the base
// URL it was saved for, and the environment key only with the environment
// (or default) base URL. A URL typed on the screen therefore never receives
// the deployment's secret, and a key saved for one host never reaches another.
// backend/app/ai_config.py implements the same rule; keep them identical.
func resolveAIConfig(rec models.AIConfig, env aiEnv) resolvedAIConfig {
	envBase := normalizeAIBaseURL(env.BaseURL)
	if envBase == "" {
		envBase = DefaultAIBaseURL
	}
	envModel := strings.TrimSpace(env.Model)
	if envModel == "" {
		envModel = DefaultAIModel
	}
	envKey := strings.TrimSpace(env.APIKey)

	out := resolvedAIConfig{
		BaseURL:     envBase,
		Model:       envModel,
		KeySource:   "unset",
		Persona:     DefaultAIPersona,
		ContactInfo: DefaultAIContactInfo,
	}
	storedBase := normalizeAIBaseURL(rec.BaseURL)
	if storedBase != "" {
		out.BaseURL = storedBase
	}
	if v := strings.TrimSpace(rec.Model); v != "" {
		out.Model = v
	}
	switch key := strings.TrimSpace(rec.APIKey); {
	case key != "" && normalizeAIBaseURL(rec.APIKeyBaseURL) == out.BaseURL:
		out.APIKey, out.KeySource = key, "db"
	case storedBase == "" && envKey != "":
		out.APIKey, out.KeySource = envKey, "env"
	}
	if v := strings.TrimSpace(rec.Persona); v != "" {
		out.Persona = v
	}
	if v := strings.TrimSpace(rec.ContactInfo); v != "" {
		out.ContactInfo = v
	}
	return out
}

// aiBaseURLInvalidMsg is the 400 for an address validateAIBaseURL refuses.
const aiBaseURLInvalidMsg = "Alamat API belum sesuai. Gunakan alamat yang diawali https://. Awalan http:// hanya untuk alamat lokal."

// aiBaseURLLimit mirrors the size:255 on AIConfig.BaseURL.
const aiBaseURLLimit = 255

// validateAIBaseURL checks an address typed on the settings screen and returns
// it normalised, or the error copy. https is required; plain http only for a
// self-hosted model on this machine or network (localhost, a loopback or
// private IP, or a single-label name such as the compose service "ollama"),
// because the key travels in the Authorization header.
func validateAIBaseURL(raw string) (string, string) {
	s := normalizeAIBaseURL(raw)
	if s == "" || len(s) > aiBaseURLLimit {
		return "", aiBaseURLInvalidMsg
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Hostname() == "" {
		return "", aiBaseURLInvalidMsg
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLocalAIHost(u.Hostname()) {
			return "", aiBaseURLInvalidMsg
		}
	default:
		return "", aiBaseURLInvalidMsg
	}
	return s, ""
}

// isLocalAIHost reports whether plain http is acceptable for host.
func isLocalAIHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return !strings.Contains(host, ".")
}

// aiConfigView is what the settings screen renders. The key appears only as a
// boolean; source says whether each live value came from the database, the
// environment or the shipped default, which "stored wins" otherwise makes
// impossible to tell.
type aiConfigView struct {
	ChatEnabled bool   `json:"chatEnabled"`
	BaseURL     string `json:"baseUrl"`
	Model       string `json:"model"`
	Persona     string `json:"persona"`
	ContactInfo string `json:"contactInfo"`
	// APIKeySet means a key usable with THIS base URL exists — a key saved
	// for another address does not count.
	APIKeySet bool `json:"apiKeySet"`
	// Ready is the honest answer to "will it actually reply?" — the switch
	// alone is not enough, because with no key the service falls back to a
	// deterministic defer-to-human message.
	Ready          bool              `json:"ready"`
	DefaultBaseURL string            `json:"defaultBaseUrl"`
	DefaultModel   string            `json:"defaultModel"`
	DefaultPersona string            `json:"defaultPersona"`
	DefaultContact string            `json:"defaultContactInfo"`
	Source         map[string]string `json:"source"`
}

func aiConfigSource(rec models.AIConfig, env aiEnv, eff resolvedAIConfig) map[string]string {
	pick := func(stored, env string) string {
		switch {
		case stored != "":
			return "db"
		case env != "":
			return "env"
		}
		return "default"
	}
	return map[string]string{
		"baseUrl":     pick(normalizeAIBaseURL(rec.BaseURL), normalizeAIBaseURL(env.BaseURL)),
		"model":       pick(strings.TrimSpace(rec.Model), strings.TrimSpace(env.Model)),
		"apiKey":      eff.KeySource,
		"persona":     pick(strings.TrimSpace(rec.Persona), ""),
		"contactInfo": pick(strings.TrimSpace(rec.ContactInfo), ""),
	}
}

// GetAIConfig reports the effective configuration.
func GetAIConfig(c *gin.Context) {
	rec, err := readAIConfigRow()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": aiConfigReadFailedText})
		return
	}
	env := aiEnvFromOS()
	eff := resolveAIConfig(rec, env)

	c.JSON(http.StatusOK, gin.H{"data": aiConfigView{
		ChatEnabled:    rec.ChatEnabled,
		BaseURL:        eff.BaseURL,
		Model:          eff.Model,
		Persona:        eff.Persona,
		ContactInfo:    eff.ContactInfo,
		APIKeySet:      eff.APIKey != "",
		Ready:          rec.ChatEnabled && eff.APIKey != "",
		DefaultBaseURL: DefaultAIBaseURL,
		DefaultModel:   DefaultAIModel,
		DefaultPersona: DefaultAIPersona,
		DefaultContact: DefaultAIContactInfo,
		Source:         aiConfigSource(rec, env, eff),
	}})
}

type aiConfigInput struct {
	ChatEnabled *bool   `json:"chatEnabled"`
	Model       *string `json:"model"`
	Persona     *string `json:"persona"`
	ContactInfo *string `json:"contactInfo"`
	// BaseURL: absent/null leaves it unchanged, "" clears the stored address
	// (back to the environment or default), anything else is validated.
	BaseURL *string `json:"baseUrl"`
	// APIKey blank means "leave unchanged" — the form never receives the
	// current key, so treating an empty box as "clear it" would delete the key
	// every time somebody edited the persona. Use the reset endpoint to clear.
	APIKey *string `json:"apiKey"`
}

// aiModelNameLimit mirrors the size:128 on AIConfig.Model. OpenRouter-style
// names ("vendor/model:variant") run longer than the old Gemini ones.
const aiModelNameLimit = 128

// personaLimit keeps the editable block from crowding out the knowledge base in
// the prompt. Generous — the shipped persona is around 500 characters.
const personaLimit = 4000

// aiShortFieldLimit is the size of the contact_info and api_key columns.
const aiShortFieldLimit = 255

// UpdateAIConfig saves the settings.
func UpdateAIConfig(c *gin.Context) {
	var in aiConfigInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": requestUnreadableText})
		return
	}

	env := aiEnvFromOS()
	rec, err := readAIConfigRow()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": aiConfigReadFailedText})
		return
	}
	rec.ID = models.AIConfigRowID
	before := resolveAIConfig(rec, env)

	if in.ChatEnabled != nil {
		rec.ChatEnabled = *in.ChatEnabled
	}
	if in.Model != nil {
		v := strings.TrimSpace(*in.Model)
		if len(v) > aiModelNameLimit {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Nama model terlalu panjang. Periksa lagi nama modelnya."})
			return
		}
		rec.Model = v
	}
	if in.Persona != nil {
		v := strings.TrimSpace(*in.Persona)
		if len([]rune(v)) > personaLimit {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Persona dan gaya bicara paling banyak 4.000 karakter. Persingkat teksnya, lalu simpan lagi."})
			return
		}
		// A blank save restores the shipped persona rather than sending the
		// model an empty instruction block.
		rec.Persona = v
	}
	if in.ContactInfo != nil {
		v := strings.TrimSpace(*in.ContactInfo)
		// The column is varchar(255): longer used to fail on Postgres as a
		// bare "Gagal menyimpan" with no hint which field was at fault.
		if len([]rune(v)) > aiShortFieldLimit {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Nomor kantor paling banyak 255 karakter."})
			return
		}
		rec.ContactInfo = v
	}
	if in.BaseURL != nil {
		if strings.TrimSpace(*in.BaseURL) == "" {
			rec.BaseURL = ""
		} else {
			v, msg := validateAIBaseURL(*in.BaseURL)
			if msg != "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": msg})
				return
			}
			// Saving the screen with the live address in the box must not pin
			// it: an env-key setup would stop working, because the env key is
			// never sent to a stored address.
			if !(rec.BaseURL == "" && v == before.BaseURL) {
				rec.BaseURL = v
			}
		}
	}

	after := resolveAIConfig(rec, env)
	if in.APIKey != nil && len([]rune(strings.TrimSpace(*in.APIKey))) > aiShortFieldLimit {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kunci API paling banyak 255 karakter. Periksa lagi kunci yang Anda tempel."})
		return
	}
	if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
		rec.APIKey = strings.TrimSpace(*in.APIKey)
		rec.APIKeyBaseURL = after.BaseURL
	} else if after.BaseURL != before.BaseURL && after.APIKey == "" {
		// The old key stays with the old address; without a new one the
		// assistant would silently go dark.
		c.JSON(http.StatusBadRequest, gin.H{"error": "Alamat API berubah. Masukkan kunci API untuk alamat yang baru."})
		return
	}

	// Refuse to switch the assistant on with no model behind it: it would
	// answer every customer with the defer-to-human fallback, which looks
	// exactly like the bot being broken.
	if rec.ChatEnabled {
		if eff := resolveAIConfig(rec, env); eff.APIKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Masukkan kunci API dulu. Tanpa kunci API, asisten hanya bisa membalas dengan pesan bawaan.",
			})
			return
		}
	}

	if err := database.DB.Save(&rec).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Pengaturan asisten belum tersimpan. Coba lagi."})
		return
	}
	GetAIConfig(c)
}

// ResetAIConfig clears the stored row, reverting to the environment and the
// shipped persona. This is also how the API key is cleared.
func ResetAIConfig(c *gin.Context) {
	if err := database.DB.Delete(&models.AIConfig{}, models.AIConfigRowID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Pengaturan bawaan belum bisa dipulihkan. Coba lagi."})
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

	reply, err := callChatbotAI(c.Request.Context(), msg, "")
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"error": "Layanan AI belum bisa dihubungi. Coba lagi sebentar lagi. Detail: " + truncateErrorDetail(err.Error()),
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
