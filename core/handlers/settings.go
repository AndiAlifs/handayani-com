package handlers

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// settingsReadFailedText answers a failed read of the system settings. The
// shipped defaults stand in only for a setting never saved: shown for a
// failed read, the login-duration box read 24 hours while logins lasted
// whatever was actually stored.
const settingsReadFailedText = "Pengaturan tidak bisa dimuat. Coba lagi sebentar lagi."

// GetSessionDuration returns the current session duration setting
func GetSessionDuration(c *gin.Context) {
	var setting models.SystemSettings
	result := database.DB.Where("setting_key = ?", models.SettingSessionDurationHours).First(&setting)

	if result.Error != nil && !errors.Is(result.Error, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": settingsReadFailedText})
		return
	}
	if result.Error != nil {
		// Return default value if not found
		c.JSON(http.StatusOK, gin.H{
			"setting_key":   models.SettingSessionDurationHours,
			"setting_value": "24",
			"description":   "Durasi sesi login default (jam)",
		})
		return
	}

	c.JSON(http.StatusOK, setting)
}

// UpdateSessionDuration updates the session duration setting (manager only)
func UpdateSessionDuration(c *gin.Context) {
	var input struct {
		DurationHours int `json:"duration_hours" binding:"required,min=1,max=168"` // 1 hour to 7 days
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":  "Durasi sesi login harus 1 sampai 168 jam (paling lama 7 hari).",
			"detail": err.Error(),
		})
		return
	}

	// Check if user is super admin
	userID := c.MustGet("userID").(uint)
	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	if !user.IsSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Hanya super admin yang bisa mengubah pengaturan ini."})
		return
	}

	var setting models.SystemSettings
	result := database.DB.Where("setting_key = ?", models.SettingSessionDurationHours).First(&setting)

	var saveErr error
	if result.Error != nil {
		// Create new setting
		setting = models.SystemSettings{
			SettingKey:   models.SettingSessionDurationHours,
			SettingValue: strconv.Itoa(input.DurationHours),
			Description:  "Durasi sesi login default (jam)",
		}
		saveErr = database.DB.Create(&setting).Error
	} else {
		// Update existing setting
		setting.SettingValue = strconv.Itoa(input.DurationHours)
		saveErr = database.DB.Save(&setting).Error
	}
	// A failed write must not answer "berhasil": the screen would show the new
	// duration while every login kept the old one.
	if saveErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Durasi sesi login belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":        "Durasi sesi login sudah diperbarui.",
		"duration_hours": input.DurationHours,
	})
}

// GetSystemSettings returns all system settings (for manager dashboard)
func GetSystemSettings(c *gin.Context) {
	var settings []models.SystemSettings
	if err := database.DB.Find(&settings).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": settingsReadFailedText})
		return
	}

	// Create a map for easier frontend consumption
	settingsMap := make(map[string]string)
	for _, s := range settings {
		settingsMap[s.SettingKey] = s.SettingValue
	}

	// Add defaults if not set
	if _, ok := settingsMap[models.SettingSessionDurationHours]; !ok {
		settingsMap[models.SettingSessionDurationHours] = "24"
	}
	if _, ok := settingsMap[models.SettingQuotaPresetOptions]; !ok {
		settingsMap[models.SettingQuotaPresetOptions] = "8,10"
	}

	c.JSON(http.StatusOK, gin.H{"settings": settingsMap})
}

// GetQuotaPresetsSetting returns the quota presets for the admin dashboard
func GetQuotaPresetsSetting(c *gin.Context) {
	var setting models.SystemSettings
	if err := database.DB.Where("setting_key = ?", models.SettingQuotaPresetOptions).First(&setting).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusInternalServerError, gin.H{"error": settingsReadFailedText})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"setting_key":   models.SettingQuotaPresetOptions,
			"setting_value": "8,10",
			"description":   "Opsi preset kuota murid (jam, dipisahkan koma)",
		})
		return
	}
	c.JSON(http.StatusOK, setting)
}

// UpdateQuotaPresets updates the quota preset options (manager/super admin only)
func UpdateQuotaPresets(c *gin.Context) {
	var input struct {
		Presets string `json:"presets" binding:"required"`
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Isi preset kuota, misalnya 8,10,12."})
		return
	}

	userID := c.MustGet("userID").(uint)
	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	if !user.IsSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Hanya super admin yang bisa mengubah pengaturan ini."})
		return
	}

	presets, ok := normalizeQuotaPresets(input.Presets)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Isi preset kuota dengan jumlah jam lebih dari 0, dipisahkan koma, misalnya 8,10,12."})
		return
	}
	input.Presets = presets

	var setting models.SystemSettings
	result := database.DB.Where("setting_key = ?", models.SettingQuotaPresetOptions).First(&setting)

	var saveErr error
	if result.Error != nil {
		setting = models.SystemSettings{
			SettingKey:   models.SettingQuotaPresetOptions,
			SettingValue: input.Presets,
			Description:  "Opsi preset kuota murid (jam, dipisahkan koma)",
		}
		saveErr = database.DB.Create(&setting).Error
	} else {
		setting.SettingValue = input.Presets
		saveErr = database.DB.Save(&setting).Error
	}
	if saveErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Preset kuota belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Preset kuota sudah diperbarui.",
		"presets": input.Presets,
	})
}

// Helper function to get session duration from database
func GetSessionDurationHours() int {
	var setting models.SystemSettings
	result := database.DB.Where("setting_key = ?", models.SettingSessionDurationHours).First(&setting)

	if result.Error != nil {
		return 24 // Default 24 hours
	}

	hours, err := strconv.Atoi(setting.SettingValue)
	if err != nil || hours <= 0 {
		return 24
	}

	return hours
}

// GetMinimumWorkHours returns the current manager's minimum work hours setting
func GetMinimumWorkHours(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	minHours := user.MinimumWorkHours
	if minHours <= 0 {
		minHours = 8 // default
	}

	c.JSON(http.StatusOK, gin.H{
		"minimum_work_hours": minHours,
	})
}

// UpdateMinimumWorkHours updates the manager's minimum work hours setting
func UpdateMinimumWorkHours(c *gin.Context) {
	var input struct {
		MinimumWorkHours float64 `json:"minimum_work_hours" binding:"required,min=1,max=24"`
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":  "Jam kerja minimum harus 1 sampai 24 jam.",
			"detail": err.Error(),
		})
		return
	}

	userID := c.MustGet("userID").(uint)
	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	// Only this column: Save wrote the whole row read above back, undoing a
	// role, office or password change a manager made in between.
	user.MinimumWorkHours = input.MinimumWorkHours
	if err := database.DB.Model(&models.User{}).Where("id = ?", user.ID).
		Update("minimum_work_hours", user.MinimumWorkHours).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Jam kerja minimum belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":            "Jam kerja minimum sudah diperbarui.",
		"minimum_work_hours": user.MinimumWorkHours,
	})
}

// The new-student welcome template used to live here as a one-off
// SystemSettings key with its own endpoints. It is now one entry in the
// notification catalogue (handlers/notifications.go) alongside every other
// message, so there is a single place to edit wording rather than two
// mechanisms that drift apart.

// normalizeQuotaPresets checks a comma-separated list of quota hours and
// returns it in a canonical form ("8, 10" -> "8,10"). Anything else used to
// be stored as sent: "8;10" or "abc" became preset buttons the student form
// could not turn into a number.
func normalizeQuotaPresets(raw string) (string, bool) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || v <= 0 || v > 1000 || math.IsNaN(v) || math.IsInf(v, 0) {
			return "", false
		}
		out = append(out, strconv.FormatFloat(v, 'f', -1, 64))
	}
	return strings.Join(out, ","), true
}
