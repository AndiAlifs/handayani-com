package database

import (
	"context"
	"crypto/rand"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

var pplBoom = errors.New(`ERROR: relation "students" does not exist (SQLSTATE 42P01)`)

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

// pplUseDB installs db as DB for the test.
func pplUseDB(t *testing.T, rules ...*pplRule) *pplScript {
	t.Helper()
	db, s := pplPostgres(t, rules...)
	prev := DB
	DB = db
	t.Cleanup(func() { DB = prev })
	return s
}

func pplStudentsNeedingTokens(ids ...int64) *pplRule {
	rows := make([][]driver.Value, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, []driver.Value{id})
	}
	return &pplRule{match: "SELECT id FROM students WHERE public_token IS NULL", cols: []string{"id"}, rows: rows}
}

const pplTokenUpdate = "UPDATE students SET public_token = COALESCE(public_token, $1)"

// Every student missing a token or code gets one, written with COALESCE so an
// existing value is never rotated — the QR code is permanent.
func TestPplBackfillTokensFillsEachStudent(t *testing.T) {
	s := pplUseDB(t, pplStudentsNeedingTokens(4, 9))
	if err := BackfillStudentTokens(); err != nil {
		t.Fatal(err)
	}
	updates := s.callsMatching(pplTokenUpdate)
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
	dup := errors.New(`ERROR: duplicate key value violates unique constraint "idx_students_public_token" (SQLSTATE 23505)`)
	s := pplUseDB(t, pplStudentsNeedingTokens(1),
		&pplRule{match: "UPDATE students SET public_token", err: dup, times: 4})
	if err := BackfillStudentTokens(); err != nil {
		t.Fatalf("four collisions then success: %v", err)
	}
	if n := s.ran("UPDATE students SET public_token"); n != 5 {
		t.Errorf("%d attempts, want 5", n)
	}

	s = pplUseDB(t, pplStudentsNeedingTokens(1), pplFail("UPDATE students SET public_token", dup))
	if err := BackfillStudentTokens(); !errors.Is(err, dup) {
		t.Fatalf("five collisions returned %v, want the duplicate error", err)
	}
	if n := s.ran("UPDATE students SET public_token"); n != 5 {
		t.Errorf("%d attempts, want 5", n)
	}
}

func TestPplBackfillTokensStopsOnErrors(t *testing.T) {
	t.Run("student read fails", func(t *testing.T) {
		s := pplUseDB(t, pplFail("SELECT id FROM students", pplBoom))
		if err := BackfillStudentTokens(); err == nil {
			t.Fatal("read failure was swallowed")
		}
		if s.ran("UPDATE students") != 0 {
			t.Error("updated students after the read failed")
		}
	})
	t.Run("token draw fails", func(t *testing.T) {
		s := pplUseDB(t, pplStudentsNeedingTokens(1))
		pplRandReader(t, 0)
		if err := BackfillStudentTokens(); err == nil {
			t.Fatal("an entropy failure was swallowed")
		}
		if s.ran("UPDATE students") != 0 {
			t.Error("wrote a token without randomness")
		}
	})
	t.Run("code draw fails", func(t *testing.T) {
		s := pplUseDB(t, pplStudentsNeedingTokens(1))
		pplRandReader(t, 22) // exactly the public token's draws
		if err := BackfillStudentTokens(); err == nil {
			t.Fatal("an entropy failure was swallowed")
		}
		if s.ran("UPDATE students") != 0 {
			t.Error("wrote a token without a code")
		}
	})
}

// ── Versioned SQL files ────────────────────────────────────────────────────

var pplFiles = fstest.MapFS{
	"migrations/0002_second.sql": {Data: []byte("CREATE INDEX two ON t (b);")},
	"migrations/0001_first.sql":  {Data: []byte("CREATE TABLE t (a int, b int);")},
	"migrations/0003_third.sql":  {Data: []byte("CREATE INDEX three ON t (a, b);")},
}

func pplApplied(versions ...string) *pplRule {
	rows := make([][]driver.Value, 0, len(versions))
	for _, v := range versions {
		rows = append(rows, []driver.Value{v})
	}
	return &pplRule{match: "SELECT version FROM schema_migrations", cols: []string{"version"}, rows: rows}
}

// pplApply runs applySQLMigrations over files on a dedicated connection of
// the scripted database, as Migrate does.
func pplApply(t *testing.T, rules ...*pplRule) (error, *pplScript) {
	t.Helper()
	db, s := pplPostgres(t, rules...)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := sqlDB.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return applySQLMigrations(context.Background(), conn, pplFiles), s
}

// pplOrder is the recorded statements, in order, that contain any fragment.
func pplOrder(s *pplScript, fragments ...string) []string {
	var out []string
	for _, c := range s.calls {
		for _, f := range fragments {
			if strings.Contains(c.sql, f) {
				out = append(out, c.sql)
				break
			}
		}
	}
	return out
}

// Files not yet recorded run in name order, each committed together with its
// schema_migrations row; recorded ones are skipped.
func TestPplSQLMigrationsApplyPendingInOrder(t *testing.T) {
	err, s := pplApply(t, pplApplied("0001_first"))
	if err != nil {
		t.Fatal(err)
	}
	if s.ran("CREATE TABLE IF NOT EXISTS schema_migrations") != 1 {
		t.Error("schema_migrations was not ensured")
	}
	if s.ran("CREATE TABLE t") != 0 {
		t.Error("re-ran an applied file")
	}
	got := pplOrder(s, "CREATE INDEX", "INSERT INTO schema_migrations", "COMMIT", "ROLLBACK")
	want := []string{
		"CREATE INDEX two ON t (b);", "INSERT INTO schema_migrations (version) VALUES ($1)", "COMMIT",
		"CREATE INDEX three ON t (a, b);", "INSERT INTO schema_migrations (version) VALUES ($1)", "COMMIT",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("statements:\n got %q\nwant %q", got, want)
	}
	inserts := s.callsMatching("INSERT INTO schema_migrations")
	if inserts[0].args[0] != "0002_second" || inserts[1].args[0] != "0003_third" {
		t.Errorf("recorded versions %v, %v", inserts[0].args, inserts[1].args)
	}
}

// A failing file rolls back (its record with it) and stops the run: the files
// after it may depend on what it was meant to create.
func TestPplSQLMigrationsStopAtAFailure(t *testing.T) {
	err, s := pplApply(t, pplApplied(), pplFail("CREATE INDEX two", pplBoom))
	if err == nil || !strings.Contains(err.Error(), "migration 0002_second") {
		t.Fatalf("err = %v, want it to name 0002_second", err)
	}
	got := pplOrder(s, "CREATE", "INSERT INTO schema_migrations", "COMMIT", "ROLLBACK")
	want := []string{
		"CREATE TABLE IF NOT EXISTS schema_migrations ( version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now() )",
		"CREATE TABLE t (a int, b int);", "INSERT INTO schema_migrations (version) VALUES ($1)", "COMMIT",
		"CREATE INDEX two ON t (b);", "ROLLBACK",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("statements:\n got %q\nwant %q", got, want)
	}
}

func TestPplSQLMigrationsReportReadFailures(t *testing.T) {
	if err, _ := pplApply(t, pplFail("CREATE TABLE IF NOT EXISTS schema_migrations", pplBoom)); err == nil {
		t.Error("a failure creating schema_migrations was swallowed")
	}
	if err, _ := pplApply(t, pplFail("SELECT version FROM schema_migrations", pplBoom)); err == nil {
		t.Error("a failure reading schema_migrations was swallowed")
	}
	if err, s := pplApply(t, pplApplied(), pplFail("INSERT INTO schema_migrations", pplBoom)); err == nil ||
		s.ran("ROLLBACK") != 1 {
		t.Errorf("a failure recording a file: err=%v, rollbacks=%d", err, s.ran("ROLLBACK"))
	}
}
