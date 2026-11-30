package seed

import (
	_ "embed"
	"fmt"
	"log"

	"handayani-core/database"

	"gorm.io/gorm"
)

// The content tables (courses, mechanisms, students_crm, sessions) used to be
// filled by backend/seed.sql at database creation. They are seeded here now,
// table pair by table pair and only while empty, so a database holding real
// rows (or data imported from the old MySQL) is never touched.

//go:embed content_catalog.sql
var contentCatalogSQL string

//go:embed content_demo.sql
var contentDemoSQL string

// SeedCatalog fills the course catalogue and the administrative requirements
// — what the landing page and the RAG sync serve. SeedDemoContent fills the
// demo CRM leads and training sessions. Postgres only: the files are Postgres
// SQL, and the sqlite test suite seeds its own rows.
func SeedCatalog() {
	if onPostgres() {
		seedContentFile("catalogue", contentCatalogSQL, "courses", "mechanisms")
	}
}

func SeedDemoContent() {
	if onPostgres() {
		seedContentFile("demo CRM and sessions", contentDemoSQL, "students_crm", "sessions")
	}
}

func onPostgres() bool {
	return database.DB != nil && database.DB.Dialector.Name() == "postgres"
}

// seedContentFile runs body when every one of tables is empty, then moves each
// table's identity sequence past the explicit ids the file inserted — without
// that, the next row created from the dashboard would collide with id 1.
func seedContentFile(label, body string, tables ...string) {
	for _, t := range tables {
		var n int64
		if err := database.DB.Raw(fmt.Sprintf("SELECT COUNT(*) FROM %s", t)).Scan(&n).Error; err != nil {
			log.Printf("Seed %s skipped: counting %s: %v", label, t, err)
			return
		}
		if n > 0 {
			log.Printf("Seed %s skipped: %s already has rows", label, t)
			return
		}
	}
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(body).Error; err != nil {
			return err
		}
		for _, t := range tables {
			if err := tx.Exec(fmt.Sprintf(
				"SELECT setval(pg_get_serial_sequence('%s', 'id'), COALESCE((SELECT MAX(id) FROM %s), 0) + 1, false)",
				t, t)).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("Seed %s failed: %v", label, err)
		return
	}
	log.Printf("Seeded %s", label)
}
