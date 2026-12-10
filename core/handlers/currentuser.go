package handlers

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// The middleware trusts the token alone, so a handler's read of the signed-in
// user's own row is the first time anything checks that the account exists.
// Only a missing row means it does not: 401, which the SPA's interceptor
// treats as signed out (it clears the token and opens the login page).
//
// Any other error is a failed read. Answering it 401 too signed people out
// whenever the database stuttered, an employee in the middle of clocking in
// among them; 503 leaves the session alone and the screen shows its error.
const currentUserUnavailableText = "Data belum bisa dimuat. Coba lagi sebentar lagi."

func answerCurrentUserReadError(c *gin.Context, err error, notFoundText string) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": notFoundText})
		return
	}
	log.Printf("reading the signed-in user failed: %v", err)
	c.JSON(http.StatusServiceUnavailable, gin.H{"error": currentUserUnavailableText})
}

// managerScopeReadFailedText answers a failed read of which offices, or which
// of their staff, a manager covers. Those reads decide what the manager is
// shown; ignoring their error answered an empty list, so an attendance report
// or approval queue read as "nothing here" when it had not been read at all.
const managerScopeReadFailedText = "Data kantor Anda tidak bisa dimuat. Coba lagi sebentar lagi."

func answerManagerScopeReadError(c *gin.Context, err error) {
	log.Printf("reading a manager's office scope failed: %v", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": managerScopeReadFailedText})
}
