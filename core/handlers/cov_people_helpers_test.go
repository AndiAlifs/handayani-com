package handlers

// Shared helpers for the cov_people_* handler tests: seeding the people and
// offices the attendance/admin screens work on, and forcing database errors.

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var pplErrInjected = errors.New("injected database failure")

var pplSeq atomic.Int64

// pplFailIf makes every statement of kind op ("create", "query", "update",
// "delete") for which pred holds fail before it reaches the database.
func pplFailIf(t *testing.T, db *gorm.DB, op string, pred func(tx *gorm.DB) bool) {
	t.Helper()
	name := fmt.Sprintf("ppl_fail_%s_%d", op, pplSeq.Add(1))
	fn := func(tx *gorm.DB) {
		if pred(tx) {
			_ = tx.AddError(pplErrInjected)
		}
	}
	var err error
	switch op {
	case "create":
		err = db.Callback().Create().Before("gorm:create").Register(name, fn)
	case "query":
		err = db.Callback().Query().Before("gorm:query").Register(name, fn)
	case "update":
		err = db.Callback().Update().Before("gorm:update").Register(name, fn)
	case "delete":
		err = db.Callback().Delete().Before("gorm:delete").Register(name, fn)
	default:
		t.Fatalf("unknown op %q", op)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// pplFailTable fails every op statement on table.
func pplFailTable(t *testing.T, db *gorm.DB, op, table string) {
	t.Helper()
	pplFailIf(t, db, op, func(tx *gorm.DB) bool { return tx.Statement.Table == table })
}

// pplListQuery is a read on table that is not a First/Take lookup (those carry
// a LIMIT): it tells a handler's list query apart from its lookup of the
// acting user in the same table.
func pplListQuery(table string) func(tx *gorm.DB) bool {
	return func(tx *gorm.DB) bool {
		_, limited := tx.Statement.Clauses["LIMIT"]
		return tx.Statement.Table == table && !limited
	}
}

// pplNoTxPool is a connection pool without BeginTx, so db.Begin() fails.
type pplNoTxPool struct{ gorm.ConnPool }

// pplNoTx installs, as database.DB, a handle on the same test database whose
// transactions cannot begin.
func pplNoTx(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	ndb, err := gorm.Open(enumTolerantSqlite{sqlite.Dialector{Conn: pplNoTxPool{sqlDB}}},
		&gorm.Config{Logger: logger.Discard, NowFunc: func() time.Time { return time.Now().Local() }})
	if err != nil {
		t.Fatal(err)
	}
	database.DB = ndb
}

func pplUser(t *testing.T, db *gorm.DB, username, role string, officeID *uint) models.User {
	t.Helper()
	u := models.User{Username: username, FullName: "Nama " + username, PasswordHash: "x", Role: role, OfficeID: officeID}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func pplSuper(t *testing.T, db *gorm.DB, username string) models.User {
	t.Helper()
	u := models.User{Username: username, FullName: "Super " + username, PasswordHash: "x", Role: "manager", IsSuperAdmin: true}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func pplOffice(t *testing.T, db *gorm.DB, name string, lat, lng, radius float64, clockIn string) models.OfficeLocation {
	t.Helper()
	o := models.OfficeLocation{Name: name, Latitude: lat, Longitude: lng, AllowedRadiusMeters: radius,
		ClockInTime: clockIn, IsActive: true}
	if err := db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
	return o
}

func pplAssign(t *testing.T, db *gorm.DB, managerID, officeID uint) {
	t.Helper()
	if err := db.Create(&models.ManagerOffice{ManagerID: managerID, OfficeID: officeID}).Error; err != nil {
		t.Fatal(err)
	}
}

func pplAttendance(t *testing.T, db *gorm.DB, userID uint, at time.Time, status string) models.Attendance {
	t.Helper()
	a := models.Attendance{UserID: userID, ClockInTime: at, Status: status}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	return a
}

func pplPtr[T any](v T) *T { return &v }

func pplErr(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	msg, _ := decodeJSON(t, w)["error"].(string)
	return msg
}

// pplExpect checks a response's status and, when wantErr is non-empty, that
// its error message contains it.
func pplExpect(t *testing.T, w *httptest.ResponseRecorder, code int, wantErr string) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("status %d, want %d: %s", w.Code, code, w.Body.String())
	}
	if wantErr != "" && !strings.Contains(pplErr(t, w), wantErr) {
		t.Fatalf("error %q, want it to contain %q", pplErr(t, w), wantErr)
	}
}

func pplData(t *testing.T, w *httptest.ResponseRecorder) []interface{} {
	t.Helper()
	list, ok := decodeJSON(t, w)["data"].([]interface{})
	if !ok {
		t.Fatalf("data is not a list: %s", w.Body.String())
	}
	return list
}

func pplToday(hour, minute int) time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
}
