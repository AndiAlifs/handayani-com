package handlers

// Manager-only WAHA connection settings, mounted under /api/admin/whatsapp/config.
// The gateway resolves its WAHA config as "stored override, else environment", so
// the dashboard can repoint it at a WAHA hosted elsewhere without a redeploy.
//
// Neither secret ever travels back to the browser: GET reports only whether each
// is set, and PUT reads a blank field as "leave unchanged". Clearing a secret is
// therefore done with the reset endpoint, not by submitting an empty box.

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/waha"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// The live client and the config it was built from are swapped together under
// one lock: a settings save can land while a webhook is still in flight.
var (
	waMu     sync.RWMutex
	waCfg    waha.Config
	waClient *waha.Client
)

// WA returns the live WAHA client. Call it per use rather than caching the
// pointer — saving settings replaces it.
func WA() *waha.Client {
	waMu.RLock()
	defer waMu.RUnlock()
	return waClient
}

// WAHMACKey is the webhook signing key from the same resolved config, so
// verifying a webhook costs no database round trip.
func WAHMACKey() string {
	waMu.RLock()
	defer waMu.RUnlock()
	return waCfg.HMACKey
}

// SetWAClient installs a client directly, bypassing resolution. For tests.
func SetWAClient(c *waha.Client) {
	waMu.Lock()
	defer waMu.Unlock()
	waClient = c
}

// ReloadWAConfig re-resolves environment plus stored overrides and swaps the
// live client. Called at boot and after every settings change.
//
// A failed read of the stored row keeps the client that is already live: the
// row being unreadable says nothing about what it holds, and falling back to
// the environment would quietly repoint WhatsApp at another host (or none).
// At boot there is nothing live yet, so the environment is used until the
// next reload.
func ReloadWAConfig() waha.Config {
	rec, err := loadWAConfigRow()
	waMu.Lock()
	defer waMu.Unlock()
	if err != nil {
		log.Printf("[whatsapp] reading the stored WAHA settings failed: %v", err)
		if waClient != nil {
			return waCfg
		}
		rec = models.WhatsAppConfig{}
	}
	cfg := mergeWAConfig(waha.LoadConfig(), rec)
	waCfg = cfg
	waClient = waha.New(cfg)
	return cfg
}

// loadWAConfigRow reads the stored overrides. No row is not an error: it means
// "environment only". Any other error is returned, because a caller that took
// a failed read for an empty row would save over the stored secrets: the form
// sends them blank, meaning "unchanged", and unchanged from empty is empty.
func loadWAConfigRow() (models.WhatsAppConfig, error) {
	var rec models.WhatsAppConfig
	err := database.DB.First(&rec, models.WhatsAppConfigRowID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.WhatsAppConfig{}, nil
	}
	return rec, err
}

const waConfigReadFailedText = "Pengaturan WhatsApp tidak bisa dimuat. Coba lagi sebentar lagi."

// mergeWAConfig lays the non-empty fields of rec over env. Pure, so the
// precedence rule is testable without a database.
func mergeWAConfig(env waha.Config, rec models.WhatsAppConfig) waha.Config {
	if rec.BaseURL != "" {
		env.BaseURL = rec.BaseURL
	}
	if rec.APIKey != "" {
		env.APIKey = rec.APIKey
	}
	if rec.HMACKey != "" {
		env.HMACKey = rec.HMACKey
	}
	if rec.SessionName != "" {
		env.Session = rec.SessionName
	}
	return env
}

// waConfigView is what the settings screen renders. Secrets appear only as
// booleans; source says whether each live value came from the database or the
// environment, which "stored wins" otherwise makes impossible to tell.
type waConfigView struct {
	BaseURL     string            `json:"baseUrl"`
	SessionName string            `json:"sessionName"`
	APIKeySet   bool              `json:"apiKeySet"`
	HMACKeySet  bool              `json:"hmacKeySet"`
	Source      map[string]string `json:"source"`
}

func waConfigSource(rec models.WhatsAppConfig) map[string]string {
	from := func(v string) string {
		if v != "" {
			return "db"
		}
		return "env"
	}
	return map[string]string{
		"baseUrl":     from(rec.BaseURL),
		"apiKey":      from(rec.APIKey),
		"hmacKey":     from(rec.HMACKey),
		"sessionName": from(rec.SessionName),
	}
}

func newWAConfigView(cfg waha.Config, rec models.WhatsAppConfig) waConfigView {
	return waConfigView{
		BaseURL:     cfg.BaseURL,
		SessionName: cfg.Session,
		APIKeySet:   cfg.APIKey != "",
		HMACKeySet:  cfg.HMACKey != "",
		Source:      waConfigSource(rec),
	}
}

type waConfigReq struct {
	BaseURL     string `json:"baseUrl"`
	SessionName string `json:"sessionName"`
	APIKey      string `json:"apiKey"`  // blank = leave unchanged
	HMACKey     string `json:"hmacKey"` // blank = leave unchanged
}

// applyWAConfigReq folds a request onto the stored row, preserving whichever
// secrets the form left blank — the browser never receives them, so it cannot
// echo them back on save.
func applyWAConfigReq(rec models.WhatsAppConfig, req waConfigReq) models.WhatsAppConfig {
	rec.BaseURL = normalizeWABaseURL(req.BaseURL)
	rec.SessionName = strings.TrimSpace(req.SessionName)
	if s := strings.TrimSpace(req.APIKey); s != "" {
		rec.APIKey = s
	}
	if s := strings.TrimSpace(req.HMACKey); s != "" {
		rec.HMACKey = s
	}
	return rec
}

// sameWAHost reports whether two WAHA base URLs point at the same origin
// (scheme + host + port, case-insensitive). The stored API key is bound to the
// host it was entered for: reusing it for a different host would hand the key
// to whoever runs that host.
func sameWAHost(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

// errWAKeyForNewHost asks for the key again when the host changes.
const errWAKeyForNewHost = "Host WAHA berubah. Masukkan lagi kunci API untuk host yang baru."

// normalizeWABaseURL trims spaces and trailing slashes. The client appends
// "/api/..." to the base, so "https://waha.example.com/" (as a browser's
// address bar copies it) made every call "//api/...", which WAHA's router
// does not match: every send, status read and QR failed with a 404.
func normalizeWABaseURL(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}

// The whats_app_configs columns (models.WhatsAppConfig). A longer value failed
// on Postgres as a bare "Gagal menyimpan pengaturan".
const (
	maxWAURLRunes     = 255
	maxWAKeyRunes     = 255
	maxWASessionRunes = 64
)

// validateWAConfig returns an Indonesian error message, or "" when the request
// is acceptable. A blank host is valid — it means "fall back to the environment".
func validateWAConfig(req waConfigReq) string {
	switch {
	case utf8.RuneCountInString(normalizeWABaseURL(req.BaseURL)) > maxWAURLRunes:
		return fmt.Sprintf("Host WAHA paling banyak %d karakter", maxWAURLRunes)
	case utf8.RuneCountInString(strings.TrimSpace(req.SessionName)) > maxWASessionRunes:
		return fmt.Sprintf("Nama sesi paling banyak %d karakter", maxWASessionRunes)
	case utf8.RuneCountInString(strings.TrimSpace(req.APIKey)) > maxWAKeyRunes,
		utf8.RuneCountInString(strings.TrimSpace(req.HMACKey)) > maxWAKeyRunes:
		return fmt.Sprintf("Kunci API dan kunci HMAC paling banyak %d karakter", maxWAKeyRunes)
	}
	if raw := strings.TrimSpace(req.BaseURL); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "Tulis host WAHA sebagai alamat lengkap yang diawali http:// atau https://, misalnya https://waha.example.com"
		}
	}
	if s := strings.TrimSpace(req.SessionName); strings.ContainsAny(s, " /?#") {
		return "Nama sesi tidak boleh berisi spasi atau tanda / ? #"
	}
	return ""
}

func GetWhatsAppConfig(c *gin.Context) {
	rec, err := loadWAConfigRow()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": waConfigReadFailedText})
		return
	}
	c.JSON(http.StatusOK, newWAConfigView(mergeWAConfig(waha.LoadConfig(), rec), rec))
}

func UpdateWhatsAppConfig(c *gin.Context) {
	var req waConfigReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": requestUnreadableText})
		return
	}
	if msg := validateWAConfig(req); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	stored, err := loadWAConfigRow()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": waConfigReadFailedText})
		return
	}
	current := mergeWAConfig(waha.LoadConfig(), stored)
	rec := applyWAConfigReq(stored, req)
	// Repointing at another host must not carry the existing key along: every
	// request the live client makes would then present it to the new host.
	if next := mergeWAConfig(waha.LoadConfig(), rec); strings.TrimSpace(req.APIKey) == "" &&
		next.APIKey != "" && !sameWAHost(next.BaseURL, current.BaseURL) {
		c.JSON(http.StatusBadRequest, gin.H{"error": errWAKeyForNewHost})
		return
	}
	rec.ID = models.WhatsAppConfigRowID
	if err := database.DB.Save(&rec).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Pengaturan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	cfg := ReloadWAConfig()
	// The cached status describes the old host, so re-read it from the new one
	// and push the result to any dashboard watching the event stream.
	//
	// In a goroutine: GetSession runs against a 30s http.Client timeout, and a
	// host that is down or mistyped past URL validation would otherwise hang
	// the manager's save for half a minute before it reported success. The
	// push is best-effort — the screen keeps its manual Refresh.
	go refreshWAStatus()
	c.JSON(http.StatusOK, newWAConfigView(cfg, rec))
}

// ResetWhatsAppConfig drops every override, reverting the gateway to the
// environment. This is also the only way to clear a stored secret.
func ResetWhatsAppConfig(c *gin.Context) {
	if err := database.DB.Delete(&models.WhatsAppConfig{}, models.WhatsAppConfigRowID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Pengaturan bawaan belum bisa dipulihkan. Coba lagi sebentar lagi."})
		return
	}
	cfg := ReloadWAConfig()
	go refreshWAStatus() // see UpdateWhatsAppConfig: never block the request on WAHA
	c.JSON(http.StatusOK, newWAConfigView(cfg, models.WhatsAppConfig{}))
}

// TestWhatsAppConfig probes a candidate configuration without saving it, so a
// bad host is caught before it becomes the live one.
func TestWhatsAppConfig(c *gin.Context) {
	var req waConfigReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": requestUnreadableText})
		return
	}
	if msg := validateWAConfig(req); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	stored, err := loadWAConfigRow()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": waConfigReadFailedText})
		return
	}
	current := mergeWAConfig(waha.LoadConfig(), stored)
	cand := mergeWAConfig(waha.LoadConfig(), applyWAConfigReq(stored, req))
	// A blank key box reuses the saved key only against the host it belongs
	// to. Probing any other host goes without one, so this endpoint cannot be
	// used to send the WAHA key to a server of the caller's choosing.
	if strings.TrimSpace(req.APIKey) == "" && !sameWAHost(cand.BaseURL, current.BaseURL) {
		cand.APIKey = ""
	}
	sessions, err := waha.New(cand).ListSessions()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"ok": false, "error": err.Error()})
		return
	}
	exists := false
	for _, s := range sessions {
		if s.Name == cand.Session {
			exists = true
			break
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":            true,
		"sessionCount":  len(sessions),
		"sessionExists": exists,
	})
}
