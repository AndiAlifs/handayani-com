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
		name: "one clock-in per user per day",
		run: func(db *gorm.DB) error {
			// Same generated-column trick as the open-session index below.
			// Attendance has no soft-delete, so deleted_at is not part of the
			// expression. This replaces an advisory Count-then-Create check
			// that two rapid requests could both pass.
			if !hasColumn(db, "attendances", "clock_in_date") {
				if err := db.Exec(`ALTER TABLE attendances
					ADD COLUMN clock_in_date DATE
					GENERATED ALWAYS AS (DATE(clock_in_time)) STORED`).Error; err != nil {
					return err
				}
			}
			if !hasIndex(db, "attendances", "uniq_attendance_per_day") {
				// Pre-existing duplicates would make the index creation fail.
				// Deliberately NOT deleted: attendance rows feed payroll, so
				// discarding one is not a migration's call to make. Report
				// them and leave the index off — the advisory check in ClockIn
				// still applies, and a human can decide which row is real.
				var dupes int64
				if err := db.Raw(`SELECT COUNT(*) FROM (
					SELECT user_id FROM attendances
					GROUP BY user_id, DATE(clock_in_time)
					HAVING COUNT(*) > 1
				) d`).Scan(&dupes).Error; err != nil {
					return err
				}
				if dupes > 0 {
					log.Printf("Migration: %d user/day pairs have duplicate attendance rows; "+
						"uniq_attendance_per_day NOT created. Resolve the duplicates "+
						"(they affect payroll) and restart to enforce the constraint.", dupes)
					return nil
				}
				if err := db.Exec(`ALTER TABLE attendances
					ADD UNIQUE KEY uniq_attendance_per_day (user_id, clock_in_date)`).Error; err != nil {
					return err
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
	{
		name: "backfill student_sessions.meeting_number",
		run: func(db *gorm.DB) error {
			// Sessions recorded before meeting numbers existed default to 0,
			// which would render on the student's page as "Pertemuan ke-0" for
			// their entire history. Number them per student in check-in order.
			//
			// Guarded on there being anything to do, so a restart costs one
			// cheap COUNT rather than a full re-numbering — and so a manager
			// who later corrects one row does not get the whole history
			// rewritten underneath them.
			var pending int64
			if err := db.Raw(`SELECT COUNT(*) FROM student_sessions
				WHERE meeting_number = 0 AND deleted_at IS NULL`).Scan(&pending).Error; err != nil {
				return err
			}
			if pending == 0 {
				return nil
			}

			// Ordered by check_in_time then id, matching how the student's
			// history reads. Closed and open sessions are numbered alike: an
			// open one is the meeting currently happening.
			//
			// MySQL 8 window function — the same version the generated columns
			// above already require.
			if err := db.Exec(`UPDATE student_sessions s
				JOIN (
					SELECT id, ROW_NUMBER() OVER (
						PARTITION BY student_id ORDER BY check_in_time, id
					) AS rn
					FROM student_sessions
					WHERE deleted_at IS NULL
				) n ON n.id = s.id
				SET s.meeting_number = n.rn
				WHERE s.deleted_at IS NULL`).Error; err != nil {
				return err
			}
			log.Printf("Migration: numbered %d session(s) that predate meeting numbers", pending)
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
