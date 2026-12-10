package handlers

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

type LeaveInput struct {
	StartDate string `json:"start_date" binding:"required"` // Format YYYY-MM-DD
	EndDate   string `json:"end_date" binding:"required"`   // Format YYYY-MM-DD
	Reason    string `json:"reason" binding:"required"`
}

// maxLeaveReasonRunes matches the textarea's maxlength on the Cuti screen.
const maxLeaveReasonRunes = 1000

func CreateLeaveRequest(c *gin.Context) {
	var input LeaveInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	userID := c.MustGet("userID").(uint)

	// Parse dates
	layout := "2006-01-02"
	start, err := time.Parse(layout, input.StartDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal mulai cuti tidak terbaca. Pilih tanggalnya lagi."})
		return
	}
	end, err1 := time.Parse(layout, input.EndDate)
	if err1 != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal selesai cuti tidak terbaca. Pilih tanggalnya lagi."})
		return
	}

	if end.Before(start) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal selesai cuti tidak boleh sebelum tanggal mulai."})
		return
	}

	// "required" accepts a reason of only spaces, which reached the manager
	// as an empty cell, and set no upper bound at all on a text column.
	input.Reason = strings.TrimSpace(input.Reason)
	if input.Reason == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Isi alasan cuti."})
		return
	}
	if utf8.RuneCountInString(input.Reason) > maxLeaveReasonRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Alasan cuti paling banyak 1.000 karakter."})
		return
	}

	// Reject a request that overlaps an existing pending/approved leave for the
	// same user (two ranges overlap iff start <= otherEnd AND end >= otherStart).
	var overlap int64
	database.DB.Model(&models.LeaveRequest{}).
		Where("user_id = ? AND status IN ? AND start_date <= ? AND end_date >= ?",
			userID, []string{"pending", "approved"}, end, start).
		Count(&overlap)
	if overlap > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Anda sudah punya pengajuan cuti di tanggal ini. Pilih tanggal lain."})
		return
	}

	leave := models.LeaveRequest{
		UserID:    userID,
		StartDate: start,
		EndDate:   end,
		Reason:    input.Reason,
		Status:    "pending",
	}

	if result := database.DB.Create(&leave); result.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Pengajuan cuti belum terkirim. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "Pengajuan cuti sudah dikirim.", "data": leave})
}

// GetTodayLeave returns today's leave status for the logged-in user
func GetTodayLeave(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	// Get today's date
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	var leave models.LeaveRequest
	// Find an APPROVED leave request where today falls between start and end —
	// a pending/rejected request must not show the user as on leave.
	result := database.DB.Where("user_id = ? AND status = ? AND ? BETWEEN start_date AND end_date", userID, "approved", today).First(&leave)

	if result.Error != nil {
		// No leave request for today
		c.JSON(http.StatusOK, gin.H{
			"data":    nil,
			"message": "Anda tidak sedang cuti hari ini.",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": leave,
	})
}

// GetMyLeaveHistory returns all leave requests for the logged-in user
func GetMyLeaveHistory(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var leaves []models.LeaveRequest
	result := database.DB.Where("user_id = ?", userID).Order("created_at DESC").Find(&leaves)

	if result.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Riwayat cuti tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": leaves,
	})
}
