package handlers

// PayComponent master + per-employee component assignment (manager-only).
// Bare JSON bodies, camelCase.

import (
	"errors"
	"net/http"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func ListPayComponents(c *gin.Context) {
	items := make([]models.PayComponent, 0)
	if err := database.DB.Order("id").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Daftar komponen gaji tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, items)
}

func CreatePayComponent(c *gin.Context) {
	var pc models.PayComponent
	if err := c.ShouldBindJSON(&pc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	if pc.Code == "" || pc.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kode dan nama komponen wajib diisi."})
		return
	}
	if !isOneOf(pc.ComponentType, validComponentType...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Jenis komponen belum sesuai. Pilih pendapatan atau potongan."})
		return
	}
	if pc.DefaultCalc == "" {
		pc.DefaultCalc = "fixed"
	}
	if !isOneOf(pc.DefaultCalc, validDefaultCalc...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cara hitung komponen belum sesuai. Pilih salah satu pilihan yang tersedia."})
		return
	}
	pc.ID = 0
	if err := database.DB.Create(&pc).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Komponen gaji belum tersimpan. Kode komponen mungkin sudah dipakai. Coba kode lain."})
		return
	}
	c.JSON(http.StatusCreated, pc)
}

// payComponentPatch is UpdatePayComponent's body. Every field is optional and
// only the ones sent change: a PUT carrying just {"name":...} used to blank
// the code, type and calculation, and the booleans need pointers so false can
// be told apart from "not sent".
type payComponentPatch struct {
	Code          *string `json:"code"`
	Name          *string `json:"name"`
	ComponentType *string `json:"componentType"`
	Taxable       *bool   `json:"taxable"`
	IsBpjsBase    *bool   `json:"isBpjsBase"`
	DefaultCalc   *string `json:"defaultCalc"`
}

func UpdatePayComponent(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Komponen gaji tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var in payComponentPatch
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	var pc models.PayComponent
	if err := database.DB.First(&pc, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Komponen gaji tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan komponen gaji belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	updates := map[string]interface{}{}
	if in.Code != nil {
		pc.Code = *in.Code
		updates["code"] = pc.Code
	}
	if in.Name != nil {
		pc.Name = *in.Name
		updates["name"] = pc.Name
	}
	if in.ComponentType != nil {
		pc.ComponentType = *in.ComponentType
		updates["component_type"] = pc.ComponentType
	}
	if in.Taxable != nil {
		pc.Taxable = *in.Taxable
		updates["taxable"] = pc.Taxable
	}
	if in.IsBpjsBase != nil {
		pc.IsBpjsBase = *in.IsBpjsBase
		updates["is_bpjs_base"] = pc.IsBpjsBase
	}
	if in.DefaultCalc != nil {
		pc.DefaultCalc = *in.DefaultCalc
		updates["default_calc"] = pc.DefaultCalc
	}
	// The merged row must pass the same rules as a new one.
	if pc.Code == "" || pc.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kode dan nama komponen wajib diisi."})
		return
	}
	if !isOneOf(pc.ComponentType, validComponentType...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Jenis komponen belum sesuai. Pilih pendapatan atau potongan."})
		return
	}
	if !isOneOf(pc.DefaultCalc, validDefaultCalc...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cara hitung komponen belum sesuai. Pilih salah satu pilihan yang tersedia."})
		return
	}
	if len(updates) > 0 {
		if err := database.DB.Model(&models.PayComponent{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan komponen gaji belum tersimpan. Coba lagi sebentar lagi."})
			return
		}
	}
	c.JSON(http.StatusOK, pc)
}

func DeletePayComponent(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Komponen gaji tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	// Refused while employees carry it: there is no foreign key, and an
	// assignment left pointing at a deleted component no longer says whether
	// its amount is an earning or a deduction.
	var assigned int64
	if err := database.DB.Model(&models.EmployeeComponent{}).Where("component_id = ?", id).
		Count(&assigned).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Komponen gaji belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	if assigned > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Komponen gaji ini masih dipakai karyawan. Lepaskan dulu dari karyawan tersebut, lalu hapus lagi."})
		return
	}
	if err := database.DB.Delete(&models.PayComponent{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Komponen gaji belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	c.Status(http.StatusNoContent)
}

func ListEmployeeComponents(c *gin.Context) {
	userID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	items := make([]models.EmployeeComponent, 0)
	if err := database.DB.Where("user_id = ?", userID).Order("id").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Komponen gaji karyawan tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, items)
}

func AssignEmployeeComponent(c *gin.Context) {
	userID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var ec models.EmployeeComponent
	if err := c.ShouldBindJSON(&ec); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	if ec.ComponentID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih komponen gaji terlebih dahulu."})
		return
	}
	// The component's type says whether the amount is paid or withheld; a
	// negative amount would silently invert that.
	if ec.Amount < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Jumlah tidak boleh kurang dari 0."})
		return
	}
	if !validEffectiveRange(ec.EffectiveFrom, ec.EffectiveTo) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal berakhir tidak boleh sebelum tanggal berlaku."})
		return
	}
	exists, err := payrollUserExists(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Komponen gaji karyawan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var component int64
	if err := database.DB.Model(&models.PayComponent{}).Where("id = ?", ec.ComponentID).
		Count(&component).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Komponen gaji karyawan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if component == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Komponen gaji tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	ec.ID = 0
	ec.UserID = userID
	if err := database.DB.Create(&ec).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Komponen gaji karyawan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, ec)
}

func DeleteEmployeeComponent(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Komponen gaji karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if err := database.DB.Delete(&models.EmployeeComponent{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Komponen gaji karyawan belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	c.Status(http.StatusNoContent)
}
