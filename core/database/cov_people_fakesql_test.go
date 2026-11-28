package database

// A scripted database/sql driver behind GORM's real postgres dialector.
//
// What a test can check without a Postgres server is the control flow around
// the SQL: which statements a step issues given what the database reports, and
// what it does when one fails. Each rule answers the statements whose text
// contains its match (and whose leading arguments equal its args); every
// statement is recorded. The real-server path is covered by the opt-in test
// gated on HANDAYANI_TEST_PG_DSN.

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"log"
	"regexp"
	"strings"
	"sync"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type pplRule struct {
	match    string
	args     []string
	cols     []string
	rows     [][]driver.Value
	affected int64
	err      error
	times    int // answers this many statements, then stops matching; 0 = always
	used     int
}

type pplCall struct {
	sql  string
	args []string
}

type pplScript struct {
	mu    sync.Mutex
	rules []*pplRule
	calls []pplCall
}

var pplSpace = regexp.MustCompile(`\s+`)

func (s *pplScript) answer(query string, named []driver.NamedValue) (*pplRule, pplCall) {
	s.mu.Lock()
	defer s.mu.Unlock()
	call := pplCall{sql: strings.TrimSpace(pplSpace.ReplaceAllString(query, " "))}
	for _, a := range named {
		call.args = append(call.args, fmt.Sprint(a.Value))
	}
	s.calls = append(s.calls, call)
	for _, r := range s.rules {
		if r.times > 0 && r.used >= r.times {
			continue
		}
		if !strings.Contains(call.sql, r.match) {
			continue
		}
		ok := len(call.args) >= len(r.args)
		for i := 0; ok && i < len(r.args); i++ {
			ok = call.args[i] == r.args[i]
		}
		if !ok {
			continue
		}
		r.used++
		return r, call
	}
	return nil, call
}

// ran reports how many recorded statements contain fragment.
func (s *pplScript) ran(fragment string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if strings.Contains(c.sql, fragment) {
			n++
		}
	}
	return n
}

// callsMatching returns the recorded statements containing fragment.
func (s *pplScript) callsMatching(fragment string) []pplCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []pplCall
	for _, c := range s.calls {
		if strings.Contains(c.sql, fragment) {
			out = append(out, c)
		}
	}
	return out
}

type pplConnector struct{ s *pplScript }

func (c pplConnector) Connect(context.Context) (driver.Conn, error) { return &pplConn{s: c.s}, nil }
func (c pplConnector) Driver() driver.Driver                        { return pplDriver{c.s} }

type pplDriver struct{ s *pplScript }

func (d pplDriver) Open(string) (driver.Conn, error) { return &pplConn{s: d.s}, nil }

type pplConn struct{ s *pplScript }

func (c *pplConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not scripted")
}
func (c *pplConn) Close() error              { return nil }
func (c *pplConn) Begin() (driver.Tx, error) { return pplTx{c.s}, nil }

func (c *pplConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	r, _ := c.s.answer(query, args)
	if r == nil {
		// Unscripted reads answer a single zero, which is what every
		// COUNT(*) probe here means by "nothing there".
		return &pplRows{cols: []string{"n"}, rows: [][]driver.Value{{int64(0)}}}, nil
	}
	if r.err != nil {
		return nil, r.err
	}
	cols := r.cols
	if cols == nil {
		cols = []string{"n"}
	}
	return &pplRows{cols: cols, rows: r.rows}, nil
}

func (c *pplConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	r, _ := c.s.answer(query, args)
	if r == nil {
		return driver.RowsAffected(0), nil
	}
	if r.err != nil {
		return nil, r.err
	}
	return driver.RowsAffected(r.affected), nil
}

// pplTx records its end as a "COMMIT" or "ROLLBACK" call, so a test can tell
// which way a transaction went.
type pplTx struct{ s *pplScript }

func (t pplTx) Commit() error   { t.s.answer("COMMIT", nil); return nil }
func (t pplTx) Rollback() error { t.s.answer("ROLLBACK", nil); return nil }

type pplRows struct {
	cols []string
	rows [][]driver.Value
	i    int
}

func (r *pplRows) Columns() []string { return r.cols }
func (r *pplRows) Close() error      { return nil }
func (r *pplRows) Next(dest []driver.Value) error {
	if r.i >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.i])
	r.i++
	return nil
}

// pplPostgres opens GORM's postgres dialector over the script.
func pplPostgres(t *testing.T, rules ...*pplRule) (*gorm.DB, *pplScript) {
	t.Helper()
	s := &pplScript{rules: rules}
	sqlDB := sql.OpenDB(pplConnector{s})
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}),
		&gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

// Rule constructors.

func pplCount(match string, n int64, args ...string) *pplRule {
	return &pplRule{match: match, args: args, rows: [][]driver.Value{{n}}}
}

func pplFail(match string, err error) *pplRule { return &pplRule{match: match, err: err} }

func pplAffect(match string, n int64) *pplRule { return &pplRule{match: match, affected: n} }

// pplCaptureLog redirects the standard logger for the test.
func pplCaptureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}
