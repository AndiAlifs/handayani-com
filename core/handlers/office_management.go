package handlers

import (
	"handayani-core/database"
	"handayani-core/models"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

// validateOffice checks an office as it is about to be saved. ClockIn reads
// the radius and ClockInTime directly: a radius of 0 means nobody is ever
// inside the office, and a time that does not parse as HH:MM means lateness
// is silently never computed. UpdateOffice used to save all of these.
func validateOffice(o models.OfficeLocation) string {
	if strings.TrimSpace(o.Name) == "" {
		return "Nama kantor wajib diisi."
	}
	// The columns' sizes (varchar 100 and 255). Postgres refuses a longer
	// value, which came back as a bare "Kantor belum tersimpan. Coba lagi sebentar lagi."; sqlite, which
	// the tests run on, stores it.
	if utf8.RuneCountInString(o.Name) > 100 {
		return "Nama kantor maksimal 100 karakter."
	}
	if utf8.RuneCountInString(o.Address) > 255 {
		return "Alamat kantor maksimal 255 karakter."
	}
	if o.Latitude < -90 || o.Latitude > 90 || o.Longitude < -180 || o.Longitude > 180 {
		return "Koordinat kantor di luar jangkauan. Isi latitude antara -90 dan 90, dan longitude antara -180 dan 180."
	}
	if o.AllowedRadiusMeters <= 0 {
		return "Radius kantor harus lebih dari 0 meter."
	}
	if o.ClockInTime != "" {
		if _, err := time.Parse("15:04", o.ClockInTime); err != nil {
			return "Jam masuk tidak terbaca. Pilih jam masuknya lagi."
		}
	}
	return ""
}

// GetAllOffices - Get all offices (super admin) or manager's assigned offices
func GetAllOffices(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Akun Anda tidak ditemukan. Silakan masuk lagi."})
		return
	}

	var offices []models.OfficeLocation

	if user.IsSuperAdmin {
		// Super admin sees all offices
		database.DB.Where("is_active = ?", true).Find(&offices)
	} else if user.Role == "manager" {
		// Regular manager sees only assigned offices
		database.DB.
			Joins("JOIN manager_offices ON manager_offices.office_id = office_locations.id").
			Where("manager_offices.manager_id = ? AND office_locations.is_active = ?", userID, true).
			Find(&offices)
	} else {
		c.JSON(http.StatusForbidden, gin.H{"error": "Daftar kantor hanya bisa dibuka oleh manajer."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": offices})
}

// CreateOffice - Any manager can create offices
func CreateOffice(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Akun Anda tidak ditemukan. Silakan masuk lagi."})
		return
	}

	// Any manager can create offices (not just super admin)
	if user.Role != "manager" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Hanya manajer yang bisa menambah kantor."})
		return
	}

	var input struct {
		Name                string  `json:"name" binding:"required"`
		Address             string  `json:"address"`
		Latitude            float64 `json:"latitude" binding:"required"`
		Longitude           float64 `json:"longitude" binding:"required"`
		AllowedRadiusMeters float64 `json:"allowed_radius_meters" binding:"required,gt=0"`
		ClockInTime         string  `json:"clock_in_time" binding:"required"`
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	// Check if manager already has 4 offices (to prevent exceeding limit)
	var currentOfficeCount int64
	database.DB.Model(&models.ManagerOffice{}).Where("manager_id = ?", userID).Count(&currentOfficeCount)

	if currentOfficeCount >= 4 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Anda sudah mengelola 4 kantor, batas maksimalnya. Hapus salah satu kantor untuk menambah yang baru."})
		return
	}

	office := models.OfficeLocation{
		Name:                strings.TrimSpace(input.Name),
		Address:             strings.TrimSpace(input.Address),
		Latitude:            input.Latitude,
		Longitude:           input.Longitude,
		AllowedRadiusMeters: input.AllowedRadiusMeters,
		ClockInTime:         input.ClockInTime,
		IsActive:            true,
	}
	if msg := validateOffice(office); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	if err := database.DB.Create(&office).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kantor belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	// Automatically assign the office to the manager who created it
	assignment := models.ManagerOffice{
		ManagerID: userID,
		OfficeID:  office.ID,
	}

	if err := database.DB.Create(&assignment).Error; err != nil {
		// If assignment fails, delete the office to maintain consistency
		database.DB.Delete(&office)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kantor belum tersimpan karena tidak bisa ditugaskan kepada Anda. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "Kantor sudah ditambahkan dan ditugaskan kepada Anda.", "data": office})
}

// UpdateOffice - Manager can update if assigned, super admin can update any
func UpdateOffice(c *gin.Context) {
	userID := c.MustGet("userID").(uint)
	officeID, _ := strconv.Atoi(c.Param("id"))

	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Akun Anda tidak ditemukan. Silakan masuk lagi."})
		return
	}

	// Check permission
	if !user.IsSuperAdmin {
		var count int64
		database.DB.Model(&models.ManagerOffice{}).
			Where("manager_id = ? AND office_id = ?", userID, officeID).
			Count(&count)

		if count == 0 {
			c.JSON(http.StatusForbidden, gin.H{"error": "Kantor ini tidak termasuk kantor yang Anda kelola."})
			return
		}
	}

	// A deleted office is not editable: it has no managers left, and a super
	// admin's edit used to answer 200 for something no list shows.
	var office models.OfficeLocation
	if err := database.DB.Where("is_active = ?", true).First(&office, officeID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kantor tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var input struct {
		Name                *string  `json:"name"`
		Address             *string  `json:"address"`
		Latitude            *float64 `json:"latitude"`
		Longitude           *float64 `json:"longitude"`
		AllowedRadiusMeters *float64 `json:"allowed_radius_meters"`
		ClockInTime         *string  `json:"clock_in_time"`
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	// Update fields
	if input.Name != nil {
		office.Name = strings.TrimSpace(*input.Name)
	}
	if input.Address != nil {
		office.Address = strings.TrimSpace(*input.Address)
	}
	if input.Latitude != nil {
		office.Latitude = *input.Latitude
	}
	if input.Longitude != nil {
		office.Longitude = *input.Longitude
	}
	if input.AllowedRadiusMeters != nil {
		office.AllowedRadiusMeters = *input.AllowedRadiusMeters
	}
	if input.ClockInTime != nil {
		office.ClockInTime = *input.ClockInTime
	}
	// Judged after the merge, so a partial update is checked against the
	// office it would leave behind.
	if msg := validateOffice(office); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	// The editable columns only, and only while the office is still active. A
	// full-row Save wrote back is_active as read above, so an edit landing
	// just after a delete brought the deleted office back, with no manager
	// assigned to it.
	res := database.DB.Model(&models.OfficeLocation{}).
		Where("id = ? AND is_active = ?", office.ID, true).
		Select("name", "address", "latitude", "longitude", "allowed_radius_meters", "clock_in_time").
		Updates(map[string]interface{}{
			"name": office.Name, "address": office.Address,
			"latitude": office.Latitude, "longitude": office.Longitude,
			"allowed_radius_meters": office.AllowedRadiusMeters, "clock_in_time": office.ClockInTime,
		})
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan kantor belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kantor tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Kantor sudah diperbarui.", "data": office})
}

// AssignOfficeToManager - Super admin assigns office to manager (max 4)
func AssignOfficeToManager(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Akun Anda tidak ditemukan. Silakan masuk lagi."})
		return
	}

	if !user.IsSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Hanya super admin yang bisa menugaskan kantor."})
		return
	}

	var input struct {
		ManagerID uint `json:"manager_id" binding:"required"`
		OfficeID  uint `json:"office_id" binding:"required"`
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	// Check manager exists and is a manager
	var manager models.User
	if err := database.DB.First(&manager, input.ManagerID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Manajer tidak ditemukan. Muat ulang halaman, lalu pilih manajer lagi."})
		return
	}

	if manager.Role != "manager" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Akun ini bukan manajer. Pilih akun manajer."})
		return
	}

	// Check office exists and has not been deleted. A deleted office is
	// filtered out of every list, but an assignment to it still counted
	// toward the four-office limit the manager could not see.
	var office models.OfficeLocation
	if err := database.DB.Where("is_active = ?", true).First(&office, input.OfficeID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kantor tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Check if already assigned
	var existingAssignment models.ManagerOffice
	if err := database.DB.Where("manager_id = ? AND office_id = ?", input.ManagerID, input.OfficeID).
		First(&existingAssignment).Error; err == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Manajer ini sudah ditugaskan di kantor ini."})
		return
	}

	// Check manager doesn't have more than 4 offices
	var count int64
	database.DB.Model(&models.ManagerOffice{}).Where("manager_id = ?", input.ManagerID).Count(&count)

	if count >= 4 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Manajer ini sudah mengelola 4 kantor, batas maksimalnya. Lepas salah satu kantornya dulu."})
		return
	}

	// Create assignment
	assignment := models.ManagerOffice{
		ManagerID: input.ManagerID,
		OfficeID:  input.OfficeID,
	}

	if err := database.DB.Create(&assignment).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Penugasan kantor belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "Kantor sudah ditugaskan ke manajer."})
}

// UnassignOfficeFromManager - Super admin removes office from manager (must keep at least 1)
func UnassignOfficeFromManager(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Akun Anda tidak ditemukan. Silakan masuk lagi."})
		return
	}

	if !user.IsSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Hanya super admin yang bisa melepas penugasan kantor."})
		return
	}

	var input struct {
		ManagerID uint `json:"manager_id" binding:"required"`
		OfficeID  uint `json:"office_id" binding:"required"`
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	// Check manager has more than 1 office
	var count int64
	database.DB.Model(&models.ManagerOffice{}).Where("manager_id = ?", input.ManagerID).Count(&count)

	if count <= 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Manajer harus mengelola paling sedikit 1 kantor. Tugaskan kantor lain dulu sebelum melepas yang ini."})
		return
	}

	// Delete assignment
	result := database.DB.Where("manager_id = ? AND office_id = ?", input.ManagerID, input.OfficeID).
		Delete(&models.ManagerOffice{})

	if result.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Penugasan kantor ini tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Penugasan kantor sudah dilepas dari manajer."})
}

// GetManagerOffices - Get offices assigned to a manager
func GetManagerOffices(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var offices []models.OfficeLocation
	database.DB.
		Joins("JOIN manager_offices ON manager_offices.office_id = office_locations.id").
		Where("manager_offices.manager_id = ? AND office_locations.is_active = ?", userID, true).
		Find(&offices)

	c.JSON(http.StatusOK, gin.H{"data": offices, "count": len(offices)})
}

// DeleteOffice - Soft delete office (sets is_active = false)
func DeleteOffice(c *gin.Context) {
	userID := c.MustGet("userID").(uint)
	officeID, _ := strconv.Atoi(c.Param("id"))

	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Akun Anda tidak ditemukan. Silakan masuk lagi."})
		return
	}

	// Check permission - must be assigned or super admin
	if !user.IsSuperAdmin {
		var count int64
		database.DB.Model(&models.ManagerOffice{}).
			Where("manager_id = ? AND office_id = ?", userID, officeID).
			Count(&count)

		if count == 0 {
			c.JSON(http.StatusForbidden, gin.H{"error": "Kantor ini tidak termasuk kantor yang Anda kelola."})
			return
		}
	}

	var office models.OfficeLocation
	if err := database.DB.First(&office, officeID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kantor tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Check if office has active attendance records
	var attendanceCount int64
	database.DB.Model(&models.Attendance{}).
		Where("approved_office_id = ?", officeID).
		Count(&attendanceCount)

	if attendanceCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kantor ini tidak bisa dihapus karena sudah punya riwayat absensi."})
		return
	}

	// Nor while staff are still assigned to it. The delete removes every
	// manager's assignment, so they would drop out of every regular manager's
	// lists, and ClockIn, finding no manager for their office, would judge them
	// against whichever manager happens to come first.
	var assigned int64
	if err := database.DB.Model(&models.User{}).Where("office_id = ?", officeID).
		Count(&assigned).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Karyawan kantor ini tidak bisa diperiksa saat ini. Coba lagi sebentar lagi."})
		return
	}
	if assigned > 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Kantor ini masih punya karyawan, jadi belum bisa dihapus. Pindahkan karyawannya ke kantor lain dulu.",
		})
		return
	}

	// Soft delete: set is_active to false. The flag alone, so an edit saved
	// meanwhile is not written back over.
	office.IsActive = false
	if err := database.DB.Model(&models.OfficeLocation{}).Where("id = ?", office.ID).
		Update("is_active", false).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Kantor belum terhapus. Coba lagi sebentar lagi."})
		return
	}

	// Remove all manager assignments
	database.DB.Where("office_id = ?", officeID).Delete(&models.ManagerOffice{})

	c.JSON(http.StatusOK, gin.H{"message": "Kantor sudah dihapus."})
}

// GetEmployeeOffices - Shows offices managed by employee's manager
func GetEmployeeOffices(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var user models.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Akun Anda tidak ditemukan. Silakan masuk lagi."})
		return
	}

	// Find the manager who manages the employee's assigned office
	var managerID uint
	if user.OfficeID != nil {
		// Find manager via the manager_offices junction table
		var managerOffice models.ManagerOffice
		if err := database.DB.Where("office_id = ?", *user.OfficeID).First(&managerOffice).Error; err == nil {
			managerID = managerOffice.ManagerID
		}
	}

	// Fallback: if no manager found via office, use first manager
	if managerID == 0 {
		var manager models.User
		if err := database.DB.Where("role = ?", "manager").First(&manager).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Belum ada manajer yang terdaftar. Hubungi admin YPA Handayani."})
			return
		}
		managerID = manager.ID
	}

	// Get all offices managed by the manager
	var offices []models.OfficeLocation
	database.DB.
		Joins("JOIN manager_offices ON manager_offices.office_id = office_locations.id").
		Where("manager_offices.manager_id = ? AND office_locations.is_active = ?", managerID, true).
		Find(&offices)

	c.JSON(http.StatusOK, gin.H{"data": offices, "count": len(offices)})
}
