package database

import (
	"io/fs"
	"os"
	"regexp"
	"testing"

	"handayani-core/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Off Postgres (the sqlite test suite) Migrate is AutoMigrate alone: the SQL
// files are Postgres DDL. It must create the tables and be safe to re-run.
func TestMigrateOnSqliteIsAutoMigrate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	prev := DB
	DB = db
	defer func() { DB = prev }()

	if isPostgres(db) || isPostgres(nil) {
		t.Fatal("sqlite or nil detected as Postgres")
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(&models.User{}, &models.Attendance{}); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	for _, table := range []string{"users", "attendances"} {
		if !db.Migrator().HasTable(table) {
			t.Errorf("table %q was not created", table)
		}
	}
}

// Shipped files are applied in name order and recorded by name, so each must
// carry a unique, zero-padded sequence number.
func TestMigrationFilesAreNumbered(t *testing.T) {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("no embedded migrations (%v)", err)
	}
	pattern := regexp.MustCompile(`^migrations/(\d{4})_[a-z0-9_]+\.sql$`)
	seen := map[string]bool{}
	for _, n := range names {
		m := pattern.FindStringSubmatch(n)
		if m == nil {
			t.Errorf("%s: want migrations/NNNN_lower_snake.sql", n)
			continue
		}
		if seen[m[1]] {
			t.Errorf("sequence %s is used twice", m[1])
		}
		seen[m[1]] = true
	}
}

// Against a real Postgres (opt-in: HANDAYANI_TEST_PG_DSN, a database the test
// may fill): the whole schema builds, a second run is a no-op, and the two
// unique indexes the handlers rely on exist.
func TestMigrateOnRealPostgres(t *testing.T) {
	dsn := os.Getenv("HANDAYANI_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("HANDAYANI_TEST_PG_DSN not set")
	}
	db, err := openDB(withTimeZone(dsn))
	if err != nil {
		t.Fatal(err)
	}
	prev := DB
	DB = db
	defer func() { DB = prev }()

	all := []interface{}{
		&models.User{}, &models.Attendance{}, &models.LeaveRequest{}, &models.OfficeLocation{},
		&models.ManagerOffice{}, &models.SystemSettings{}, &models.Student{}, &models.StudentSession{},
		&models.LearningPlan{},
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(all...); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	for _, idx := range []string{"uniq_attendance_per_day", "uniq_open_session_per_instructor"} {
		var n int64
		db.Raw("SELECT COUNT(*) FROM pg_indexes WHERE indexname = ?", idx).Scan(&n)
		if n != 1 {
			t.Errorf("index %s missing", idx)
		}
	}
}
