package database

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// The runner must be a safe no-op on non-MySQL dialects: every step is
// MySQL-specific DDL (stored generated columns), and the test suite runs sqlite.
func TestRunMigrationsSkipsNonMySQL(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	prev := DB
	DB = db
	defer func() { DB = prev }()

	if isMySQL(db) {
		t.Fatal("sqlite must not be detected as MySQL")
	}
	// Must not panic and must not error out the process.
	RunMigrations()
	RunMigrations() // idempotent: a second run is also a no-op
}
