package handlers

import (
	"net/http"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

func GetOfficeLocation(c *gin.Context) {
	var office models.OfficeLocation
	result := database.DB.First(&office)

	if result.Error != nil {
		// No office location set yet
		c.JSON(http.StatusOK, gin.H{"data": nil, "message": "Lokasi kantor belum diatur."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": office})
}

// SetOfficeLocation (POST /api/admin/office-location) is gone. It rewrote
// the lowest-id office for any manager, with no office scoping and none of
// validateOffice's checks, and no screen called it — office edits go
// through UpdateOffice on the Kantor screen.
