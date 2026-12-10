package handlers

// EmployeeProfile + EmployeeCompensation CRUD (manager-only, gated at the
// route). Bare JSON bodies, camelCase — matches the CRM handlers.

import (
	"net/http"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"gorm.io/gorm"
)

// updateEmployeeProfileInput uses pointer fields so a partial PUT only touches
// the keys the client actually sent: a nil pointer leaves the column untouched,
// while a present pointer (even to "" or false) is written. This is the proper
// fix for the old Select(...)-based Updates, which force-wrote every listed
// column and so blanked omitted fields / silently deactivated the employee.
type updateEmployeeProfileInput struct {
	NIK             *string    `json:"nik"`
	NPWP            *string    `json:"npwp"`
	PtkpStatus      *string    `json:"ptkpStatus"`
	EmploymentType  *string    `json:"employmentType"`
	Pph21Category   *string    `json:"pph21Category"`
	BankName        *string    `json:"bankName"`
	BankAccountNo   *string    `json:"bankAccountNo"`
	BankAccountName *string    `json:"bankAccountName"`
	BpjsKesehatanNo *string    `json:"bpjsKesehatanNo"`
	BpjsTkNo        *string    `json:"bpjsTkNo"`
	Email           *string    `json:"email"`
	WhatsApp        *string    `json:"whatsapp"`
	JoinDate        *time.Time `json:"joinDate"`
	IsActive        *bool      `json:"isActive"`
}

func ListEmployeeProfiles(c *gin.Context) {
	profiles := make([]models.EmployeeProfile, 0)
	if err := database.DB.Order("id").Find(&profiles).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data penggajian karyawan tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, profiles)
}

func CreateEmployeeProfile(c *gin.Context) {
	var p models.EmployeeProfile
	if err := c.ShouldBindBodyWith(&p, binding.JSON); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	// Read again as a pointer: a bool cannot tell "isActive":false from a body
	// that left it out, and only the latter means the default (active).
	var flag struct {
		IsActive *bool `json:"isActive"`
	}
	if err := c.ShouldBindBodyWith(&flag, binding.JSON); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	if p.Pph21Category == "" {
		p.Pph21Category = "pegawai_tetap"
	}
	if !isOneOf(p.Pph21Category, validPph21Category...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kategori PPh 21 belum sesuai. Pilih salah satu pilihan yang tersedia."})
		return
	}
	if p.EmploymentType != "" && !isOneOf(p.EmploymentType, validEmploymentTyp...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Status kepegawaian belum sesuai. Pilih salah satu pilihan yang tersedia."})
		return
	}
	// The profile is the employee's payroll identity, keyed by their user:
	// one for a user who does not exist is paid to nobody, and a second one
	// for the same user is a conflict, not a server fault.
	exists, err := payrollUserExists(p.UserID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data penggajian karyawan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if !exists {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var taken int64
	if err := database.DB.Model(&models.EmployeeProfile{}).Where("user_id = ?", p.UserID).
		Count(&taken).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data penggajian karyawan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if taken > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Karyawan ini sudah punya data penggajian. Ubah data yang sudah ada."})
		return
	}
	p.ID = 0
	active := flag.IsActive == nil || *flag.IsActive
	p.IsActive = active
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		if active {
			return nil
		}
		// IsActive carries `default:true`, and GORM inserts that default in
		// place of a false, so a profile created inactive came out active.
		// Cleared in the same transaction, as AdminCreateMaterial does.
		p.IsActive = false
		return tx.Model(&models.EmployeeProfile{}).Where("id = ?", p.ID).Update("is_active", false).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data penggajian karyawan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, p)
}

func UpdateEmployeeProfile(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Data penggajian karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var in updateEmployeeProfileInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	// The tax category may not be blanked: create defaults an empty one to
	// pegawai_tetap, and "" is none of the three values payroll understands.
	// employmentType may be cleared, as create allows it to be empty.
	if in.Pph21Category != nil && !isOneOf(*in.Pph21Category, validPph21Category...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kategori PPh 21 belum sesuai. Pilih salah satu pilihan yang tersedia."})
		return
	}
	if in.EmploymentType != nil && *in.EmploymentType != "" && !isOneOf(*in.EmploymentType, validEmploymentTyp...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Status kepegawaian belum sesuai. Pilih salah satu pilihan yang tersedia."})
		return
	}

	// Only the keys the client sent are written. This used to overlay them on
	// a copy read first and Save the whole row back, so a change another
	// manager saved in between (a new bank account, the employee switched
	// off) was quietly reverted by an edit to an unrelated field.
	// UserID/CreatedAt are never in the DTO, so they cannot be repointed.
	updates := map[string]interface{}{}
	for column, value := range map[string]*string{
		"nik":               in.NIK,
		"npwp":              in.NPWP,
		"ptkp_status":       in.PtkpStatus,
		"employment_type":   in.EmploymentType,
		"pph21_category":    in.Pph21Category,
		"bank_name":         in.BankName,
		"bank_account_no":   in.BankAccountNo,
		"bank_account_name": in.BankAccountName,
		"bpjs_kesehatan_no": in.BpjsKesehatanNo,
		"bpjs_tk_no":        in.BpjsTkNo,
		"email":             in.Email,
		"whats_app":         in.WhatsApp,
	} {
		if value != nil {
			updates[column] = *value
		}
	}
	if in.JoinDate != nil {
		updates["join_date"] = *in.JoinDate
	}
	if in.IsActive != nil {
		updates["is_active"] = *in.IsActive
	}

	var p models.EmployeeProfile
	if err := database.DB.Where("id = ?", id).First(&p).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Data penggajian karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if len(updates) > 0 {
		if err := database.DB.Model(&models.EmployeeProfile{}).Where("id = ?", id).
			Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan data penggajian karyawan belum tersimpan. Coba lagi sebentar lagi."})
			return
		}
		if err := database.DB.Where("id = ?", id).First(&p).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Data penggajian karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
			return
		}
	}
	c.JSON(http.StatusOK, p)
}

func DeleteEmployeeProfile(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Data penggajian karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if err := database.DB.Delete(&models.EmployeeProfile{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data penggajian karyawan belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	c.Status(http.StatusNoContent)
}

func ListEmployeeCompensations(c *gin.Context) {
	userID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	comps := make([]models.EmployeeCompensation, 0)
	if err := database.DB.Where("user_id = ?", userID).Order("effective_from DESC, id DESC").
		Find(&comps).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Riwayat gaji pokok tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, comps)
}

func UpsertEmployeeCompensation(c *gin.Context) {
	userID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	var comp models.EmployeeCompensation
	if err := c.ShouldBindJSON(&comp); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	if !isOneOf(comp.PayBasis, validPayBasis...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dasar pembayaran belum sesuai. Pilih salah satu pilihan yang tersedia."})
		return
	}
	// A negative salary or rate turns pay into a charge, and an end before
	// the start leaves a row in force on no day.
	if comp.BaseSalary < 0 || comp.Rate < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Gaji pokok dan tarif tidak boleh kurang dari 0."})
		return
	}
	if !validEffectiveRange(comp.EffectiveFrom, comp.EffectiveTo) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal berakhir tidak boleh sebelum tanggal berlaku."})
		return
	}
	exists, err := payrollUserExists(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gaji pokok belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	comp.ID = 0
	comp.UserID = userID
	if err := database.DB.Create(&comp).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gaji pokok belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, comp)
}
