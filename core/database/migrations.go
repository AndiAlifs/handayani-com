package database

// Schema ownership, in the order Migrate applies it:
//
//  1. Extensions the models' column types need (citext).
//  2. GORM AutoMigrate for every Go model — the tables the gateway owns.
//  3. Versioned SQL files in migrations/, applied once each and recorded in
//     schema_migrations: the tables the Python AI service reads (courses,
//     mechanisms, students_crm, sessions), and what AutoMigrate cannot
//     express — partial and expression unique indexes, triggers.
//
// All three run under one session-level advisory lock, so several gateway
// pods (or a migrate Job racing a pod) starting at once apply each step
// exactly once and never see a half-built schema.
//
// SQL files are append-only: a deployed database has already run the earlier
// ones, so a shipped file is never edited or renumbered — add a new one.

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"sort"
	"strings"

	"handayani-core/utils"

	"gorm.io/gorm"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrationLockKey is the pg_advisory_lock key every migrator takes. Any
// constant works as long as nothing else in the database uses it.
const migrationLockKey = 7_311_042

// isPostgres reports whether db speaks Postgres; the sqlite test suite does
// not, and gets AutoMigrate alone.
func isPostgres(db *gorm.DB) bool {
	return db != nil && db.Dialector != nil && db.Dialector.Name() == "postgres"
}

// Migrate brings the schema up to date. An error means the schema is not in a
// state the gateway can serve from, so the caller should stop.
func Migrate(models ...interface{}) error {
	return Setup(models, nil)
}

// Setup migrates the schema and then runs after (the seeders), both under the
// migration lock: seeding checks "is this table empty?" before inserting, and
// two pods doing that at once would both see empty. after may be nil.
func Setup(models []interface{}, after func() error) error {
	if !isPostgres(DB) {
		if err := DB.AutoMigrate(models...); err != nil {
			return err
		}
		if after != nil {
			return after()
		}
		return nil
	}

	ctx := context.Background()
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	// The lock is held by one session, so it needs one dedicated connection
	// for its whole life; the work itself may use any pooled connection.
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return fmt.Errorf("taking the migration lock: %w", err)
	}
	defer func() {
		if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", migrationLockKey); err != nil {
			log.Printf("Migrations: releasing the lock: %v", err)
		}
	}()

	// citext must exist before AutoMigrate creates users.username with it.
	// It is a trusted extension (PG 13+), so the database owner may create it.
	if _, err := conn.ExecContext(ctx, "CREATE EXTENSION IF NOT EXISTS citext"); err != nil {
		return fmt.Errorf("creating the citext extension: %w", err)
	}
	if err := DB.AutoMigrate(models...); err != nil {
		return fmt.Errorf("auto-migrating the models: %w", err)
	}
	if err := applySQLMigrations(ctx, conn, migrationFiles); err != nil {
		return err
	}
	if after != nil {
		return after()
	}
	return nil
}

// applySQLMigrations runs every file in migrations/ not yet recorded, in
// name order, each in its own transaction together with its record row.
func applySQLMigrations(ctx context.Context, conn *sql.Conn, files fs.FS) error {
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("creating schema_migrations: %w", err)
	}

	names, err := fs.Glob(files, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	applied := map[string]bool{}
	rows, err := conn.QueryContext(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return err
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, name := range names {
		version := strings.TrimSuffix(strings.TrimPrefix(name, "migrations/"), ".sql")
		if applied[version] {
			continue
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		if err := applyOne(ctx, conn, version, string(body)); err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
		log.Printf("Migration %s applied", version)
	}
	return nil
}

// applyOne runs one file and records it, atomically. Without arguments the
// driver sends the body over the simple protocol, so a file may hold several
// statements.
func applyOne(ctx context.Context, conn *sql.Conn, version, body string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, body); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// BackfillStudentTokens gives every student without a page token or QR code
// one. Runs after seeding: the seeder inserts students directly via GORM,
// without going through AdminCreateStudent, so it does not assign them.
// Idempotent, and cheap when there is nothing to do.
func BackfillStudentTokens() error {
	type row struct{ ID uint }
	var rows []row
	if err := DB.Raw(
		`SELECT id FROM students WHERE public_token IS NULL OR qr_code IS NULL`,
	).Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		// Retry on the unique-index violation rather than pre-checking: the
		// index is the authority, and a collision is rare enough that a few
		// attempts beat a SELECT per row. Each attempt is its own statement
		// outside any transaction, so a failed one does not poison the next.
		for attempt := 0; attempt < 5; attempt++ {
			tok, err := utils.NewPublicToken()
			if err != nil {
				return err
			}
			code, err := utils.NewQRCode()
			if err != nil {
				return err
			}
			// COALESCE so a value set concurrently is never clobbered, and so
			// re-running never rotates an existing qr_code.
			err = DB.Exec(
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
}
