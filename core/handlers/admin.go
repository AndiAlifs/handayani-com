package handlers

import (
	"fmt"
	"net/http"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func GetAllRecords(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	// Get current manager
	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	var attendances []models.Attendance

	if manager.IsSuperAdmin {
		// Super admin can see all attendance records
		if result := database.DB.Preload("User").Order("clock_in_time DESC").Find(&attendances); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data absensi tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	} else {
		// Regular manager: only see attendance from employees in their assigned offices
		var officeIDs []uint
		if err := database.DB.Model(&models.ManagerOffice{}).
			Where("manager_id = ?", userID).
			Pluck("office_id", &officeIDs).Error; err != nil {
			answerManagerScopeReadError(c, err)
			return
		}

		if len(officeIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"data": []models.Attendance{}})
			return
		}

		// Get user IDs from assigned offices
		var userIDs []uint
		if err := database.DB.Model(&models.User{}).
			Where("office_id IN ?", officeIDs).
			Pluck("id", &userIDs).Error; err != nil {
			answerManagerScopeReadError(c, err)
			return
		}

		if len(userIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"data": []models.Attendance{}})
			return
		}

		if result := database.DB.Preload("User").Where("user_id IN ?", userIDs).Order("clock_in_time DESC").Find(&attendances); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data absensi tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": attendances})
}

func GetAllLeaveRequests(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	// Get current manager
	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	var leaves []models.LeaveRequest

	if manager.IsSuperAdmin {
		// Super admin can see all leave requests
		if result := database.DB.Preload("User").Order("created_at DESC").Find(&leaves); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data pengajuan cuti tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	} else {
		// Regular manager: only see leave requests from employees in their assigned offices
		var officeIDs []uint
		if err := database.DB.Model(&models.ManagerOffice{}).
			Where("manager_id = ?", userID).
			Pluck("office_id", &officeIDs).Error; err != nil {
			answerManagerScopeReadError(c, err)
			return
		}

		if len(officeIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"data": []models.LeaveRequest{}})
			return
		}

		// Get user IDs from assigned offices
		var userIDs []uint
		if err := database.DB.Model(&models.User{}).
			Where("office_id IN ?", officeIDs).
			Pluck("id", &userIDs).Error; err != nil {
			answerManagerScopeReadError(c, err)
			return
		}

		if len(userIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"data": []models.LeaveRequest{}})
			return
		}

		// Not their own: a manager cannot decide it (decidesOwnRequest).
		if result := database.DB.Preload("User").Where("user_id IN ? AND user_id <> ?", userIDs, userID).Order("created_at DESC").Find(&leaves); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data pengajuan cuti tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	}

	// Create response with user data included
	type LeaveResponse struct {
		ID        uint      `json:"id"`
		UserID    uint      `json:"user_id"`
		StartDate time.Time `json:"start_date"`
		EndDate   time.Time `json:"end_date"`
		Reason    string    `json:"reason"`
		Status    string    `json:"status"`
		// When it was submitted: the approval screen orders and dates by it.
		CreatedAt time.Time `json:"created_at"`
		User      struct {
			ID       uint   `json:"id"`
			Username string `json:"username"`
			FullName string `json:"full_name"`
		} `json:"user"`
	}

	response := make([]LeaveResponse, 0, len(leaves))
	for _, leave := range leaves {
		lr := LeaveResponse{
			ID:        leave.ID,
			UserID:    leave.UserID,
			StartDate: leave.StartDate,
			EndDate:   leave.EndDate,
			Reason:    leave.Reason,
			Status:    leave.Status,
			CreatedAt: leave.CreatedAt,
		}
		lr.User.ID = leave.User.ID
		lr.User.Username = leave.User.Username
		lr.User.FullName = leave.User.FullName
		response = append(response, lr)
	}

	c.JSON(http.StatusOK, gin.H{"data": response})
}

type UpdateLeaveInput struct {
	Status string `json:"status" binding:"required,oneof=approved rejected"`
}

func UpdateLeaveStatus(c *gin.Context) {
	userID := c.MustGet("userID").(uint)
	id, ok := idParam(c)
	if !ok {
		return
	}
	var input UpdateLeaveInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	var leave models.LeaveRequest
	if result := database.DB.First(&leave, id); result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Pengajuan cuti tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Only act on leave for a user this manager scopes (prevents cross-office IDOR).
	var leaveUser models.User
	if err := database.DB.First(&leaveUser, leave.UserID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Pengajuan cuti tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if !managerScopesUser(userID, manager, leaveUser) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Anda hanya bisa memutuskan cuti karyawan di kantor Anda."})
		return
	}
	if decidesOwnRequest(userID, manager, leave.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": ownRequestError})
		return
	}

	// Only pending requests can transition (mirrors UpdateClockInStatus).
	if leave.Status != "pending" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pengajuan cuti ini sudah diputuskan, jadi tidak bisa diubah lagi."})
		return
	}

	// Conditional on still being pending, and only the status column: two
	// managers deciding the same request at once used to both pass the check
	// above, and the later write silently replaced the first decision.
	res := database.DB.Model(&models.LeaveRequest{}).
		Where("id = ? AND status = ?", leave.ID, "pending").
		Update("status", input.Status)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Keputusan cuti belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Pengajuan cuti ini sudah diputuskan. Muat ulang halaman."})
		return
	}
	leave.Status = input.Status

	c.JSON(http.StatusOK, gin.H{"message": "Status cuti sudah diperbarui.", "data": leave})
}

func GetAllEmployees(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	// Get current manager
	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	var users []models.User

	// Super admin can see all users
	if manager.IsSuperAdmin {
		if result := database.DB.Preload("Office").Find(&users); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data karyawan tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	} else {
		// Regular manager: only see employees from their assigned offices
		var officeIDs []uint
		if err := database.DB.Model(&models.ManagerOffice{}).
			Where("manager_id = ?", userID).
			Pluck("office_id", &officeIDs).Error; err != nil {
			answerManagerScopeReadError(c, err)
			return
		}

		if len(officeIDs) == 0 {
			// No offices assigned, return empty list
			c.JSON(http.StatusOK, gin.H{"data": []models.User{}})
			return
		}

		if result := database.DB.Preload("Office").Where("office_id IN ?", officeIDs).Find(&users); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data karyawan tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": users})
}

type CreateEmployeeInput struct {
	Username string `json:"username" binding:"required"`
	FullName string `json:"full_name"`
	Password string `json:"password" binding:"required,min=6"`
	Role     string `json:"role" binding:"required,oneof=employee manager instructor"`
	OfficeID *uint  `json:"office_id"`
}

func CreateEmployee(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	var input CreateEmployeeInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	var msg string
	if input.Username, input.FullName, msg = cleanEmployeeNames(input.Username, input.FullName); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	if input.Username == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Username wajib diisi."})
		return
	}

	// Check if username already exists
	var existingUser models.User
	if result := database.DB.Where("username = ?", input.Username).First(&existingUser); result.Error == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "Username ini sudah dipakai. Pilih username lain."})
		return
	}

	// Get the manager to check their offices
	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	// Minting a manager is a role grant, so it follows UpdateEmployee's rule:
	// super admins only. Otherwise a regular manager who may not promote
	// anyone could simply create a second manager account instead.
	if input.Role == "manager" && !manager.IsSuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Hanya super admin yang bisa membuat akun manajer."})
		return
	}

	// Determine which office to assign the employee to
	var officeID *uint
	if input.OfficeID != nil {
		// Validate that the manager has access to this office (or is super admin)
		if manager.IsSuperAdmin {
			// Super admin can assign to any office
			var office models.OfficeLocation
			if err := database.DB.Where("id = ? AND is_active = ?", *input.OfficeID, true).First(&office).Error; err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Kantor tidak ditemukan. Muat ulang halaman, lalu pilih kantor lagi."})
				return
			}
			officeID = input.OfficeID
		} else {
			// Regular manager must be assigned to this office
			var count int64
			database.DB.Model(&models.ManagerOffice{}).Where("manager_id = ? AND office_id = ?", userID, *input.OfficeID).Count(&count)
			if count == 0 {
				c.JSON(http.StatusForbidden, gin.H{"error": "Anda hanya bisa menempatkan karyawan di kantor yang Anda kelola."})
				return
			}
			officeID = input.OfficeID
		}
	} else {
		// Auto-assign to manager's first office
		var managerOffice models.ManagerOffice
		if err := database.DB.Where("manager_id = ?", userID).First(&managerOffice).Error; err == nil {
			officeID = &managerOffice.OfficeID
		}
	}

	// Hash password
	hashedPassword, err := hashPassword(input.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Karyawan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	user := models.User{
		Username:     input.Username,
		FullName:     input.FullName,
		PasswordHash: hashedPassword,
		Role:         input.Role,
		OfficeID:     officeID,
	}

	if result := database.DB.Create(&user); result.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Karyawan belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	// Preload office for response
	database.DB.Preload("Office").First(&user, user.ID)

	c.JSON(http.StatusCreated, gin.H{"message": "Karyawan sudah ditambahkan.", "data": user})
}

type UpdateEmployeeInput struct {
	Username string `json:"username"`
	FullName string `json:"full_name"`
	Password string `json:"password"`
	Role     string `json:"role" binding:"omitempty,oneof=employee manager instructor"`
	OfficeID *uint  `json:"office_id"`
}

func UpdateEmployee(c *gin.Context) {
	userID := c.MustGet("userID").(uint)
	id, ok := idParam(c)
	if !ok {
		return
	}
	var input UpdateEmployeeInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	// Blank still means "unchanged" for both, as before; only what is sent is
	// trimmed and checked.
	var msg string
	if input.Username, input.FullName, msg = cleanEmployeeNames(input.Username, input.FullName); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	// Get the manager to check permissions
	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	var user models.User
	if result := database.DB.First(&user, id); result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Only act on a user the manager actually scopes (prevents cross-office IDOR).
	// A manager's own account is exempt, as the next check already allows: a
	// manager with no office of their own (admin2, admin_kendari) was refused
	// here when editing themselves. Self-editing cannot widen anything — a
	// role change needs a super admin and an office change needs an office
	// the manager is assigned, both checked below.
	if user.ID != userID && !managerScopesUser(userID, manager, user) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Anda hanya bisa mengelola karyawan di kantor Anda."})
		return
	}

	// Another manager's account is a super admin's to manage, as DeleteEmployee
	// already holds. Office scoping alone let a manager who shares an office
	// set a fellow manager's (or a super admin's) password and sign in as them
	// — and so also sidestep CreateEmployee's super-admin-only manager rule.
	if (user.Role == "manager" || user.IsSuperAdmin) && !manager.IsSuperAdmin && user.ID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "Hanya super admin yang bisa mengubah akun manajer lain."})
		return
	}

	// Only the columns this request changes. A full-row Save wrote back every
	// column read above, so a WhatsApp number saved on the instructor screen,
	// or a manager's own minimum work hours, set in between was reverted.
	updates := map[string]interface{}{}

	// Update username if provided
	if input.Username != "" {
		// Check if new username already exists
		var existingUser models.User
		if result := database.DB.Where("username = ? AND id != ?", input.Username, id).First(&existingUser); result.Error == nil {
			c.JSON(http.StatusConflict, gin.H{"error": "Username ini sudah dipakai. Pilih username lain."})
			return
		}
		updates["username"] = input.Username
	}

	// Update full name if provided
	if input.FullName != "" {
		updates["full_name"] = input.FullName
	}

	// Update password if provided — held to the same minimum as create, which
	// binds min=6; a reset could otherwise set a one-character password.
	if input.Password != "" {
		if len(input.Password) < 6 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Kata sandi minimal 6 karakter."})
			return
		}
		hashedPassword, err := hashPassword(input.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan data karyawan belum tersimpan. Coba lagi sebentar lagi."})
			return
		}
		updates["password_hash"] = hashedPassword
	}

	// Update role if provided — only super admins may change a user's role, so a
	// regular manager cannot escalate anyone (including themselves) to manager.
	if input.Role != "" && input.Role != user.Role {
		if !manager.IsSuperAdmin {
			c.JSON(http.StatusForbidden, gin.H{"error": "Hanya super admin yang bisa mengubah peran pengguna."})
			return
		}
		updates["role"] = input.Role
		// Super admin is a kind of manager. Left set on a demoted account it
		// survived silently, and promoting them back to manager later handed
		// back full super-admin power nobody had granted again.
		if input.Role != "manager" {
			updates["is_super_admin"] = false
		}
	}

	// Update office_id if provided
	if input.OfficeID != nil {
		if manager.IsSuperAdmin {
			// Super admin can assign to any office
			var office models.OfficeLocation
			if err := database.DB.Where("id = ? AND is_active = ?", *input.OfficeID, true).First(&office).Error; err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Kantor tidak ditemukan. Muat ulang halaman, lalu pilih kantor lagi."})
				return
			}
			updates["office_id"] = *input.OfficeID
		} else {
			// Regular manager must be assigned to this office
			var count int64
			database.DB.Model(&models.ManagerOffice{}).Where("manager_id = ? AND office_id = ?", userID, *input.OfficeID).Count(&count)
			if count == 0 {
				c.JSON(http.StatusForbidden, gin.H{"error": "Anda hanya bisa menempatkan karyawan di kantor yang Anda kelola."})
				return
			}
			updates["office_id"] = *input.OfficeID
		}
	}

	if len(updates) > 0 {
		if result := database.DB.Model(&models.User{}).Where("id = ?", user.ID).Updates(updates); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan data karyawan belum tersimpan. Coba lagi sebentar lagi."})
			return
		}
	}

	// Preload office for response
	database.DB.Preload("Office").First(&user, user.ID)

	c.JSON(http.StatusOK, gin.H{"message": "Data karyawan sudah diperbarui.", "data": user})
}

func DeleteEmployee(c *gin.Context) {
	userID := c.MustGet("userID").(uint)
	id, ok := idParam(c)
	if !ok {
		return
	}

	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	var user models.User
	if result := database.DB.First(&user, id); result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Karyawan tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Prevent deleting managers/super admins through this endpoint
	if user.Role == "manager" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Akun manajer tidak bisa dihapus."})
		return
	}

	// Only act on a user the manager actually scopes (prevents cross-office IDOR).
	// A manager's own account is exempt, as the next check already allows: a
	// manager with no office of their own (admin2, admin_kendari) was refused
	// here when editing themselves. Self-editing cannot widen anything — a
	// role change needs a super admin and an office change needs an office
	// the manager is assigned, both checked below.
	if user.ID != userID && !managerScopesUser(userID, manager, user) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Anda hanya bisa menghapus karyawan di kantor Anda."})
		return
	}

	// An instructor takes DeleteInstructor's checks and cleanup. The SPA sends
	// instructors there already, but this endpoint took them too and skipped
	// both: no check for students or teaching history, and the profile,
	// schedule and course rows left behind.
	if user.Role == "instructor" {
		if deleteInstructorAccount(c, user) {
			c.JSON(http.StatusOK, gin.H{"message": "Karyawan sudah dihapus."})
		}
		return
	}

	// One transaction for the user and everything that refers to them. Run
	// through DB.Transaction rather than Begin/Commit: the commit's own error
	// was ignored, so a commit that failed still answered "deleted".
	failMsg := "Karyawan belum terhapus. Coba lagi sebentar lagi."
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		steps := []struct {
			msg string
			run func() error
		}{
			{"Karyawan belum terhapus karena riwayat absensinya tidak bisa dihapus. Coba lagi sebentar lagi.", func() error {
				return tx.Where("user_id = ?", user.ID).Delete(&models.Attendance{}).Error
			}},
			{"Karyawan belum terhapus karena riwayat cutinya tidak bisa dihapus. Coba lagi sebentar lagi.", func() error {
				return tx.Where("user_id = ?", user.ID).Delete(&models.LeaveRequest{}).Error
			}},
			// In case the role was changed from manager.
			{"Karyawan belum terhapus karena penugasan kantornya tidak bisa dilepas. Coba lagi sebentar lagi.", func() error {
				return tx.Where("manager_id = ?", user.ID).Delete(&models.ManagerOffice{}).Error
			}},
			{"Karyawan belum terhapus karena data penggajiannya tidak bisa dihapus. Coba lagi sebentar lagi.", func() error {
				return deletePayrollRows(tx, user.ID)
			}},
			{"Karyawan belum terhapus. Coba lagi sebentar lagi.", func() error { return tx.Delete(&user).Error }},
		}
		for _, step := range steps {
			if err := step.run(); err != nil {
				failMsg = step.msg
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": failMsg})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Karyawan sudah dihapus."})
}

// managerScopesUser reports whether the acting manager may manage the target
// user: super admins can manage anyone; a regular manager only users assigned
// to one of their offices. Mirrors the office-scoping used by the list handlers.
// decidesOwnRequest is a regular manager acting on their own leave request
// or clock-in. A manager may be given an office (a branch head is staff
// there too) and manage that same office, so their own requests reached
// their own approval list, and they could approve their own leave or their
// own clock-in from outside the radius. The super admin has nobody above
// them, so theirs stay theirs to decide.
func decidesOwnRequest(managerID uint, manager models.User, ownerID uint) bool {
	return !manager.IsSuperAdmin && ownerID == managerID
}

const ownRequestError = "Pengajuan Anda sendiri harus diputuskan oleh manajer lain."

func managerScopesUser(managerID uint, manager models.User, target models.User) bool {
	if manager.IsSuperAdmin {
		return true
	}
	if target.OfficeID == nil {
		return false
	}
	var count int64
	database.DB.Model(&models.ManagerOffice{}).
		Where("manager_id = ? AND office_id = ?", managerID, *target.OfficeID).
		Count(&count)
	return count > 0
}

// Helper function to hash password (reused from auth.go)
func hashPassword(password string) (string, error) {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hashedPassword), nil
}

type EmployeeDailyStatus struct {
	UserID          uint       `json:"user_id"`
	FullName        string     `json:"full_name"`
	Username        string     `json:"username"`
	Status          string     `json:"status"` // "present_ontime", "present_late", "present_outside", "on_leave", "absent"
	ClockInTime     *time.Time `json:"clock_in_time,omitempty"`
	ClockOutTime    *time.Time `json:"clock_out_time,omitempty"`
	WorkHours       *float64   `json:"work_hours,omitempty"`
	WorkHoursStatus string     `json:"work_hours_status"`
	MinutesLate     int        `json:"minutes_late,omitempty"`
	LeaveReason     string     `json:"leave_reason,omitempty"`
	LeaveStatus     string     `json:"leave_status,omitempty"`
}

func getWorkHoursStatus(workHours *float64, minimumHours float64) string {
	if workHours == nil {
		return "-"
	}
	if minimumHours <= 0 {
		minimumHours = 8 // fallback default
	}
	if *workHours >= minimumHours {
		return "Terpenuhi"
	}
	kurang := minimumHours - *workHours
	if kurang == float64(int(kurang)) {
		return fmt.Sprintf("Tidak Terpenuhi (Kurang %.0f jam)", kurang)
	}
	return fmt.Sprintf("Tidak Terpenuhi (Kurang %.1f jam)", kurang)
}

func GetDailyAttendanceDashboard(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	// Get current manager
	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	// Get employees based on manager's permissions
	var users []models.User
	if manager.IsSuperAdmin {
		// Super admin can see all employees
		if result := database.DB.Find(&users); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data karyawan tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	} else {
		// Regular manager: only see employees from their assigned offices
		var officeIDs []uint
		if err := database.DB.Model(&models.ManagerOffice{}).
			Where("manager_id = ?", userID).
			Pluck("office_id", &officeIDs).Error; err != nil {
			answerManagerScopeReadError(c, err)
			return
		}

		if len(officeIDs) == 0 {
			// No offices assigned, return empty dashboard
			c.JSON(http.StatusOK, gin.H{"data": []EmployeeDailyStatus{}, "summary": map[string]int{
				"total": 0, "present_ontime": 0, "present_late": 0, "present_outside": 0, "on_leave": 0, "absent": 0,
			}})
			return
		}

		if result := database.DB.Where("office_id IN ?", officeIDs).Find(&users); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Data karyawan tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	}

	// Get today's date range
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	endOfDay := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 999999999, now.Location())

	// Get all today's attendance records
	var attendances []models.Attendance
	database.DB.Where("clock_in_time BETWEEN ? AND ?", startOfDay, endOfDay).Find(&attendances)

	// Create map for quick lookup
	attendanceMap := make(map[uint]models.Attendance)
	for _, att := range attendances {
		attendanceMap[att.UserID] = att
	}

	// Get all today's approved leave requests (pending/rejected must not count
	// as on-leave on the dashboard).
	var leaves []models.LeaveRequest
	database.DB.Where("status = ? AND ? BETWEEN start_date AND end_date", "approved", startOfDay).Find(&leaves)

	// Create map for leave lookup
	leaveMap := make(map[uint]models.LeaveRequest)
	for _, leave := range leaves {
		leaveMap[leave.UserID] = leave
	}

	// Build status for each employee
	var dailyStatus []EmployeeDailyStatus
	var summary = map[string]int{
		"total":          len(users),
		"present_ontime": 0,
		"present_late":   0,
		// Clocked in outside every office radius. ClockIn records these with
		// no office and never judges their lateness, so they are neither "on
		// time" nor "late": counting them as on time showed someone who
		// clocked in from home at 11:00 as punctual.
		"present_outside": 0,
		"on_leave":        0,
		"absent":          0,
	}

	for _, user := range users {
		status := EmployeeDailyStatus{
			UserID:   user.ID,
			FullName: user.FullName,
			Username: user.Username,
		}

		// Check if on leave
		if leave, hasLeave := leaveMap[user.ID]; hasLeave {
			status.Status = "on_leave"
			status.LeaveReason = leave.Reason
			status.LeaveStatus = leave.Status
			summary["on_leave"]++
		} else if att, hasAttendance := attendanceMap[user.ID]; hasAttendance {
			// Has clocked in. Instructors clock in with no office by design.
			switch {
			case att.ApprovedOfficeID == nil && user.Role != "instructor":
				status.Status = "present_outside"
				summary["present_outside"]++
			case att.IsLate:
				status.Status = "present_late"
				status.MinutesLate = att.MinutesLate
				summary["present_late"]++
			default:
				status.Status = "present_ontime"
				summary["present_ontime"]++
			}
			status.ClockInTime = &att.ClockInTime
			status.ClockOutTime = att.ClockOutTime
			status.WorkHours = att.WorkHours
			status.WorkHoursStatus = getWorkHoursStatus(att.WorkHours, manager.MinimumWorkHours)
		} else {
			// No attendance and no leave
			status.Status = "absent"
			summary["absent"]++
		}

		dailyStatus = append(dailyStatus, status)
	}

	minHours := manager.MinimumWorkHours
	if minHours <= 0 {
		minHours = 8
	}

	c.JSON(http.StatusOK, gin.H{
		"data":               dailyStatus,
		"summary":            summary,
		"minimum_work_hours": minHours,
	})
}

func GetPendingClockIns(c *gin.Context) {
	userID := c.MustGet("userID").(uint)

	// Get current manager
	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	var attendances []models.Attendance

	if manager.IsSuperAdmin {
		// Super admin can see all pending clock-ins
		if result := database.DB.Preload("User").Where("status = ?", "pending").Order("clock_in_time DESC").Find(&attendances); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Daftar absen masuk yang menunggu persetujuan tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	} else {
		// Regular manager: only see pending clock-ins from employees in their assigned offices
		var officeIDs []uint
		if err := database.DB.Model(&models.ManagerOffice{}).
			Where("manager_id = ?", userID).
			Pluck("office_id", &officeIDs).Error; err != nil {
			answerManagerScopeReadError(c, err)
			return
		}

		if len(officeIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"data": []models.Attendance{}})
			return
		}

		// Get user IDs from assigned offices
		var userIDs []uint
		if err := database.DB.Model(&models.User{}).
			Where("office_id IN ?", officeIDs).
			Pluck("id", &userIDs).Error; err != nil {
			answerManagerScopeReadError(c, err)
			return
		}

		if len(userIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"data": []models.Attendance{}})
			return
		}

		// Not their own: a manager cannot decide it (decidesOwnRequest).
		if result := database.DB.Preload("User").Where("status = ? AND user_id IN ? AND user_id <> ?", "pending", userIDs, userID).Order("clock_in_time DESC").Find(&attendances); result.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Daftar absen masuk yang menunggu persetujuan tidak bisa dimuat. Coba lagi sebentar lagi."})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": attendances})
}

type UpdateClockInStatusInput struct {
	Status string `json:"status" binding:"required,oneof=approved rejected"`
}

func UpdateClockInStatus(c *gin.Context) {
	userID := c.MustGet("userID").(uint)
	id, ok := idParam(c)
	if !ok {
		return
	}
	var input UpdateClockInStatusInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var manager models.User
	if err := database.DB.First(&manager, userID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return
	}

	var attendance models.Attendance
	if result := database.DB.First(&attendance, id); result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Data absen masuk tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Only decide clock-ins for a user this manager scopes, as UpdateLeaveStatus
	// does. GetPendingClockIns already lists only those, but the id in the URL
	// is the client's to choose.
	var attendanceUser models.User
	if err := database.DB.First(&attendanceUser, attendance.UserID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Data absen masuk tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if !managerScopesUser(userID, manager, attendanceUser) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Anda hanya bisa memutuskan absensi karyawan di kantor Anda."})
		return
	}
	if decidesOwnRequest(userID, manager, attendance.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": ownRequestError})
		return
	}

	if attendance.Status != "pending" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Absen masuk ini sudah diputuskan, jadi tidak bisa diubah lagi."})
		return
	}

	// Only the status column, and only while it is still pending. A full-row
	// Save wrote back the clock_out_time read above, so an employee clocking
	// out while the manager decided lost their clock-out; and a second
	// manager's decision silently replaced the first.
	res := database.DB.Model(&models.Attendance{}).
		Where("id = ? AND status = ?", attendance.ID, "pending").
		Update("status", input.Status)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Keputusan absen masuk belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Absen masuk ini sudah diputuskan. Muat ulang halaman."})
		return
	}
	database.DB.First(&attendance, attendance.ID)

	c.JSON(http.StatusOK, gin.H{"message": "Status absen masuk sudah diperbarui.", "data": attendance})
}
