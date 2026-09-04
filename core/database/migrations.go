package database

// Schema changes GORM's AutoMigrate cannot express: stored generated columns,
// unique indexes over expressions, and data backfills.
//
// Steps are appended, never reordered or edited once shipped — a deployed
// database has already run the earlier ones. Every step must be idempotent,
// because RunMigrations executes on every boot.

import (
	"log"

	"gorm.io/gorm"
)

// migration is one named, idempotent DDL or backfill step.
type migration struct {
	name string
	run  func(*gorm.DB) error
}

var migrations = []migration{}

func isMySQL(db *gorm.DB) bool {
	return db != nil && db.Dialector != nil && db.Dialector.Name() == "mysql"
}

// RunMigrations applies every registered step in order. Non-MySQL dialects
// (the sqlite test suite) are skipped wholesale: every step below is
// MySQL-specific DDL.
//
// A failing step logs and the run continues, matching how AutoMigrate failures
// are handled here — the gateway should still start and serve what it can.
func RunMigrations() {
	if !isMySQL(DB) {
		log.Println("Migrations: non-MySQL dialect, skipping")
		return
	}
	for _, m := range migrations {
		if err := m.run(DB); err != nil {
			log.Printf("Migration %q failed: %v", m.name, err)
			continue
		}
		log.Printf("Migration %q ok", m.name)
	}
}

// hasColumn reports whether a column already exists, so a step can no-op.
func hasColumn(db *gorm.DB, table, column string) bool {
	var n int64
	db.Raw(`SELECT COUNT(*) FROM information_schema.columns
	        WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`,
		table, column).Scan(&n)
	return n > 0
}

// hasIndex reports whether an index already exists, so a step can no-op.
func hasIndex(db *gorm.DB, table, index string) bool {
	var n int64
	db.Raw(`SELECT COUNT(*) FROM information_schema.statistics
	        WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?`,
		table, index).Scan(&n)
	return n > 0
}
