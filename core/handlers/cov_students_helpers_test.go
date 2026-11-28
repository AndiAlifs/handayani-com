package handlers

// Helpers shared by the cov_students_*_test.go files: seeding, request
// plumbing with cookies and multipart bodies, and ways to reach the failure
// branches a healthy sqlite database never takes (an injected GORM error, a
// change committed "meanwhile", an exhausted entropy source).

import (
	"bytes"
	"crypto/rand"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	gosqlite "github.com/glebarez/go-sqlite"
	"gorm.io/gorm"
)

// stuManager is the caller of the /api/admin handlers. The middleware only
// checks the role, so no users row is needed for it.
var stuManager = asUser{ID: 9001, Role: "manager"}

// stuErrInjected is what stuFailWhen makes a matching statement fail with.
var stuErrInjected = errors.New("stu: injected database failure")

// stuDate is the local calendar date offset days from today, as the API
// takes it.
func stuDate(offset int) string {
	return time.Now().AddDate(0, 0, offset).Format("2006-01-02")
}

// stuDay is stuDate as local midnight, which is how parseLessonDate stores a
// lesson date.
func stuDay(t *testing.T, offset int) time.Time {
	t.Helper()
	d, err := parseLessonDate(stuDate(offset))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// stuSeedCourse creates a course in category, creating the category with the
// given quota unit first if it does not exist yet.
func stuSeedCourse(t *testing.T, db *gorm.DB, category, unit string) models.Course {
	t.Helper()
	var cat models.CourseCategory
	db.Where("name = ?", category).Limit(1).Find(&cat)
	if cat.ID == 0 {
		cat = models.CourseCategory{Name: category, QuotaUnit: unit, HoursPerMeeting: 1, IsActive: true}
		if err := db.Create(&cat).Error; err != nil {
			t.Fatal(err)
		}
	}
	course := models.Course{Category: category, Specifics: "Paket " + category}
	if err := db.Create(&course).Error; err != nil {
		t.Fatal(err)
	}
	return course
}

// stuSeedPlan books a lesson offset days from today.
func stuSeedPlan(t *testing.T, db *gorm.DB, studentID, instructorID uint, offset int, start, end, status string) models.LearningPlan {
	t.Helper()
	p := models.LearningPlan{InstructorID: instructorID, StudentID: studentID, ScheduledDate: stuDay(t, offset),
		StartTime: start, EndTime: end, Status: status}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

// stuSeedSession records a session; a nil checkOut leaves it open.
func stuSeedSession(t *testing.T, db *gorm.DB, studentID, instructorID uint, checkIn time.Time, checkOut *time.Time, deducted float64) models.StudentSession {
	t.Helper()
	s := models.StudentSession{StudentID: studentID, InstructorID: instructorID, CheckInTime: checkIn,
		CheckOutTime: checkOut, DeductedHours: deducted, Source: "instructor"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

// stuGiveTokens assigns and saves a student's page token and QR code.
func stuGiveTokens(t *testing.T, db *gorm.DB, s *models.Student) {
	t.Helper()
	if err := AssignStudentTokens(s); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(s).Error; err != nil {
		t.Fatal(err)
	}
}

// stuReload reads a student back from the database, deleted rows included.
func stuReload(t *testing.T, db *gorm.DB, id uint) models.Student {
	t.Helper()
	var s models.Student
	if err := db.Unscoped().First(&s, id).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

// stuEnableNotify switches the given notification kinds on with their
// default templates.
func stuEnableNotify(t *testing.T, db *gorm.DB, types ...string) {
	t.Helper()
	for _, typ := range types {
		k, ok := kindByType[typ]
		if !ok {
			t.Fatalf("unknown notification type %q", typ)
		}
		if err := db.Create(&models.NotificationSchedule{NotificationType: typ, Enabled: true,
			TemplateText: k.Default, LeadTimeMinutes: k.DefaultLeadMinutes}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// stuMessages is every queued WhatsApp message of one context, oldest first.
func stuMessages(t *testing.T, db *gorm.DB, context string) []models.WhatsAppMessageLog {
	t.Helper()
	var rows []models.WhatsAppMessageLog
	if err := db.Where("context = ?", context).Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

// ==================== FAILURE INJECTION ====================

var stuCallbackSeq atomic.Int64

// stuOnTable matches statements on one table.
func stuOnTable(table string) func(*gorm.DB) bool {
	return func(tx *gorm.DB) bool { return tx.Statement.Table == table }
}

// stuNth matches only the nth (1-based) statement that match matches.
func stuNth(n int, match func(*gorm.DB) bool) func(*gorm.DB) bool {
	seen := 0
	return func(tx *gorm.DB) bool {
		if !match(tx) {
			return false
		}
		seen++
		return seen == n
	}
}

// stuRegister installs fn as a callback of op ("create", "query", "update",
// "delete", "row" or "raw"), before or after GORM's own, and removes it when
// the test ends.
func stuRegister(t *testing.T, db *gorm.DB, op string, after bool, fn func(*gorm.DB)) {
	t.Helper()
	name := fmt.Sprintf("stu_cb_%d", stuCallbackSeq.Add(1))
	cbs := db.Callback()
	var err error
	var remove func()
	switch op {
	case "create":
		if after {
			err = cbs.Create().After("gorm:create").Register(name, fn)
		} else {
			err = cbs.Create().Before("gorm:create").Register(name, fn)
		}
		remove = func() { _ = cbs.Create().Remove(name) }
	case "query":
		if after {
			err = cbs.Query().After("gorm:query").Register(name, fn)
		} else {
			err = cbs.Query().Before("gorm:query").Register(name, fn)
		}
		remove = func() { _ = cbs.Query().Remove(name) }
	case "update":
		if after {
			err = cbs.Update().After("gorm:update").Register(name, fn)
		} else {
			err = cbs.Update().Before("gorm:update").Register(name, fn)
		}
		remove = func() { _ = cbs.Update().Remove(name) }
	case "delete":
		err = cbs.Delete().Before("gorm:delete").Register(name, fn)
		remove = func() { _ = cbs.Delete().Remove(name) }
	case "row":
		err = cbs.Row().Before("gorm:row").Register(name, fn)
		remove = func() { _ = cbs.Row().Remove(name) }
	case "raw":
		err = cbs.Raw().Before("gorm:raw").Register(name, fn)
		remove = func() { _ = cbs.Raw().Remove(name) }
	default:
		t.Fatalf("unknown callback op %q", op)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
}

// stuFailWhen makes every op statement that match matches fail with
// stuErrInjected, for the rest of the test.
func stuFailWhen(t *testing.T, db *gorm.DB, op string, match func(*gorm.DB) bool) {
	t.Helper()
	stuRegister(t, db, op, false, func(tx *gorm.DB) {
		if match(tx) {
			_ = tx.AddError(stuErrInjected)
		}
	})
}

// stuMeanwhile runs fn once, right after the first successful query that match
// matches — the way a request that commits between a handler's read and its
// locked re-read would. fn must not need a second connection, so the
// triggering query must run outside a transaction.
func stuMeanwhile(t *testing.T, db *gorm.DB, match func(*gorm.DB) bool, fn func()) {
	t.Helper()
	done := false
	stuRegister(t, db, "query", true, func(tx *gorm.DB) {
		if done || tx.Error != nil || !match(tx) {
			return
		}
		done = true
		fn()
	})
}

// ==================== ENTROPY ====================

// stuRandReader serves ok reads of zero bytes, then fails every read. A
// negative ok never fails. Zero bytes are always below rand.Int's bound, so
// each generated character costs exactly one read.
type stuRandReader struct {
	mu sync.Mutex
	ok int
}

func (r *stuRandReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ok == 0 {
		return 0, errors.New("stu: entropy source exhausted")
	}
	if r.ok > 0 {
		r.ok--
	}
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

// stuBreakRand swaps crypto/rand.Reader, which the token generators draw
// from, for a stuRandReader until the test ends.
func stuBreakRand(t *testing.T, okReads int) {
	t.Helper()
	prev := rand.Reader
	rand.Reader = &stuRandReader{ok: okReads}
	t.Cleanup(func() { rand.Reader = prev })
}

// ==================== REQUESTS ====================

// stuReq is one request to a single handler.
type stuReq struct {
	method, route, path string
	body                io.Reader
	contentType         string
	as                  asUser
	cookies             []*http.Cookie
	remoteAddr          string
}

// stuDo serves rq to h, the way callHandler does, with cookies, a raw body and
// a client address.
func stuDo(t *testing.T, h gin.HandlerFunc, rq stuReq) *httptest.ResponseRecorder {
	t.Helper()
	r := gin.New()
	r.Handle(rq.method, rq.route, func(c *gin.Context) {
		if rq.as.ID != 0 {
			c.Set("userID", rq.as.ID)
			c.Set("role", rq.as.Role)
		}
		h(c)
	})
	req := httptest.NewRequest(rq.method, rq.path, rq.body)
	if rq.contentType != "" {
		req.Header.Set("Content-Type", rq.contentType)
	}
	if rq.remoteAddr != "" {
		req.RemoteAddr = rq.remoteAddr
	}
	for _, ck := range rq.cookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// stuJSON is a JSON body for stuReq.
func stuJSON(body string) (io.Reader, string) {
	return strings.NewReader(body), "application/json"
}

// stuMultipart builds a multipart body carrying one file under field.
func stuMultipart(t *testing.T, field, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if field != "" {
		fw, err := mw.CreateFormFile(field, filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatal(err)
		}
	} else if err := mw.WriteField("note", "no file here"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, mw.FormDataContentType()
}

// stuPDF and stuPNG are the smallest bodies http.DetectContentType sniffs as
// those types.
var (
	stuPDF = []byte("%PDF-1.4\n% stu test handout\n")
	stuPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR stu")
)

// stuUnlockCookie is the gate cookie PublicStudentUnlock would set for token,
// valid until exp.
func stuUnlockCookie(token string, exp time.Time) *http.Cookie {
	return &http.Cookie{Name: unlockCookieName,
		Value: exp.UTC().Format(time.RFC3339) + "." + unlockSignature(token, exp.Unix())}
}

// stuFailingWriter is a ResponseWriter whose body writes always fail, the way
// a client that hung up mid-download looks to a handler.
type stuFailingWriter struct {
	header http.Header
	code   int
}

func (w *stuFailingWriter) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}
func (w *stuFailingWriter) WriteHeader(code int)      { w.code = code }
func (w *stuFailingWriter) Write([]byte) (int, error) { return 0, errors.New("stu: client went away") }

// ==================== to_char ON SQLITE ====================

var (
	stuToCharOnce sync.Once
	stuToCharErr  error
)

// stuRegisterToChar gives sqlite a Postgres to_char covering the patterns the
// CRM and sessions reads use (YYYY MM DD HH24 MI SS, and "quoted" literals),
// so those queries run on the test database. Call it before newTestDB: a
// function reaches only the connections opened after it is registered.
func stuRegisterToChar(t *testing.T) {
	t.Helper()
	stuToCharOnce.Do(func() {
		err := gosqlite.RegisterDeterministicScalarFunction("to_char", 2, stuToChar)
		if err != nil && !strings.Contains(err.Error(), "already registered") {
			stuToCharErr = err
		}
	})
	if stuToCharErr != nil {
		t.Fatalf("registering to_char: %v", stuToCharErr)
	}
}

func stuToChar(_ *gosqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
	var tm time.Time
	switch v := args[0].(type) {
	case nil:
		return nil, nil
	case time.Time:
		tm = v
	case string:
		parsed := false
		for _, layout := range []string{"2006-01-02 15:04:05.999999999-07:00", "2006-01-02T15:04:05.999999999-07:00",
			"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
			if p, err := time.Parse(layout, v); err == nil {
				tm, parsed = p, true
				break
			}
		}
		if !parsed {
			return nil, nil
		}
	default:
		return nil, nil
	}
	format, _ := args[1].(string)
	tokens := []struct{ pg, layout string }{
		{"YYYY", "2006"}, {"HH24", "15"}, {"MM", "01"}, {"DD", "02"}, {"MI", "04"}, {"SS", "05"},
	}
	var out strings.Builder
	for i := 0; i < len(format); {
		if format[i] == '"' { // a quoted literal, copied as-is
			end := strings.IndexByte(format[i+1:], '"')
			if end < 0 {
				end = len(format) - i - 1
			}
			out.WriteString(format[i+1 : i+1+end])
			i += end + 2
			continue
		}
		matched := false
		for _, tk := range tokens {
			if strings.HasPrefix(format[i:], tk.pg) {
				out.WriteString(tm.Format(tk.layout))
				i += len(tk.pg)
				matched = true
				break
			}
		}
		if !matched {
			out.WriteByte(format[i])
			i++
		}
	}
	return out.String(), nil
}

// stuDB is database.DB, for helpers that run inside callbacks.
func stuDB() *gorm.DB { return database.DB }
