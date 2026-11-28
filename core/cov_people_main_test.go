package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/migrator"
	"gorm.io/gorm/schema"
)

// pplEnumSqlite maps MySQL-only column types to text so every model can
// migrate in a sqlite test database.
type pplEnumSqlite struct{ sqlite.Dialector }

func (d pplEnumSqlite) DataTypeOf(field *schema.Field) string {
	t := d.Dialector.DataTypeOf(field)
	if l := strings.ToLower(t); strings.HasPrefix(l, "enum(") || l == "mediumtext" || l == "longtext" {
		return "text"
	}
	return t
}

func (d pplEnumSqlite) Migrator(db *gorm.DB) gorm.Migrator {
	return sqlite.Migrator{Migrator: migrator.Migrator{Config: migrator.Config{
		DB: db, Dialector: d, CreateIndexAfterCreateTable: true,
	}}}
}

func pplOpen(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(pplEnumSqlite{sqlite.Dialector{DSN: ":memory:"}},
		&gorm.Config{Logger: logger.Discard, NowFunc: func() time.Time { return time.Now().Local() }})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// pplMainDB migrates everything main migrates plus the content tables whose
// DDL backend/schema.sql owns, and installs it as database.DB.
func pplMainDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := pplOpen(t)
	all := append(appModels(), &models.Course{}, &models.Mechanism{}, &models.StudentCrm{}, &models.Session{})
	if err := db.AutoMigrate(all...); err != nil {
		t.Fatal(err)
	}
	prev := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = prev })
	return db
}

func pplLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

func pplRequest(r http.Handler, method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// The process must refuse to start without a signing key, since a missing
// one would mean tokens signed with an empty, forgeable key.
func TestPplLoadEnvRequiresJWTSecret(t *testing.T) {
	t.Chdir(t.TempDir()) // no .env here
	t.Setenv("JWT_SECRET", "")
	buf := pplLog(t)
	err := loadEnv()
	if err == nil || !strings.Contains(err.Error(), "JWT_SECRET is required") {
		t.Fatalf("loadEnv() = %v, want the JWT_SECRET error", err)
	}
	if !strings.Contains(buf.String(), "No .env file found") {
		t.Errorf("log: %q", buf.String())
	}
}

// A development .env supplies what the environment lacks, and a missing
// PUBLIC_BASE_URL is a warning, not a refusal.
func TestPplLoadEnvReadsDotEnvAndWarns(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("JWT_SECRET=from-dotenv\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("JWT_SECRET", "x") // registers the restore
	os.Unsetenv("JWT_SECRET")
	t.Setenv("PUBLIC_BASE_URL", "")
	buf := pplLog(t)

	if err := loadEnv(); err != nil {
		t.Fatalf("loadEnv() = %v", err)
	}
	if got := os.Getenv("JWT_SECRET"); got != "from-dotenv" {
		t.Errorf("JWT_SECRET = %q, want the .env value", got)
	}
	if strings.Contains(buf.String(), "No .env file found") || !strings.Contains(buf.String(), "PUBLIC_BASE_URL is unset") {
		t.Errorf("log: %q", buf.String())
	}

	buf.Reset()
	t.Setenv("PUBLIC_BASE_URL", "https://kb.example.test")
	if err := loadEnv(); err != nil || strings.Contains(buf.String(), "PUBLIC_BASE_URL") {
		t.Errorf("configured env: err=%v log=%q", err, buf.String())
	}
}

func TestPplListenPort(t *testing.T) {
	t.Setenv("PORT", "")
	if p := listenPort(); p != "8080" {
		t.Errorf("default port %q, want the 8080 the Angular app expects", p)
	}
	t.Setenv("PORT", "9091")
	if p := listenPort(); p != "9091" {
		t.Errorf("PORT ignored: %q", p)
	}
}

// Every model main migrates creates its table, the student and session tables
// included.
func TestPplAppModelsMigrate(t *testing.T) {
	db := pplOpen(t)
	if err := db.AutoMigrate(appModels()...); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"users", "attendances", "leave_requests", "office_locations",
		"manager_offices", "system_settings", "students", "student_sessions", "learning_plans",
		"employee_profiles", "pay_components", "whats_app_message_logs", "session_feedback",
		"course_categories", "instructor_profiles", "instructor_schedule_slots", "instructor_courses"} {
		if !db.Migrator().HasTable(table) {
			t.Errorf("table %q missing", table)
		}
	}
	// The content tables are deliberately not in the list: their DDL belongs
	// to backend/schema.sql.
	for _, m := range appModels() {
		switch m.(type) {
		case *models.Course, *models.Mechanism, *models.StudentCrm, *models.Session:
			t.Errorf("%T is AutoMigrated, but backend/schema.sql owns its table", m)
		}
	}
}

// The router's wiring: which routes are public, which need a token, and which
// role each group admits.
func TestPplRouterWiring(t *testing.T) {
	db := pplMainDB(t)
	t.Setenv("JWT_SECRET", "ppl-router-secret")
	t.Setenv("TRUSTED_PROXIES", "")
	hash, _ := bcrypt.GenerateFromPassword([]byte("rahasia1"), bcrypt.MinCost)
	for _, u := range []models.User{
		{Username: "boss", Role: "manager", PasswordHash: string(hash)},
		{Username: "staf", Role: "employee", PasswordHash: string(hash)},
		{Username: "guru", Role: "instructor", PasswordHash: string(hash)},
	} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := newRouter()

	login := func(path, user string) string {
		t.Helper()
		w := pplRequest(r, http.MethodPost, path, "", `{"username":"`+user+`","password":"rahasia1"}`, nil)
		var out struct{ Token string }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != http.StatusOK || out.Token == "" {
			t.Fatalf("login %s via %s: %d %s", user, path, w.Code, w.Body.String())
		}
		return out.Token
	}
	manager := login("/api/login", "boss")
	// The SPA's /api/auth/* prefix reaches the same handler.
	employee := login("/api/auth/login", "staf")
	instructor := login("/api/login", "guru")

	cases := []struct {
		name, method, path, token string
		want                      int
	}{
		{"health is public", "GET", "/api/health", "", 200},
		{"catalogue reads are public", "GET", "/api/courses", "", 200},
		{"public instructor roster", "GET", "/api/instructors/schedule/public", "", 200},
		{"own attendance needs a token", "GET", "/api/my-attendance/today", "", 401},
		{"own attendance with a token", "GET", "/api/my-attendance/today", employee, 200},
		{"attendance alias", "GET", "/api/attendance/my-attendance/today", employee, 200},
		{"admin refuses an employee", "GET", "/api/admin/records", employee, 403},
		{"admin admits a manager", "GET", "/api/admin/records", manager, 200},
		{"instructor group refuses a manager", "GET", "/api/instructor/quota-presets", manager, 403},
		{"instructor group admits an instructor", "GET", "/api/instructor/quota-presets", instructor, 200},
		{"materials readable by any staff", "GET", "/api/materials", instructor, 200},
		{"course writes need a token", "POST", "/api/courses", "", 401},
		{"course writes refuse an employee", "POST", "/api/courses", employee, 403},
		{"instructor admin refuses an instructor", "GET", "/api/instructors", instructor, 403},
		{"instructor admin admits a manager", "GET", "/api/instructors", manager, 200},
		{"crm is manager-only", "GET", "/api/crm/students", employee, 403},
		{"sessions need a token", "GET", "/api/sessions", "", 401},
		{"session writes are manager-only", "POST", "/api/sessions", employee, 403},
		{"payroll is registered and gated", "GET", "/api/payroll/components", employee, 403},
		{"payroll admits a manager", "GET", "/api/payroll/components", manager, 200},
		{"whatsapp admin is gated", "GET", "/api/admin/whatsapp/config", employee, 403},
		{"whatsapp config reads for a manager", "GET", "/api/admin/whatsapp/config", manager, 200},
		{"ai settings are gated", "GET", "/api/admin/ai/config", "", 401},
		{"public student page", "GET", "/api/public/students/unknown-token", "", 404},
		{"no public self-registration", "POST", "/api/register", "", 404},
	}
	for _, tc := range cases {
		w := pplRequest(r, tc.method, tc.path, tc.token, "", nil)
		if w.Code != tc.want {
			t.Errorf("%s: %s %s = %d, want %d (%s)", tc.name, tc.method, tc.path, w.Code, tc.want, w.Body.String())
		}
	}

	// CORS admits the Angular dev server and refuses other origins.
	pre := map[string]string{"Origin": "http://localhost:4200", "Access-Control-Request-Method": "POST"}
	w := pplRequest(r, http.MethodOptions, "/api/login", "", "", pre)
	if w.Header().Get("Access-Control-Allow-Origin") != "http://localhost:4200" ||
		w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("preflight from the SPA: %d %v", w.Code, w.Header())
	}
	pre["Origin"] = "https://evil.example"
	if w := pplRequest(r, http.MethodOptions, "/api/login", "", "", pre); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("a foreign origin was allowed: %v", w.Header())
	}
}

// The public group's per-IP budget depends on TRUSTED_PROXIES: unset, every
// request behind one proxy shares the proxy's budget; set, each forwarded
// client gets its own. A bad value is logged and falls back to Gin's default.
func TestPplRouterTrustedProxies(t *testing.T) {
	pplMainDB(t)
	exhaust := func(r http.Handler) (other int) {
		h := map[string]string{"X-Forwarded-For": "203.0.113.7"}
		for i := 0; i < 60; i++ {
			pplRequest(r, http.MethodGet, "/api/public/students/x", "", "", h)
		}
		if w := pplRequest(r, http.MethodGet, "/api/public/students/x", "", "", h); w.Code != http.StatusTooManyRequests {
			t.Fatalf("61st request from one client: %d, want 429", w.Code)
		}
		h["X-Forwarded-For"] = "198.51.100.9"
		return pplRequest(r, http.MethodGet, "/api/public/students/x", "", "", h).Code
	}

	t.Setenv("TRUSTED_PROXIES", "")
	if code := exhaust(newRouter()); code != http.StatusTooManyRequests {
		t.Errorf("untrusted proxy: a second forwarded client got %d, want the shared 429", code)
	}

	t.Setenv("TRUSTED_PROXIES", "192.0.2.0/24")
	if code := exhaust(newRouter()); code != http.StatusNotFound {
		t.Errorf("trusted proxy: a second forwarded client got %d, want its own budget (404 page)", code)
	}

	buf := pplLog(t)
	t.Setenv("TRUSTED_PROXIES", "not-a-cidr")
	newRouter()
	if !strings.Contains(buf.String(), `WARNING: invalid TRUSTED_PROXIES "not-a-cidr"`) {
		t.Errorf("bad TRUSTED_PROXIES not reported: %q", buf.String())
	}
}
