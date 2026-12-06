package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// AuthMiddleware hands the token's expiry to the handler, so a stream can end
// there.
func TestPass27AuthMiddlewareExposesTheTokenExpiry(t *testing.T) {
	t.Setenv("JWT_SECRET", "pass27-secret")
	tok, err := GenerateToken(5, "manager", 2)
	if err != nil {
		t.Fatal(err)
	}
	var got interface{}
	r := gin.New()
	r.GET("/x", AuthMiddleware(), func(c *gin.Context) {
		got, _ = c.Get(TokenExpiresAtKey)
		c.Status(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d", w.Code)
	}
	at, ok := got.(time.Time)
	if !ok {
		t.Fatalf("expiry not set: %#v", got)
	}
	if d := time.Until(at); d < 119*time.Minute || d > 121*time.Minute {
		t.Fatalf("expiry %v from now, want about 2h", d)
	}
}
