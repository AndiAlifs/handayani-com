package database

import (
	"crypto/rand"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
)

var pplBoom = errors.New("Error 1146: Table doesn't exist")

// pplZeroThenFail serves ok zero bytes, then fails: lets the public token draw
// succeed and the QR code draw after it fail.
type pplZeroThenFail struct{ ok int }

func (r *pplZeroThenFail) Read(p []byte) (int, error) {
	if r.ok <= 0 {
		return 0, errors.New("entropy source unavailable")
	}
	n := len(p)
	if n > r.ok {
		n = r.ok
	}
	for i := range p[:n] {
		p[i] = 0
	}
	r.ok -= n
	return n, nil
}

func pplRandReader(t *testing.T, ok int) {
	t.Helper()
	prev := rand.Reader
	rand.Reader = &pplZeroThenFail{ok: ok}
	t.Cleanup(func() { rand.Reader = prev })
}

const pplBackfill = "backfill student public_token and qr_code"

func pplStudentsNeedingTokens(ids ...int64) *pplRule {
	rows := make([][]driver.Value, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, []driver.Value{id})
	}
	return &pplRule{match: "SELECT id FROM students WHERE public_token IS NULL", cols: []string{"id"}, rows: rows}
}

// Every student missing a token or code gets one, written with COALESCE so an
// existing value is never rotated — the QR code is permanent.
func TestPplBackfillTokensFillsEachStudent(t *testing.T) {
	db, s := pplMySQL(t, pplStudentsNeedingTokens(4, 9))
	if err := pplStep(t, pplBackfill).run(db); err != nil {
		t.Fatal(err)
	}
	updates := s.callsMatching("UPDATE students SET public_token = COALESCE(public_token, ?)")
	if len(updates) != 2 {
		t.Fatalf("%d updates, want one per student", len(updates))
	}
	for i, want := range []string{"4", "9"} {
		args := updates[i].args
		if len(args) != 3 || len(args[0]) != 22 || len(args[1]) != 8 || args[2] != want {
			t.Errorf("update %d args = %v, want a 22-char token, an 8-char code and id %s", i, args, want)
		}
	}
}

// A unique-index collision is retried with fresh values, up to five attempts;
// the fifth failure is returned rather than swallowed.
func TestPplBackfillTokensRetriesCollisions(t *testing.T) {
	dup := errors.New("Error 1062: Duplicate entry")
	db, s := pplMySQL(t, pplStudentsNeedingTokens(1),
		&pplRule{match: "UPDATE students SET public_token", err: dup, times: 4})
	if err := pplStep(t, pplBackfill).run(db); err != nil {
		t.Fatalf("four collisions then success: %v", err)
	}
	if n := s.ran("UPDATE students SET public_token"); n != 5 {
		t.Errorf("%d attempts, want 5", n)
	}

	db, s = pplMySQL(t, pplStudentsNeedingTokens(1), pplFail("UPDATE students SET public_token", dup))
	if err := pplStep(t, pplBackfill).run(db); !errors.Is(err, dup) {
		t.Fatalf("five collisions returned %v, want the duplicate error", err)
	}
	if n := s.ran("UPDATE students SET public_token"); n != 5 {
		t.Errorf("%d attempts, want 5", n)
	}
}

func TestPplBackfillTokensStopsOnErrors(t *testing.T) {
	t.Run("student read fails", func(t *testing.T) {
		db, s := pplMySQL(t, pplFail("SELECT id FROM students", pplBoom))
		if err := pplStep(t, pplBackfill).run(db); err == nil {
			t.Fatal("read failure was swallowed")
		}
		if s.ran("UPDATE students") != 0 {
			t.Error("updated students after the read failed")
		}
	})
	t.Run("token draw fails", func(t *testing.T) {
		db, s := pplMySQL(t, pplStudentsNeedingTokens(1))
		pplRandReader(t, 0)
		if err := pplStep(t, pplBackfill).run(db); err == nil {
			t.Fatal("an entropy failure was swallowed")
		}
		if s.ran("UPDATE students") != 0 {
			t.Error("wrote a token without randomness")
		}
	})
	t.Run("code draw fails", func(t *testing.T) {
		db, s := pplMySQL(t, pplStudentsNeedingTokens(1))
		pplRandReader(t, 22) // exactly the public token's draws
		if err := pplStep(t, pplBackfill).run(db); err == nil {
			t.Fatal("an entropy failure was swallowed")
		}
		if s.ran("UPDATE students") != 0 {
			t.Error("wrote a token without a code")
		}
	})
}

const pplClockIn = "one clock-in per user per day"

func TestPplClockInIndexStep(t *testing.T) {
	step := pplStep(t, pplClockIn)

	t.Run("already in place", func(t *testing.T) {
		db, s := pplMySQL(t, pplColumn("attendances", "clock_in_date", true),
			pplIndex("attendances", "uniq_attendance_per_day", true))
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("ALTER TABLE") != 0 {
			t.Error("re-ran DDL on a migrated database")
		}
	})
	t.Run("adds column and index", func(t *testing.T) {
		db, s := pplMySQL(t)
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("ADD COLUMN clock_in_date DATE") != 1 || s.ran("ADD UNIQUE KEY uniq_attendance_per_day") != 1 {
			t.Errorf("statements: %+v", s.calls)
		}
	})
	t.Run("column DDL fails", func(t *testing.T) {
		db, s := pplMySQL(t, pplFail("ADD COLUMN clock_in_date", pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("DDL failure swallowed")
		}
		if s.ran("ADD UNIQUE KEY") != 0 {
			t.Error("went on to the index after the column failed")
		}
	})
	t.Run("duplicate probe fails", func(t *testing.T) {
		db, _ := pplMySQL(t, pplColumn("attendances", "clock_in_date", true),
			pplFail("GROUP BY user_id, DATE(clock_in_time)", pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("probe failure swallowed")
		}
	})
	t.Run("duplicates leave the index off", func(t *testing.T) {
		buf := pplCaptureLog(t)
		db, s := pplMySQL(t, pplColumn("attendances", "clock_in_date", true),
			pplCount("GROUP BY user_id, DATE(clock_in_time)", 3))
		if err := step.run(db); err != nil {
			t.Fatalf("duplicates are reported, not an error: %v", err)
		}
		if s.ran("ADD UNIQUE KEY") != 0 {
			t.Error("created the index over duplicate rows")
		}
		if s.ran("DELETE") != 0 {
			t.Error("deleted attendance rows that feed payroll")
		}
		if !strings.Contains(buf.String(), "3 user/day pairs have duplicate attendance rows") {
			t.Errorf("duplicates not reported: %q", buf.String())
		}
	})
	t.Run("index DDL fails", func(t *testing.T) {
		db, _ := pplMySQL(t, pplColumn("attendances", "clock_in_date", true),
			pplFail("ADD UNIQUE KEY uniq_attendance_per_day", pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("index failure swallowed")
		}
	})
}

const pplOpenSession = "one open session per instructor"

func TestPplOpenSessionIndexStep(t *testing.T) {
	step := pplStep(t, pplOpenSession)

	t.Run("already in place", func(t *testing.T) {
		db, s := pplMySQL(t, pplColumn("student_sessions", "open_instructor_id", true),
			pplIndex("student_sessions", "uniq_open_session_per_instructor", true))
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if len(s.callsMatching("UPDATE")) != 0 || s.ran("ALTER") != 0 {
			t.Errorf("touched a migrated table: %+v", s.calls)
		}
	})
	t.Run("closes stray open sessions then indexes", func(t *testing.T) {
		db, s := pplMySQL(t)
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("ADD COLUMN open_instructor_id") != 1 ||
			s.ran("SET s.check_out_time = s.check_in_time, s.deducted_hours = 0") != 1 ||
			s.ran("ADD UNIQUE KEY uniq_open_session_per_instructor") != 1 {
			t.Errorf("statements: %+v", s.calls)
		}
	})
	for _, failing := range []string{
		"ADD COLUMN open_instructor_id",
		"SET s.check_out_time = s.check_in_time",
		"ADD UNIQUE KEY uniq_open_session_per_instructor",
	} {
		t.Run("fails at "+failing, func(t *testing.T) {
			db, _ := pplMySQL(t, pplFail(failing, pplBoom))
			if err := step.run(db); !errors.Is(err, pplBoom) {
				t.Fatalf("got %v, want the failure", err)
			}
		})
	}
}

const pplMeetingNumbers = "backfill student_sessions.meeting_number"

func TestPplMeetingNumberBackfill(t *testing.T) {
	step := pplStep(t, pplMeetingNumbers)
	const probe = "WHERE meeting_number = 0 AND deleted_at IS NULL"

	t.Run("nothing to number", func(t *testing.T) {
		db, s := pplMySQL(t)
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("ROW_NUMBER()") != 0 {
			t.Error("renumbered a history that needed nothing")
		}
	})
	t.Run("numbers pending sessions", func(t *testing.T) {
		buf := pplCaptureLog(t)
		db, s := pplMySQL(t, pplCount(probe, 3))
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("PARTITION BY student_id ORDER BY check_in_time, id") != 1 {
			t.Error("did not number by student in check-in order")
		}
		if !strings.Contains(buf.String(), "numbered 3 session(s)") {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("probe fails", func(t *testing.T) {
		db, _ := pplMySQL(t, pplFail(probe, pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("probe failure swallowed")
		}
	})
	t.Run("numbering fails", func(t *testing.T) {
		db, _ := pplMySQL(t, pplCount(probe, 3), pplFail("ROW_NUMBER()", pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("update failure swallowed")
		}
	})
}

const pplContacts = "backfill whats_app_message_logs contact identity"

func TestPplContactBackfill(t *testing.T) {
	step := pplStep(t, pplContacts)
	hasCol := pplColumn("whats_app_message_logs", "contact_type", true)
	const pending = "SELECT COUNT(*) FROM whats_app_message_logs WHERE"
	const seal = "SET contact_type = 'unknown'"

	t.Run("column not added yet", func(t *testing.T) {
		db, s := pplMySQL(t)
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran(pending) != 0 {
			t.Error("probed logs before the column exists")
		}
	})
	t.Run("probe fails", func(t *testing.T) {
		db, _ := pplMySQL(t, hasCol, pplFail(pending, pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("probe failure swallowed")
		}
	})
	t.Run("nothing unresolved", func(t *testing.T) {
		db, s := pplMySQL(t, hasCol)
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("UPDATE whats_app_message_logs") != 0 {
			t.Error("updated logs with nothing pending")
		}
	})
	t.Run("resolves students, staff and leads, then seals the rest", func(t *testing.T) {
		buf := pplCaptureLog(t)
		db, s := pplMySQL(t, hasCol, pplCount(pending, 5),
			pplAffect("JOIN students s", 2), pplAffect("JOIN users u", 1), pplAffect("JOIN students_crm c", 0))
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran(seal) != 1 {
			t.Error("leftovers were not sealed after every step ran")
		}
		if !strings.Contains(buf.String(), "named 3 of 5 unresolved") {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("a failed step leaves the rest unsealed", func(t *testing.T) {
		buf := pplCaptureLog(t)
		db, s := pplMySQL(t, hasCol, pplCount(pending, 5),
			pplFail("JOIN students_crm c", errors.New("Error 1146: Table 'students_crm' doesn't exist")),
			pplAffect("JOIN students s", 1))
		if err := step.run(db); err != nil {
			t.Fatalf("one step failing must not fail the migration: %v", err)
		}
		if s.ran("JOIN users u") != 1 {
			t.Error("a failing step stopped the others")
		}
		if s.ran(seal) != 0 {
			t.Error("sealed rows 'unknown' that the failed step never examined")
		}
		if !strings.Contains(buf.String(), "contact backfill against students_crm skipped") {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("seal fails", func(t *testing.T) {
		db, _ := pplMySQL(t, hasCol, pplCount(pending, 5), pplFail(seal, pplBoom))
		if err := step.run(db); !errors.Is(err, pplBoom) {
			t.Fatalf("got %v, want the seal failure", err)
		}
	})
}

const pplCourseCols = "add courses.duration_value and courses.image_name"

func TestPplCourseColumnsStep(t *testing.T) {
	step := pplStep(t, pplCourseCols)
	durPresent := pplColumn("courses", "duration_value", true)
	imgPresent := pplColumn("courses", "image_name", true)
	const todo = "WHERE duration_value = 0 AND duration REGEXP"

	t.Run("adds both columns independently", func(t *testing.T) {
		db, s := pplMySQL(t)
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("ADD COLUMN duration_value") != 1 || s.ran("ADD COLUMN image_name") != 1 {
			t.Errorf("statements: %+v", s.calls)
		}
	})
	t.Run("duration column fails", func(t *testing.T) {
		db, _ := pplMySQL(t, pplFail("ADD COLUMN duration_value", pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("failure swallowed")
		}
	})
	t.Run("image column fails", func(t *testing.T) {
		db, s := pplMySQL(t, durPresent, pplFail("ADD COLUMN image_name", pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("failure swallowed")
		}
		if s.ran("ADD COLUMN duration_value") != 0 {
			t.Error("re-added an existing column")
		}
	})
	t.Run("backfill probe fails", func(t *testing.T) {
		db, _ := pplMySQL(t, durPresent, imgPresent, pplFail(todo, pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("failure swallowed")
		}
	})
	t.Run("nothing to backfill", func(t *testing.T) {
		db, s := pplMySQL(t, durPresent, imgPresent)
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("REGEXP_SUBSTR") != 0 {
			t.Error("ran the backfill with nothing to do")
		}
	})
	t.Run("backfills leading digits", func(t *testing.T) {
		buf := pplCaptureLog(t)
		db, s := pplMySQL(t, durPresent, imgPresent, pplCount("SELECT COUNT(*) FROM courses", 2))
		if err := step.run(db); err != nil {
			t.Fatal(err)
		}
		if s.ran("CAST(REGEXP_SUBSTR(duration, '^[0-9]+') AS UNSIGNED)") != 1 {
			t.Error("did not extract the digits before casting")
		}
		if !strings.Contains(buf.String(), "recovered duration_value for 2 course(s)") {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("backfill fails", func(t *testing.T) {
		db, _ := pplMySQL(t, durPresent, imgPresent, pplCount("SELECT COUNT(*) FROM courses", 2),
			pplFail("REGEXP_SUBSTR", pplBoom))
		if err := step.run(db); err == nil {
			t.Fatal("failure swallowed")
		}
	})
}

func TestPplLessonMidnightStep(t *testing.T) {
	step := pplStep(t, "learning_plans: scheduled_date at local midnight")
	const upd = "SET scheduled_date = DATE(scheduled_date)"

	buf := pplCaptureLog(t)
	db, _ := pplMySQL(t, pplAffect(upd, 4))
	if err := step.run(db); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "moved 4 lesson date(s)") {
		t.Errorf("log: %q", buf.String())
	}

	buf.Reset()
	db, _ = pplMySQL(t)
	if err := step.run(db); err != nil || buf.Len() != 0 {
		t.Errorf("nothing to move: err=%v log=%q", err, buf.String())
	}

	db, _ = pplMySQL(t, pplFail(upd, pplBoom))
	if err := step.run(db); !errors.Is(err, pplBoom) {
		t.Errorf("got %v, want the failure", err)
	}
}

func TestPplCrmSourceStep(t *testing.T) {
	step := pplStep(t, "add students_crm.source")

	db, s := pplMySQL(t, pplColumn("students_crm", "source", true))
	if err := step.run(db); err != nil || s.ran("ALTER") != 0 {
		t.Errorf("existing column: err=%v, statements %+v", err, s.calls)
	}

	db, s = pplMySQL(t)
	if err := step.run(db); err != nil || s.ran("ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT 'manual'") != 1 {
		t.Errorf("missing column: err=%v, statements %+v", err, s.calls)
	}

	db, _ = pplMySQL(t, pplFail("ADD COLUMN source", pplBoom))
	if err := step.run(db); !errors.Is(err, pplBoom) {
		t.Errorf("got %v, want the failure", err)
	}
}

func TestPplQuotaUnitTemplateStep(t *testing.T) {
	step := pplStep(t, "notification templates: quota unit placeholder")
	const upd = "REPLACE(template_text, '{sisa_kuota} jam', '{sisa_kuota} {satuan_kuota}')"

	buf := pplCaptureLog(t)
	db, _ := pplMySQL(t, pplAffect(upd, 2))
	if err := step.run(db); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "added {satuan_kuota} to 2 notification template(s)") {
		t.Errorf("log: %q", buf.String())
	}

	db, _ = pplMySQL(t, pplFail(upd, pplBoom))
	if err := step.run(db); !errors.Is(err, pplBoom) {
		t.Errorf("got %v, want the failure", err)
	}
}

// On MySQL every step runs in order; one failing is logged and the rest still
// run, so the gateway starts and serves what it can.
func TestPplRunMigrationsOnMySQL(t *testing.T) {
	buf := pplCaptureLog(t)
	db, s := pplMySQL(t, pplStudentsNeedingTokens(), pplFail("ADD COLUMN clock_in_date", pplBoom))
	prev := DB
	DB = db
	t.Cleanup(func() { DB = prev })

	if !isMySQL(db) {
		t.Fatal("the mysql dialector was not detected as MySQL")
	}
	RunMigrations()

	out := buf.String()
	if !strings.Contains(out, `Migration "one clock-in per user per day" failed`) {
		t.Errorf("the failing step was not reported: %q", out)
	}
	for _, m := range migrations {
		if m.name == pplClockIn {
			continue
		}
		if !strings.Contains(out, `Migration "`+m.name+`" ok`) {
			t.Errorf("step %q did not run to completion after the failure", m.name)
		}
	}
	if s.ran("ADD COLUMN source") != 1 || s.ran("REPLACE(template_text") != 1 {
		t.Error("the steps after the failure did not issue their statements")
	}
	if isMySQL(nil) {
		t.Error("a nil DB was detected as MySQL")
	}
}
