package handlers

// SIM mechanism steps CRUD (PRD Epic 4). Migrated from the FastAPI service.
// Public (no auth), bare JSON bodies.

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

func ListMechanisms(c *gin.Context) {
	mechs := make([]models.Mechanism, 0)
	if err := database.DB.Order("sort_order, id").Find(&mechs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Langkah mekanisme tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, mechs)
}

func CreateMechanism(c *gin.Context) {
	var mech models.Mechanism
	if err := c.ShouldBindJSON(&mech); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	// Auto-assign the next sort_order, mirroring the Python INSERT subquery.
	if msg := validateMechanismInput(mech); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	var maxOrder int
	database.DB.Model(&models.Mechanism{}).Select("COALESCE(MAX(sort_order), 0)").Scan(&maxOrder)
	mech.ID = 0
	mech.SortOrder = maxOrder + 1
	if err := database.DB.Create(&mech).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Langkah belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, mech)
}

func UpdateMechanism(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Langkah tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var mech models.Mechanism
	if err := c.ShouldBindJSON(&mech); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	mech.ID = id
	var count int64
	database.DB.Model(&models.Mechanism{}).Where("id = ?", id).Count(&count)
	if count == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Langkah tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if msg := validateMechanismInput(mech); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	// Update only the four wire fields — never sort_order (a Save would zero it
	// and scramble list order). A map updates only the listed columns.
	if err := database.DB.Model(&models.Mechanism{}).Where("id = ?", id).Updates(map[string]interface{}{
		"requirement_name": mech.RequirementName,
		"issuing_body":     mech.IssuingBody,
		"cost":             mech.Cost,
		"notes":            mech.Notes,
	}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan langkah belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, mech)
}

func DeleteMechanism(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Langkah tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if err := database.DB.Delete(&models.Mechanism{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Langkah belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	c.Status(http.StatusNoContent)
}

// validateMechanismInput refuses a negative cost, which the knowledge base
// prints and adds into its total SIM administration cost, a requirement with
// no name, and text longer than its column (0001_baseline.sql). Postgres
// rejects that, and the screen got a bare "Failed to update mechanism".
func validateMechanismInput(mech models.Mechanism) string {
	switch {
	case strings.TrimSpace(mech.RequirementName) == "":
		return "Nama persyaratan wajib diisi"
	case mech.Cost < 0:
		return "Biaya tidak boleh negatif"
	case utf8.RuneCountInString(mech.RequirementName) > 128:
		return "Nama persyaratan terlalu panjang (maksimal 128 karakter)"
	case utf8.RuneCountInString(mech.IssuingBody) > 128:
		return "Instansi penerbit terlalu panjang (maksimal 128 karakter)"
	case utf8.RuneCountInString(mech.Notes) > 255:
		return "Catatan terlalu panjang (maksimal 255 karakter)"
	}
	return ""
}
