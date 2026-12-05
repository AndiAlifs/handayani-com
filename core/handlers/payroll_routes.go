package handlers

import (
	"net/http"

	"handayani-core/auth"
	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

// RegisterPayrollRoutes wires the super-admin-gated payroll endpoints onto the root
// engine (mirrors the CRM group in main.go). Called from main().
func RegisterPayrollRoutes(r *gin.Engine) {
	g := r.Group("/api/payroll")
	// Super admins only. These rows hold every employee's NIK, NPWP, bank
	// account and salary, and nothing here is scoped to the caller's offices
	// the way the employee screens are — so a manager of one branch could
	// read and rewrite the whole company's payroll data.
	g.Use(auth.AuthMiddleware(), auth.ManagerMiddleware(), superAdminMiddleware())
	{
		g.GET("/employees", ListEmployeeProfiles)
		g.POST("/employees", CreateEmployeeProfile)
		g.PUT("/employees/:id", UpdateEmployeeProfile)
		g.DELETE("/employees/:id", DeleteEmployeeProfile)

		g.GET("/employees/:id/compensation", ListEmployeeCompensations)
		g.POST("/employees/:id/compensation", UpsertEmployeeCompensation)

		g.GET("/components", ListPayComponents)
		g.POST("/components", CreatePayComponent)
		g.PUT("/components/:id", UpdatePayComponent)
		g.DELETE("/components/:id", DeletePayComponent)

		g.GET("/employees/:id/components", ListEmployeeComponents)
		g.POST("/employees/:id/components", AssignEmployeeComponent)
		g.DELETE("/employee-components/:id", DeleteEmployeeComponent)
	}
}

// superAdminMiddleware admits only a manager whose account is a super admin.
// Read from the database, not the token: the flag is not a JWT claim, and a
// revoked super admin must lose access at once.
func superAdminMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, _ := c.Get("userID")
		var user models.User
		if err := database.DB.Select("id, role, is_super_admin").
			Where("id = ?", userID).First(&user).Error; err != nil ||
			user.Role != "manager" || !user.IsSuperAdmin {
			c.JSON(http.StatusForbidden, gin.H{"error": "Hanya super admin yang dapat mengakses data penggajian"})
			c.Abort()
			return
		}
		c.Next()
	}
}
