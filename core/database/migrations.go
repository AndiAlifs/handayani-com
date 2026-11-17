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
	{
		name: "backfill whats_app_message_logs contact identity",
		run: func(db *gorm.DB) error {
			// Messages logged before contact_type existed carry only a phone
			// number, so the log reads as a wall of digits. Resolve them the
			// same way ResolveContact does — students, then staff (role as the
			// type), then CRM leads — matching both stored phone formats.
			if !hasColumn(db, "whats_app_message_logs", "contact_type") {
				return nil // AutoMigrate has not added the column yet
			}

			// 'unknown' is a CANDIDATE, not a final answer. Two reasons: a
			// number messaged before that person was registered resolves once
			// they are, and — the case that bit here — a step that fails for an
			// unrelated reason (a wrong column name, a table not yet loaded)
			// must not permanently seal rows it never actually examined.
			const unresolved = `(contact_type IS NULL OR contact_type = '' OR contact_type = 'unknown')`

			var pending int64
			if err := db.Raw(`SELECT COUNT(*) FROM whats_app_message_logs WHERE ` +
				unresolved).Scan(&pending).Error; err != nil {
				return err
			}
			if pending == 0 {
				return nil
			}

			// phone_number is stored bare; students/users may hold either
			// "62…" or the local "0…" form, so match on both.
			steps := []struct{ label, sql string }{
				{"students", `UPDATE whats_app_message_logs l
					JOIN students s
					  ON s.whats_app = l.phone_number
					  OR s.whats_app = CONCAT('0', SUBSTRING(l.phone_number, 3))
					  OR CONCAT('62', SUBSTRING(s.whats_app, 2)) = l.phone_number
					SET l.contact_type = 'student', l.contact_name = s.name, l.contact_id = s.id
					WHERE ` + unresolved + ` AND l.phone_number <> '' AND s.whats_app <> ''`},
				// Column is whats_app, GORM's mapping of User.WhatsApp — the
				// json tag "whatsapp" is NOT a column and matched nothing.
				{"users", `UPDATE whats_app_message_logs l
					JOIN users u
					  ON u.whats_app = l.phone_number
					  OR u.whats_app = CONCAT('0', SUBSTRING(l.phone_number, 3))
					  OR CONCAT('62', SUBSTRING(u.whats_app, 2)) = l.phone_number
					SET l.contact_type = u.role,
					    l.contact_name = IF(u.full_name = '' OR u.full_name IS NULL, u.username, u.full_name),
					    l.contact_id = u.id
					WHERE ` + unresolved + ` AND l.phone_number <> '' AND u.whats_app <> ''`},
				{"students_crm", `UPDATE whats_app_message_logs l
					JOIN students_crm c
					  ON c.phone = l.phone_number
					  OR c.phone = CONCAT('0', SUBSTRING(l.phone_number, 3))
					  OR CONCAT('62', SUBSTRING(c.phone, 2)) = l.phone_number
					SET l.contact_type = 'lead', l.contact_name = c.name, l.contact_id = c.id
					WHERE ` + unresolved + ` AND l.phone_number <> '' AND c.phone <> ''`},
			}

			allRan := true
			var resolved int64
			for _, step := range steps {
				res := db.Exec(step.sql)
				if res.Error != nil {
					// students_crm lives in backend/schema.sql and may be absent
					// on a partially loaded database, so one step failing must
					// not abort the rest.
					allRan = false
					log.Printf("Migration: contact backfill against %s skipped: %v", step.label, res.Error)
					continue
				}
				resolved += res.RowsAffected
			}

			// Only seal the leftovers once every step actually ran. Sealing
			// after a failure is what previously marked rows 'unknown' that no
			// query had looked at.
			if allRan {
				if err := db.Exec(`UPDATE whats_app_message_logs
					SET contact_type = 'unknown'
					WHERE contact_type IS NULL OR contact_type = ''`).Error; err != nil {
					return err
				}
			}
			if resolved > 0 {
				log.Printf("Migration: named %d of %d unresolved logged message(s)", resolved, pending)
			}
			return nil
		},
	},
	{
		name: "add courses.duration_value and courses.image_name",
		run: func(db *gorm.DB) error {
			// The `courses` table's DDL belongs to backend/schema.sql (the AI
			// service reads it), so it is deliberately absent from
			// AutoMigrate — which is why these two columns need a step here
			// rather than arriving with the model.
			//
			// Adding columns is safe for the Python side: rag.py projects
			// explicit column names rather than SELECT *, so it ignores them.
			//
			// The two columns are added independently, and the backfill is
			// guarded on there being rows left to fill rather than on the
			// column being new. An earlier version chained them, so when the
			// backfill failed it took image_name down with it AND could never
			// retry — duration_value existed by then, so the next boot skipped
			// the whole block.
			if !hasColumn(db, "courses", "duration_value") {
				if err := db.Exec(`ALTER TABLE courses
					ADD COLUMN duration_value INT NOT NULL DEFAULT 0`).Error; err != nil {
					return err
				}
			}
			if !hasColumn(db, "courses", "image_name") {
				if err := db.Exec(`ALTER TABLE courses
					ADD COLUMN image_name VARCHAR(128) NOT NULL DEFAULT ''`).Error; err != nil {
					return err
				}
			}

			// Recover the number from the legacy free-text duration
			// ("10 Pertemuan", "3 Bulan") so existing rows open in the course
			// form with their value filled in rather than blank. Rows with no
			// leading integer stay at 0, which the form reads as "not yet
			// re-entered".
			//
			// REGEXP_SUBSTR, not CAST(duration AS UNSIGNED): under strict mode
			// MySQL rejects casting '10 Pertemuan' outright ("Truncated
			// incorrect INTEGER value") rather than taking the leading digits,
			// which is what failed the first time this shipped. Extracting the
			// digits first makes the cast exact.
			const pending = `SELECT COUNT(*) FROM courses
				WHERE duration_value = 0 AND duration REGEXP '^[0-9]+'`
			var todo int64
			if err := db.Raw(pending).Scan(&todo).Error; err != nil {
				return err
			}
			if todo == 0 {
				return nil
			}
			if err := db.Exec(`UPDATE courses
				SET duration_value = CAST(REGEXP_SUBSTR(duration, '^[0-9]+') AS UNSIGNED)
				WHERE duration_value = 0 AND duration REGEXP '^[0-9]+'`).Error; err != nil {
				return err
			}
			log.Printf("Migration: recovered duration_value for %d course(s)", todo)
			return nil
		},
	},
	{
		name: "learning_plans: scheduled_date at local midnight",
		run: func(db *gorm.DB) error {
			// Admin-booked lessons used to parse their YYYY-MM-DD as UTC,
			// which the loc=Local DSN stored as 07:00 (WIB) or 08:00 (WITA) on
			// the right day. Every "from this day" range that began at local
			// midnight then treated midnight-stamped and hour-stamped lessons
			// differently — the bulk clash check missed a lesson that way.
			// handlers.parseLessonDate writes local midnight now; this brings
			// the rows written before it into line. DATE() keeps the stored
			// (local) calendar day, so nothing moves to another date.
			//
			// Compared against its own DATE() rather than TIME() <> '00:00:00':
			// on this DATETIME(3) column TIME() yields '00:00:00.000', which
			// MySQL compared as text and so matched every row, every boot.
			res := db.Exec(`UPDATE learning_plans
				SET scheduled_date = DATE(scheduled_date)
				WHERE scheduled_date <> DATE(scheduled_date)`)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected > 0 {
				log.Printf("Migration: moved %d lesson date(s) to local midnight", res.RowsAffected)
			}
			return nil
		},
	},
	{
		name: "add students_crm.source",
		run: func(db *gorm.DB) error {
			// students_crm's DDL belongs to backend/schema.sql, so the column
			// needs a step here for databases created before it existed.
			// Existing rows were all added by staff, which the default says.
			if hasColumn(db, "students_crm", "source") {
				return nil
			}
			return db.Exec(`ALTER TABLE students_crm
				ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT 'manual' AFTER notes`).Error
		},
	},
	{
		name: "notification templates: quota unit placeholder",
		run: func(db *gorm.DB) error {
			// The session-finished and low-quota templates used to hardcode
			// "jam" after the balance. UpdateNotification persists the shipped
			// default the first time a manager so much as toggles one on, so
			// installs that had enabled either still hold that text and would
			// keep telling a meetings-based student their balance is in hours.
			//
			// Rewritten in place, custom wording included: " jam" straight
			// after {sisa_kuota} can only ever have been the unit, and
			// {satuan_kuota} still renders "jam" for an hours-based student.
			res := db.Exec(`UPDATE notification_schedules
				SET template_text = REPLACE(template_text, '{sisa_kuota} jam', '{sisa_kuota} {satuan_kuota}')
				WHERE template_text LIKE '%{sisa_kuota} jam%'`)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected > 0 {
				log.Printf("Migration: added {satuan_kuota} to %d notification template(s)", res.RowsAffected)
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
