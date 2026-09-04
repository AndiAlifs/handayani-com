package database

// Schema changes GORM's AutoMigrate cannot express: stored generated columns,
// unique indexes over expressions, and data backfills.
//
// Steps are appended, never reordered or edited once shipped — a deployed
// database has already run the earlier ones. Every step must be idempotent,
// because RunMigrations executes on every boot.

import (
	"log"

	"handayani-core/utils"

	"gorm.io/gorm"
)

// migration is one named, idempotent DDL or backfill step.
type migration struct {
	name string
	run  func(*gorm.DB) error
}

var migrations = []migration{
	{
		name: "backfill student public_token and qr_code",
		run: func(db *gorm.DB) error {
			type row struct{ ID uint }
			var rows []row
			if err := db.Raw(
				`SELECT id FROM students WHERE public_token IS NULL OR qr_code IS NULL`,
			).Scan(&rows).Error; err != nil {
				return err
			}
			for _, r := range rows {
				// Retry on the unique-index violation rather than pre-checking:
				// the index is the authority, and a collision is rare enough
				// that a few attempts beat a SELECT per row.
				for attempt := 0; attempt < 5; attempt++ {
					tok, err := utils.NewPublicToken()
					if err != nil {
						return err
					}
					code, err := utils.NewQRCode()
					if err != nil {
						return err
					}
					// COALESCE so a value set concurrently is never clobbered,
					// and so re-running never rotates an existing qr_code.
					err = db.Exec(
						`UPDATE students SET public_token = COALESCE(public_token, ?),
						 qr_code = COALESCE(qr_code, ?) WHERE id = ?`,
						tok, code, r.ID).Error
					if err == nil {
						break
					}
					if attempt == 4 {
						return err
					}
				}
			}
			return nil
		},
	},
	{
		name: "one open session per instructor",
		run: func(db *gorm.DB) error {
			// MySQL has no partial indexes. A stored generated column that is
			// NULL for closed or soft-deleted rows gives the same guarantee,
			// because a unique index permits many NULLs. deleted_at MUST be in
			// the expression: StudentSession soft-deletes via InstructorBase,
			// and a soft-deleted open row would otherwise hold the slot forever.
			if !hasColumn(db, "student_sessions", "open_instructor_id") {
				if err := db.Exec(`ALTER TABLE student_sessions
					ADD COLUMN open_instructor_id BIGINT UNSIGNED
					GENERATED ALWAYS AS (IF(check_out_time IS NULL AND deleted_at IS NULL, instructor_id, NULL)) STORED`).Error; err != nil {
					return err
				}
			}
			if !hasIndex(db, "student_sessions", "uniq_open_session_per_instructor") {
				// Pre-existing duplicate open sessions would make the index
				// creation fail. Close all but the newest per instructor with
				// zero deduction — nobody can attest to what those taught.
				if err := db.Exec(`UPDATE student_sessions s
					JOIN (
						SELECT instructor_id, MAX(id) AS keep_id
						FROM student_sessions
						WHERE check_out_time IS NULL AND deleted_at IS NULL
						GROUP BY instructor_id
					) k ON k.instructor_id = s.instructor_id
					SET s.check_out_time = s.check_in_time, s.deducted_hours = 0
					WHERE s.check_out_time IS NULL AND s.deleted_at IS NULL
					  AND s.id <> k.keep_id`).Error; err != nil {
					return err
				}
				if err := db.Exec(`ALTER TABLE student_sessions
					ADD UNIQUE KEY uniq_open_session_per_instructor (open_instructor_id)`).Error; err != nil {
					return err
				}
			}
			return nil
		},
	},
}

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
