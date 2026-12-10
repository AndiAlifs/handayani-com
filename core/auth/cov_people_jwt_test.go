package auth

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

// pplServe runs one request through mw and, when mw lets it through, a final
// handler that echoes what the middleware put on the context.
func pplServe(t *testing.T, mw gin.HandlerFunc, header string, preset map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/x", func(c *gin.Context) {
		for k, v := range preset {
			c.Set(k, v)
		}
		c.Next()
	}, mw, func(c *gin.Context) {
		uid, _ := c.Get("userID")
		role, _ := c.Get("role")
		c.JSON(http.StatusOK, gin.H{"userID": uid, "role": role})
	})
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func pplBody(t *testing.T, w *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("not JSON (%d): %s", w.Code, w.Body.String())
	}
	return out
}

// A token minted by GenerateToken carries the user and role, expires after the
// requested hours, and a non-positive duration falls back to 24 hours.
func TestPplGenerateTokenClaimsAndDefaultDuration(t *testing.T) {
	t.Setenv("JWT_SECRET", "ppl-secret")
	for _, tc := range []struct {
		hours int
		want  time.Duration
	}{{3, 3 * time.Hour}, {0, 24 * time.Hour}, {-5, 24 * time.Hour}} {
		tok, err := GenerateToken(42, "manager", tc.hours)
		if err != nil {
			t.Fatal(err)
		}
		claims := &Claims{}
		if _, err := jwt.ParseWithClaims(tok, claims, func(*jwt.Token) (interface{}, error) {
			return []byte("ppl-secret"), nil
		}); err != nil {
			t.Fatalf("hours=%d: token does not verify with the secret: %v", tc.hours, err)
		}
		if claims.UserID != 42 || claims.Role != "manager" {
			t.Errorf("hours=%d: claims = %+v", tc.hours, claims)
		}
		left := time.Until(claims.ExpiresAt.Time)
		if left > tc.want || left < tc.want-time.Minute {
			t.Errorf("hours=%d: expires in %v, want ~%v", tc.hours, left, tc.want)
		}
	}
}

// With no JWT_SECRET the key is empty (there is deliberately no compiled-in
// fallback) and a warning is logged once; signing and verifying still agree.
func TestPplEmptySecretWarnsAndStaysConsistent(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	// The warning fires once per process; start from a fresh Once so a
	// repeated run (-count=N) sees it too.
	warnSecretOnce = sync.Once{}
	var buf bytes.Buffer
	prevOut := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prevOut) })

	tok, err := GenerateToken(7, "employee", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "JWT_SECRET is not set") {
		t.Errorf("no warning logged for an empty JWT_SECRET; log: %q", buf.String())
	}
	if string(secret()) != "" {
		t.Fatalf("secret() = %q with JWT_SECRET unset", secret())
	}
	w := pplServe(t, AuthMiddleware(), "Bearer "+tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("token signed with the empty key was rejected: %d %s", w.Code, w.Body.String())
	}
}

func TestPplAuthMiddleware(t *testing.T) {
	t.Setenv("JWT_SECRET", "ppl-secret")
	good, _ := GenerateToken(9, "instructor", 1)

	t.Run("missing header", func(t *testing.T) {
		w := pplServe(t, AuthMiddleware(), "", nil)
		if w.Code != http.StatusUnauthorized || pplBody(t, w)["error"] != "Silakan masuk dulu untuk membuka fitur ini." {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	})
	t.Run("valid token sets user and role", func(t *testing.T) {
		w := pplServe(t, AuthMiddleware(), "Bearer "+good, nil)
		body := pplBody(t, w)
		if w.Code != http.StatusOK || body["userID"] != float64(9) || body["role"] != "instructor" {
			t.Fatalf("%d %v", w.Code, body)
		}
	})
	t.Run("garbage token", func(t *testing.T) {
		w := pplServe(t, AuthMiddleware(), "Bearer not.a.jwt", nil)
		if w.Code != http.StatusUnauthorized || pplBody(t, w)["error"] != "Waktu masuk Anda sudah habis. Silakan masuk lagi." {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	})
	t.Run("signed with another key", func(t *testing.T) {
		forged, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{UserID: 1, Role: "manager",
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).
			SignedString([]byte("someone-else"))
		if w := pplServe(t, AuthMiddleware(), "Bearer "+forged, nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("forged manager token accepted: %d", w.Code)
		}
	})
	t.Run("alg none is refused", func(t *testing.T) {
		none, err := jwt.NewWithClaims(jwt.SigningMethodNone, &Claims{UserID: 1, Role: "manager",
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).
			SignedString(jwt.UnsafeAllowNoneSignatureType)
		if err != nil {
			t.Fatal(err)
		}
		if w := pplServe(t, AuthMiddleware(), "Bearer "+none, nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("unsigned token accepted: %d", w.Code)
		}
	})
	t.Run("expired", func(t *testing.T) {
		old, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{UserID: 9, Role: "instructor",
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute))}}).
			SignedString([]byte("ppl-secret"))
		if w := pplServe(t, AuthMiddleware(), "Bearer "+old, nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("expired token accepted: %d", w.Code)
		}
	})
}

// Each role gate admits exactly its own role, and refuses a request with no
// role on the context at all.
func TestPplRoleMiddlewares(t *testing.T) {
	cases := []struct {
		name   string
		mw     gin.HandlerFunc
		admit  string
		errMsg string
	}{
		{"manager", ManagerMiddleware(), "manager", "Fitur ini hanya untuk manajer."},
		{"instructor", InstructorMiddleware(), "instructor", "Fitur ini hanya untuk instruktur."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if w := pplServe(t, tc.mw, "", map[string]interface{}{"role": tc.admit}); w.Code != http.StatusOK {
				t.Errorf("%s refused: %d", tc.admit, w.Code)
			}
			for _, role := range []string{"employee", "manager", "instructor"} {
				if role == tc.admit {
					continue
				}
				w := pplServe(t, tc.mw, "", map[string]interface{}{"role": role})
				if w.Code != http.StatusForbidden || pplBody(t, w)["error"] != tc.errMsg {
					t.Errorf("%s admitted or wrong error: %d %s", role, w.Code, w.Body.String())
				}
			}
			if w := pplServe(t, tc.mw, "", nil); w.Code != http.StatusForbidden {
				t.Errorf("no role on context: %d, want 403", w.Code)
			}
		})
	}
}

func TestPplRolesMiddlewareAdmitsListedRolesOnly(t *testing.T) {
	mw := RolesMiddleware("manager", "instructor")
	for role, want := range map[string]int{
		"manager":    http.StatusOK,
		"instructor": http.StatusOK,
		"employee":   http.StatusForbidden,
		"":           http.StatusForbidden,
	} {
		if w := pplServe(t, mw, "", map[string]interface{}{"role": role}); w.Code != want {
			t.Errorf("role %q: %d, want %d", role, w.Code, want)
		}
	}
	if w := pplServe(t, mw, "", nil); w.Code != http.StatusForbidden {
		t.Errorf("no role on the context: %d, want 403", w.Code)
	}
}
