package database

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/migrator"
	"gorm.io/gorm/schema"
)

// pplEnumSqlite is sqlite with the MySQL-only column types (enum(...),
// mediumtext) mapped to text, so models.User can migrate in a test.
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
	for _, k := range []string{"DB_USER", "DB_PASSWORD", "DB_HOST", "DB_PORT", "DB_NAME", "MYSQL_DSN"} {
		t.Setenv(k, "")
	}
}

func pplSqliteOpener(tolerant bool) func(string) (*gorm.DB, error) {
	return func(string) (*gorm.DB, error) {
		var d gorm.Dialector = sqlite.Open(":memory:")
		if tolerant {
			d = pplEnumSqlite{sqlite.Dialector{DSN: ":memory:"}}
		}
		return gorm.Open(d, &gorm.Config{Logger: logger.Discard})
	}
}

// With nothing configured, Connect dials the local development database and
// migrates the three attendance tables it owns.
func TestPplConnectDefaultsAndMigrates(t *testing.T) {
	pplClearDBEnv(t)
	buf := pplCaptureLog(t)
	dsns := pplStubConnect(t, pplSqliteOpener(true))

	Connect()

	want := "root:password@tcp(127.0.0.1:3306)/handayani?charset=utf8mb4&parseTime=True&loc=Local"
	if len(*dsns) != 1 || (*dsns)[0] != want {
		t.Fatalf("dialled %v, want %q", *dsns, want)
	}
	if DB == nil {
		t.Fatal("DB was not set")
	}
	for _, table := range []string{"users", "attendances", "leave_requests"} {
		if !DB.Migrator().HasTable(table) {
			t.Errorf("table %q was not migrated", table)
		}
	}
	if !strings.Contains(buf.String(), "Database connection established") ||
		strings.Contains(buf.String(), "Failed to migrate") {
		t.Errorf("log: %q", buf.String())
	}
}

// Each DB_* variable replaces its default, and MYSQL_DSN replaces the whole
// assembled string.
func TestPplConnectHonoursEnvironment(t *testing.T) {
	pplClearDBEnv(t)
	pplCaptureLog(t)
	t.Setenv("DB_USER", "app")
	t.Setenv("DB_PASSWORD", "s3cret")
	t.Setenv("DB_HOST", "db.internal")
	t.Setenv("DB_PORT", "3307")
	t.Setenv("DB_NAME", "kb")
	dsns := pplStubConnect(t, pplSqliteOpener(true))
	Connect()
	if want := "app:s3cret@tcp(db.internal:3307)/kb?charset=utf8mb4&parseTime=True&loc=Local"; (*dsns)[0] != want {
		t.Errorf("dialled %q, want %q", (*dsns)[0], want)
	}

	t.Setenv("MYSQL_DSN", "custom:dsn@unix(/run/mysqld.sock)/other")
	Connect()
	if (*dsns)[1] != "custom:dsn@unix(/run/mysqld.sock)/other" {
		t.Errorf("MYSQL_DSN was not used verbatim: %q", (*dsns)[1])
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

// The real opener hands the DSN to the MySQL driver. A malformed one is
// refused while parsing, before any dial, so this needs no database.
func TestPplRealOpenerRejectsMalformedDSN(t *testing.T) {
	db, err := openDB("this is not a dsn")
	if err == nil {
		t.Fatalf("a malformed DSN opened: db=%v", db)
	}
	if !strings.Contains(err.Error(), "invalid DSN") {
		t.Errorf("error = %v, want the driver's DSN parse error", err)
	}
}

// A migrate failure is logged, not fatal: the gateway should still start.
func TestPplConnectMigrateFailureIsLogged(t *testing.T) {
	pplClearDBEnv(t)
	buf := pplCaptureLog(t)
	// Plain sqlite rejects users.role's enum(...) type, so AutoMigrate fails.
	pplStubConnect(t, pplSqliteOpener(false))
	Connect()
	if DB == nil {
		t.Fatal("DB was not kept after a migrate failure")
	}
	if !strings.Contains(buf.String(), "Failed to migrate database") {
		t.Errorf("migrate failure not logged: %q", buf.String())
	}
}
