package database

// A scripted database/sql driver behind GORM's real mysql dialector.
//
// The migrations are MySQL-only SQL (information_schema, generated columns,
// UPDATE ... JOIN, REGEXP_SUBSTR), so sqlite cannot run them. What a test can
// check without MySQL is the control flow around them: which statements a step
// issues given what the database reports, and what it does when one fails.
// Each rule answers the statements whose text contains its match (and whose
// leading arguments equal its args); every statement is recorded.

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

	"gorm.io/driver/mysql"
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
func (c *pplConn) Begin() (driver.Tx, error) { return pplTx{}, nil }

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

type pplTx struct{}

func (pplTx) Commit() error   { return nil }
func (pplTx) Rollback() error { return nil }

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

// pplMySQL opens GORM's mysql dialector over the script.
func pplMySQL(t *testing.T, rules ...*pplRule) (*gorm.DB, *pplScript) {
	t.Helper()
	s := &pplScript{rules: rules}
	sqlDB := sql.OpenDB(pplConnector{s})
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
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

func pplColumn(table, column string, exists bool) *pplRule {
	n := int64(0)
	if exists {
		n = 1
	}
	return pplCount("information_schema.columns", n, table, column)
}

func pplIndex(table, index string, exists bool) *pplRule {
	n := int64(0)
	if exists {
		n = 1
	}
	return pplCount("information_schema.statistics", n, table, index)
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

// pplStep returns the registered migration with this name.
func pplStep(t *testing.T, name string) migration {
	t.Helper()
	for _, m := range migrations {
		if m.name == name {
			return m
		}
	}
	t.Fatalf("no migration named %q", name)
	return migration{}
}
