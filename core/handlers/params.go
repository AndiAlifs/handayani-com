package handlers

import (
	"net/http"
	"strconv"

	"handayani-core/database"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// idParam reads the ":id" route parameter as a positive number, answering 404
// and returning false when it is not one.
//
// Every id from a URL goes through this (or parseID) before it reaches a
// query. GORM treats a non-numeric string passed as an inline condition —
// First(&x, id), Delete(&x, id) — as raw SQL, so "/learning-plans/1 OR 1=1"
// used to run "WHERE 1 OR 1=1"; on the student portal's file download that
// was reachable by anyone holding an unlocked student link.
func idParam(c *gin.Context) (uint, bool) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Data tidak ditemukan"})
	}
	return id, ok
}

// parseID is idParam without the response: a positive decimal id, or false.
func parseID(s string) (uint, bool) {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n == 0 {
		return 0, false
	}
	return uint(n), true
}

// firstByIDParam loads the row whose primary key is the ":id" parameter into
// dest. A non-numeric id reads as gorm.ErrRecordNotFound, so callers keep
// their own 404.
func firstByIDParam(c *gin.Context, dest interface{}) *gorm.DB {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return notFoundDB()
	}
	return database.DB.First(dest, id)
}

// deleteByIDParam deletes the row of model whose primary key is ":id". A
// non-numeric id deletes nothing and reads as gorm.ErrRecordNotFound.
func deleteByIDParam(c *gin.Context, model interface{}) *gorm.DB {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return notFoundDB()
	}
	return database.DB.Delete(model, id)
}

// notFoundDB is a result carrying gorm.ErrRecordNotFound and nothing else.
func notFoundDB() *gorm.DB {
	db := database.DB.Session(&gorm.Session{NewDB: true})
	_ = db.AddError(gorm.ErrRecordNotFound)
	return db
}
