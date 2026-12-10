package handlers

import (
	"net/http"
	"time"

	"handayani-core/auth"
	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

type RegisterInput struct {
	Username string `json:"username" binding:"required"`
	FullName string `json:"full_name"`
	// min=6, as CreateEmployee binds and UpdateEmployee enforces: this endpoint
	// accepted a one-character password.
	Password string `json:"password" binding:"required,min=6"`
	Role     string `json:"role" binding:"omitempty,oneof=employee manager instructor"` // optional, defaults to employee if empty.
}

type LoginInput struct {
	Username   string `json:"username" binding:"required"`
	Password   string `json:"password" binding:"required"`
	RememberMe bool   `json:"remember_me"` // If true, session lasts 7 days
}

// staffLoginLimiter caps FAILED staff logins per client IP. Without it the
// password was the only defence on an endpoint that can mint a manager token,
// and nothing stopped a script trying passwords as fast as bcrypt answers.
// Only failures are charged (see attemptLimiter.blocked), so an office full of
// staff behind one NAT address can still sign in.
var staffLoginLimiter = newAttemptLimiter(15*time.Minute, 20)

// dummyPasswordHash is compared against when the username does not exist, so
// a miss costs the same bcrypt time as a wrong password and the response time
// does not reveal which usernames are real.
var dummyPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("handayani-no-such-user"), bcrypt.DefaultCost)

func Login(c *gin.Context) {
	ip := c.ClientIP()
	if staffLoginLimiter.blocked(ip) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Terlalu banyak percobaan masuk. Coba lagi dalam 15 menit."})
		return
	}

	var input LoginInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	var user models.User
	if result := database.DB.Where("username = ?", input.Username).First(&user); result.Error != nil {
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(input.Password))
		staffLoginLimiter.fail(ip)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nama pengguna atau kata sandi tidak cocok. Periksa keduanya, lalu coba lagi."})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(input.Password)); err != nil {
		staffLoginLimiter.fail(ip)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nama pengguna atau kata sandi tidak cocok. Periksa keduanya, lalu coba lagi."})
		return
	}

	// Determine session duration
	var durationHours int
	if input.RememberMe {
		durationHours = 168 // 7 days (remember me)
	} else {
		durationHours = GetSessionDurationHours() // Use system setting
	}

	token, err := auth.GenerateToken(user.ID, user.Role, durationHours)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Anda belum bisa masuk karena ada gangguan di server. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":          token,
		"id":             user.ID,
		"role":           user.Role,
		"full_name":      user.FullName,
		"username":       user.Username,
		"is_super_admin": user.IsSuperAdmin,
		"office_id":      user.OfficeID,
	})
}

func CreateUser(c *gin.Context) {
	var input RegisterInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Akun belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	// Force role to employee for now, or respect input if needed.
	// The requirement is "Add Employee", so we default to employee.
	user := models.User{
		Username:     input.Username,
		FullName:     input.FullName,
		PasswordHash: string(hashedPassword),
		Role:         "employee",
	}

	if result := database.DB.Create(&user); result.Error != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Akun belum tersimpan. Nama pengguna ini mungkin sudah dipakai. Coba nama pengguna lain."})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "Akun karyawan sudah dibuat.", "user": user})
}
