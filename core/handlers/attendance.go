package handlers

import (
	"net/http"
	"strconv"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
)

type ClockInInput struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type ClockOutInput struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func ClockIn(c *gin.Context) {
	var input ClockInInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	userID := c.MustGet("userID").(uint)

	// Verify user exists
	var user models.User
	if result := database.DB.Preload("Office").First(&user, userID); result.Error != nil {
		answerCurrentUserReadError(c, result.Error, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	// Reject a second clock-in for the same day so we never create duplicate
	// rows (which would make ClockOut/GetTodayAttendance pick an arbitrary one).
	//
	// This is a friendly pre-check, NOT the guarantee: it is Count-then-Create,
	// so two rapid requests can both count zero and both insert. The
	// uniq_attendance_per_day index is the authority, and the duplicate-key
	// paths below are what actually enforce it.
	{
		now := time.Now()
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		endOfDay := startOfDay.Add(24 * time.Hour)
		var existing int64
		database.DB.Model(&models.Attendance{}).
			Where("user_id = ? AND clock_in_time >= ? AND clock_in_time < ?", userID, startOfDay, endOfDay).
			Count(&existing)
		if existing > 0 {
			c.JSON(http.StatusConflict, gin.H{"error": "Anda sudah absen masuk hari ini."})
			return
		}
	}

	if user.Role == "instructor" {
		clockInTime := time.Now()
		attendance := models.Attendance{
			UserID:      userID,
			ClockInTime: clockInTime,
			Latitude:    input.Latitude,
			Longitude:   input.Longitude,
			Status:      "approved",
			Distance:    0,
			IsLate:      false,
			MinutesLate: 0,
		}

		if result := database.DB.Create(&attendance); result.Error != nil {
			if isDuplicateAttendance(result.Error) {
				c.JSON(http.StatusConflict, gin.H{"error": "Anda sudah absen masuk hari ini."})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Absen masuk belum tercatat. Coba lagi sebentar lagi."})
			return
		}

		message := "Absen masuk berhasil."
		if input.Latitude == 0 && input.Longitude == 0 {
			message += " Lokasi GPS tidak ikut tercatat."
		}

		c.JSON(http.StatusOK, gin.H{
			"message":         message,
			"data":            attendance,
			"distance_meters": 0,
			"status":          "approved",
			"outside_radius":  false,
			"is_late":         false,
			"minutes_late":    0,
			"office_used":     "",
		})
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
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Absen masuk belum bisa dicatat karena belum ada manajer yang terdaftar. Hubungi admin YPA Handayani."})
			return
		}
		managerID = manager.ID
	}

	noLocation := input.Latitude == 0 && input.Longitude == 0

	// Check distance against ALL manager's offices (skip if no location provided)
	var closestOffice *models.OfficeLocation
	var minDistance float64 = -1
	var isWithinRadius bool = false

	if !noLocation {
		// **CRITICAL: Get ALL offices managed by the manager (up to 4)**
		var managerOffices []models.OfficeLocation
		database.DB.
			Joins("JOIN manager_offices ON manager_offices.office_id = office_locations.id").
			Where("manager_offices.manager_id = ? AND office_locations.is_active = ?", managerID, true).
			Find(&managerOffices)

		if len(managerOffices) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Lokasi kantor belum diatur. Silakan hubungi manajer Anda."})
			return
		}

		for i := range managerOffices {
			office := &managerOffices[i]
			distance := utils.CalculateDistance(
				input.Latitude,
				input.Longitude,
				office.Latitude,
				office.Longitude,
			)

			if minDistance == -1 || distance < minDistance {
				minDistance = distance
				closestOffice = office
			}

			if distance <= office.AllowedRadiusMeters {
				isWithinRadius = true
				closestOffice = office
				minDistance = distance
				break // Found a valid office, no need to check others
			}
		}
	}

	// Always approve, but track if outside radius via approvedOfficeID
	status := "approved"
	var approvedOfficeID *uint

	if isWithinRadius {
		approvedOfficeID = &closestOffice.ID
	}
	// If approvedOfficeID is nil, it means employee was outside all office radii or had no location

	// Calculate if employee is late
	isLate := false
	minutesLate := 0
	clockInTime := time.Now()

	if isWithinRadius && closestOffice != nil && closestOffice.ClockInTime != "" {
		// Parse office clock-in time (format: "HH:MM")
		officialTime, err := time.Parse("15:04", closestOffice.ClockInTime)
		if err == nil {
			// Get current time's hour and minute
			now := time.Now()
			actualTime := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute(), 0, 0, now.Location())
			officialTimeToday := time.Date(now.Year(), now.Month(), now.Day(), officialTime.Hour(), officialTime.Minute(), 0, 0, now.Location())

			// Check if late
			if actualTime.After(officialTimeToday) {
				isLate = true
				minutesLate = int(actualTime.Sub(officialTimeToday).Minutes())
			}
		}
	}

	attendance := models.Attendance{
		UserID:           userID,
		ClockInTime:      clockInTime,
		Latitude:         input.Latitude,
		Longitude:        input.Longitude,
		Status:           status,
		Distance:         minDistance,
		IsLate:           isLate,
		MinutesLate:      minutesLate,
		ApprovedOfficeID: approvedOfficeID,
	}

	if result := database.DB.Create(&attendance); result.Error != nil {
		if isDuplicateAttendance(result.Error) {
			c.JSON(http.StatusConflict, gin.H{"error": "Anda sudah absen masuk hari ini."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Absen masuk belum tercatat. Coba lagi sebentar lagi."})
		return
	}

	message := "Absen masuk berhasil."
	if noLocation {
		message += " Lokasi GPS tidak ikut tercatat."
	} else if !isWithinRadius {
		message += " Anda di luar radius kantor."
	}
	if isLate {
		message += " Terlambat " + strconv.Itoa(minutesLate) + " menit."
	}

	officeName := ""
	if closestOffice != nil {
		officeName = closestOffice.Name
	}

	c.JSON(http.StatusOK, gin.H{
		"message":         message,
		"data":            attendance,
		"distance_meters": minDistance,
		"status":          status,
		"outside_radius":  !isWithinRadius,
		"is_late":         isLate,
		"minutes_late":    minutesLate,
		"office_used":     officeName,
	})
}

// ClockOut handles clock-out request with geolocation validation
func ClockOut(c *gin.Context) {
	var input ClockOutInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	userID := c.MustGet("userID").(uint)

	// Get today's attendance record
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	endOfDay := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 999999999, now.Location())

	var attendance models.Attendance
	result := database.DB.Where("user_id = ? AND clock_in_time BETWEEN ? AND ?", userID, startOfDay, endOfDay).
		// Still-open row first, newest second. The uniq_attendance_per_day
		// migration deliberately leaves pre-existing duplicates in place (they
		// feed payroll, so deleting one is not a migration's call), and ordering
		// by time alone could pick an already-closed duplicate and report
		// "sudah clock-out" while the open row stayed open forever.
		Order("clock_out_time IS NULL DESC").
		Order("clock_in_time DESC").First(&attendance)

	if result.Error != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Anda belum absen masuk hari ini. Absen masuk dulu, lalu absen pulang."})
		return
	}

	// Check if already clocked out
	if attendance.ClockOutTime != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Anda sudah absen pulang hari ini."})
		return
	}

	// Record clock-out time and location
	clockOutTime := time.Now()

	// Calculate work hours (difference in hours as decimal)
	workDuration := clockOutTime.Sub(attendance.ClockInTime)
	workHours := workDuration.Hours()

	// Only the clock-out columns, and only while the row is still open. A
	// full-row Save wrote back the status read above, so a manager approving
	// the clock-in in between was undone and it reappeared as pending; and a
	// double-tapped clock-out recorded twice.
	updates := map[string]interface{}{"clock_out_time": clockOutTime, "work_hours": workHours}
	if input.Latitude != 0 || input.Longitude != 0 {
		updates["latitude_out"] = input.Latitude
		updates["longitude_out"] = input.Longitude
	}
	res := database.DB.Model(&models.Attendance{}).
		Where("id = ? AND clock_out_time IS NULL", attendance.ID).Updates(updates)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Absen pulang belum tercatat. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Anda sudah absen pulang hari ini."})
		return
	}
	database.DB.First(&attendance, attendance.ID)

	// Format work hours for display (e.g., "8.5 jam")
	hoursDisplay := strconv.FormatFloat(workHours, 'f', 2, 64)

	c.JSON(http.StatusOK, gin.H{
		"message":    "Absen pulang berhasil.",
		"data":       attendance,
		"work_hours": hoursDisplay,
	})
}

// GetTodayAttendance returns today's attendance record for the logged-in user
func GetTodayAttendance(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	// Get today's start and end time
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	endOfDay := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 999999999, now.Location())

	var attendance models.Attendance
	result := database.DB.Where("user_id = ? AND clock_in_time BETWEEN ? AND ?", userID, startOfDay, endOfDay).
		// Same ordering as ClockOut, so the screen and the action agree on which
		// row is "today's" when a duplicate exists.
		Order("clock_out_time IS NULL DESC").
		Order("clock_in_time DESC").First(&attendance)

	if result.Error != nil {
		// No attendance record for today
		c.JSON(http.StatusOK, gin.H{
			"data":    nil,
			"message": "Anda belum absen masuk hari ini.",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": attendance,
	})
}

// Attendance history page bounds.
const (
	historyDefaultLimit = 50
	historyMaxLimit     = 200
)

// historyPage turns the raw query values into a bounded page. GORM reads a
// limit of -1 as "no limit", so ?limit=-1 used to return every row at once,
// and any large number was taken as asked.
func historyPage(limit, offset string) (int, int) {
	l, err := strconv.Atoi(limit)
	if err != nil || l < 1 {
		l = historyDefaultLimit
	}
	if l > historyMaxLimit {
		l = historyMaxLimit
	}
	o, err := strconv.Atoi(offset)
	if err != nil || o < 0 {
		o = 0
	}
	return l, o
}

// GetMyAttendanceHistory returns all attendance records for the logged-in employee
func GetMyAttendanceHistory(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	// Optional query parameters for filtering
	limit := c.DefaultQuery("limit", "50")
	offset := c.DefaultQuery("offset", "0")

	limitInt, offsetInt := historyPage(limit, offset)

	var attendances []models.Attendance
	var total int64

	// Get total count
	database.DB.Model(&models.Attendance{}).Where("user_id = ?", userID).Count(&total)

	// Get records with preload of related office
	result := database.DB.
		Preload("ApprovedOffice").
		Where("user_id = ?", userID).
		Order("clock_in_time DESC").
		Limit(limitInt).
		Offset(offsetInt).
		Find(&attendances)

	if result.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Riwayat absensi tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":   attendances,
		"total":  total,
		"limit":  limitInt,
		"offset": offsetInt,
	})
}
