package database

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// pplStubConnect replaces Connect's opener and fatal exit for one test, and
// returns the DSNs it was asked to open.
func pplStubConnect(t *testing.T, open func(dsn string) (*gorm.DB, error)) *[]string {
	t.Helper()
	var dsns []string
	prevOpen, prevFatal, prevDB := openDB, fatalf, DB
	openDB = func(dsn string) (*gorm.DB, error) {
		dsns = append(dsns, dsn)
		return open(dsn)
	}
	fatalf = func(format string, v ...interface{}) { panic(fmt.Sprintf(format, v...)) }
	t.Cleanup(func() { openDB, fatalf, DB = prevOpen, prevFatal, prevDB })
	return &dsns
}

func pplClearDBEnv(t *testing.T) {
	for _, k := range []string{"DB_USER", "DB_PASSWORD", "DB_HOST", "DB_PORT", "DB_NAME", "DB_SSLMODE", "DATABASE_URL"} {
		t.Setenv(k, "")
	}
}

func pplSqliteOpener(string) (*gorm.DB, error) {
	return gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
}

// With nothing configured, Connect dials the local development database, in
// the WITA session time zone, and does not migrate (Migrate does, locked).
func TestPplConnectDefaults(t *testing.T) {
	pplClearDBEnv(t)
	buf := pplCaptureLog(t)
	dsns := pplStubConnect(t, pplSqliteOpener)

	Connect()

	want := "host=127.0.0.1 port=5432 user=handayani password=password dbname=handayani sslmode=disable TimeZone=Asia/Makassar"
	if len(*dsns) != 1 || (*dsns)[0] != want {
		t.Fatalf("dialled %v, want %q", *dsns, want)
	}
	if DB == nil {
		t.Fatal("DB was not set")
	}
	if DB.Migrator().HasTable("users") {
		t.Error("Connect migrated; that is Migrate's job")
	}
	if !strings.Contains(buf.String(), "Database connection established") {
		t.Errorf("log: %q", buf.String())
	}
}

// Each DB_* variable replaces its default, and DATABASE_URL replaces the whole
// assembled string, gaining the session TimeZone when it has none.
func TestPplConnectHonoursEnvironment(t *testing.T) {
	pplClearDBEnv(t)
	pplCaptureLog(t)
	t.Setenv("DB_USER", "app")
	t.Setenv("DB_PASSWORD", "s3cret")
	t.Setenv("DB_HOST", "postgres-rw")
	t.Setenv("DB_PORT", "5433")
	t.Setenv("DB_NAME", "kb")
	t.Setenv("DB_SSLMODE", "require")
	dsns := pplStubConnect(t, pplSqliteOpener)
	Connect()
	if want := "host=postgres-rw port=5433 user=app password=s3cret dbname=kb sslmode=require TimeZone=Asia/Makassar"; (*dsns)[0] != want {
		t.Errorf("dialled %q, want %q", (*dsns)[0], want)
	}

	t.Setenv("DATABASE_URL", "postgresql://app:pw@postgres-rw:5432/kb?sslmode=disable")
	Connect()
	if want := "postgresql://app:pw@postgres-rw:5432/kb?sslmode=disable&TimeZone=Asia%2FMakassar"; (*dsns)[1] != want {
		t.Errorf("DATABASE_URL dialled as %q, want %q", (*dsns)[1], want)
	}
}

func TestPplWithTimeZone(t *testing.T) {
	cases := map[string]string{
		"postgres://u@h/db":                       "postgres://u@h/db?TimeZone=Asia%2FMakassar",
		"postgres://u@h/db?sslmode=disable":       "postgres://u@h/db?sslmode=disable&TimeZone=Asia%2FMakassar",
		"host=h dbname=db":                        "host=h dbname=db TimeZone=Asia/Makassar",
		"host=h TimeZone=UTC":                     "host=h TimeZone=UTC",
		"postgres://u@h/db?timezone=Asia/Jakarta": "postgres://u@h/db?timezone=Asia/Jakarta",
	}
	for in, want := range cases {
		if got := withTimeZone(in); got != want {
			t.Errorf("withTimeZone(%q) = %q, want %q", in, got, want)
		}
	}
}

// A database that cannot be reached stops the process: nothing here works
// without it, and limping on would just fail every request.
func TestPplConnectFailureIsFatal(t *testing.T) {
	pplClearDBEnv(t)
	pplCaptureLog(t)
	pplStubConnect(t, func(string) (*gorm.DB, error) { return nil, errors.New("dial tcp: connection refused") })

	defer func() {
		r := recover()
		if msg, _ := r.(string); !strings.Contains(msg, "Failed to connect to database: dial tcp: connection refused") {
			t.Fatalf("fatal message = %v", r)
		}
	}()
	Connect()
	t.Fatal("Connect returned after the connection failed")
}

// The real opener hands the DSN to pgx. A malformed one is refused while
// parsing, before any dial, so this needs no database.
func TestPplRealOpenerRejectsMalformedDSN(t *testing.T) {
	db, err := openDB("this is not a dsn")
	if err == nil {
		t.Fatalf("a malformed DSN opened: db=%v", db)
	}
	if !strings.Contains(err.Error(), "cannot parse") {
		t.Errorf("error = %v, want the driver's DSN parse error", err)
	}
}
