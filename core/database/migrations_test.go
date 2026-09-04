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

// Every shipped step must be safe to re-run: RunMigrations executes on every
// boot. This asserts each step is named and runnable, which is what makes a
// failure legible in the log.
func TestMigrationsAreNamedAndNonEmpty(t *testing.T) {
	if len(migrations) == 0 {
		t.Fatal("expected registered migrations")
	}
	seen := map[string]bool{}
	for i, m := range migrations {
		if m.name == "" {
			t.Errorf("migration %d has no name", i)
		}
		if seen[m.name] {
			t.Errorf("duplicate migration name %q", m.name)
		}
		seen[m.name] = true
		if m.run == nil {
			t.Errorf("migration %q has no run func", m.name)
		}
	}
}
