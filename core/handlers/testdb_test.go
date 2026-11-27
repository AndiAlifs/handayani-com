package handlers

// A sqlite test database that can hold EVERY model, the student, lesson and
// session tables included.
//
// Those tables used to be untestable here: their models carry MySQL column
// types (type:enum('male','female'), type:mediumtext) that GORM writes into
// the CREATE TABLE verbatim, and sqlite rejects enum(...) as a type name. So
// AutoMigrate(&models.Student{}) — which also pulls in users, whose role is an
// enum — failed, and any handler touching a student could only be tested as
// pure functions. enumTolerantSqlite maps those types to TEXT for the test
// database only; production DDL is untouched.
//
// What it cannot do is run MySQL-only SQL (DATE_FORMAT, SELECT ... FOR UPDATE,
// information_schema). withInstructorLocks already skips its row locks off
// MySQL; anything else MySQL-only is covered by the opt-in tests gated on
// HANDAYANI_TEST_MYSQL_DSN.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/migrator"
	"gorm.io/gorm/schema"
)

// enumTolerantSqlite is the glebarez sqlite dialector with MySQL-only column
// types rewritten to ones sqlite accepts.
type enumTolerantSqlite struct{ sqlite.Dialector }

func (d enumTolerantSqlite) DataTypeOf(field *schema.Field) string {
	t := d.Dialector.DataTypeOf(field)
	switch lower := strings.ToLower(t); {
	case strings.HasPrefix(lower, "enum("), lower == "mediumtext", lower == "longtext":
		return "text"
	}
	return t
}

// Migrator is the embedded dialector's, with this dialector in it, so the
// migrator's DataTypeOf calls reach the override above.
func (d enumTolerantSqlite) Migrator(db *gorm.DB) gorm.Migrator {
	return sqlite.Migrator{Migrator: migrator.Migrator{Config: migrator.Config{
		DB:                          db,
		Dialector:                   d,
		CreateIndexAfterCreateTable: true,
	}}}
}

// allModels is every model main.go migrates, plus the content tables whose
// DDL backend/schema.sql owns in production.
func allModels() []interface{} {
	return []interface{}{
		&models.User{}, &models.Attendance{}, &models.LeaveRequest{}, &models.OfficeLocation{},
		&models.ManagerOffice{}, &models.SystemSettings{}, &models.Student{}, &models.StudentSession{},
		&models.LearningPlan{}, &models.EmployeeProfile{}, &models.EmployeeCompensation{},
		&models.PayComponent{}, &models.EmployeeComponent{}, &models.WhatsAppSession{},
		&models.WhatsAppMessageLog{}, &models.WhatsAppConfig{}, &models.ChatbotConversation{},
		&models.ChatbotMessage{}, &models.NotificationSchedule{}, &models.WhatsAppSendPolicy{},
		&models.WhatsAppOptOut{}, &models.AIConfig{}, &models.CourseMaterial{}, &models.MaterialFile{},
		&models.SessionFeedback{}, &models.CourseCategory{}, &models.InstructorProfile{},
		&models.InstructorScheduleSlot{}, &models.InstructorCourse{},
		&models.Course{}, &models.Mechanism{}, &models.StudentCrm{}, &models.Session{},
	}
}

// newTestDB opens a fresh in-memory database with every table, installs it
// as database.DB for the test, and puts the previous one back afterwards.
//
// One connection: each new connection to ":memory:" is a separate, empty
// database, so a pool larger than one would lose the tables.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(enumTolerantSqlite{sqlite.Dialector{DSN: ":memory:"}},
		&gorm.Config{Logger: logger.Discard, NowFunc: func() time.Time { return time.Now().Local() }})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(allModels()...); err != nil {
		t.Fatalf("migrating the test database: %v", err)
	}
	prev := database.DB
	database.DB = db
	t.Cleanup(func() {
		database.DB = prev
		_ = sqlDB.Close()
	})
	return db
}

// The helper itself: every table is created, the student ones included.
func TestNewTestDBHoldsStudentTables(t *testing.T) {
	db := newTestDB(t)
	instructor := models.User{Username: "ins", FullName: "Instruktur Uji", Role: "instructor"}
	if err := db.Create(&instructor).Error; err != nil {
		t.Fatal(err)
	}
	student := models.Student{Name: "Murid Uji", InstructorID: instructor.ID, TotalQuotaHours: 10,
		RemainingQuotaHours: 10, WhatsApp: "6281234567890", Gender: "female", IsActive: true}
	if err := db.Create(&student).Error; err != nil {
		t.Fatal(err)
	}
	plan := models.LearningPlan{InstructorID: instructor.ID, StudentID: student.ID,
		ScheduledDate: time.Now(), StartTime: "09:00", EndTime: "10:00", Status: "planned"}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	var got models.LearningPlan
	if err := db.Preload("Student").First(&got, plan.ID).Error; err != nil || got.Student.Name != "Murid Uji" {
		t.Fatalf("reading the lesson back: %+v, %v", got, err)
	}
}

// asUser is who a test request is made as: what auth.AuthMiddleware would
// have put on the context from a valid token. The zero value is anonymous.
type asUser struct {
	ID   uint
	Role string
}

// callHandler serves one request to h, mounted at route (gin syntax, e.g.
// "/plans/:id"), as the given user. body is JSON, or "" for none.
func callHandler(t *testing.T, h gin.HandlerFunc, method, route, path, body string, as asUser) *httptest.ResponseRecorder {
	t.Helper()
	r := gin.New()
	r.Handle(method, route, func(c *gin.Context) {
		if as.ID != 0 {
			c.Set("userID", as.ID)
			c.Set("role", as.Role)
		}
		h(c)
	})
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// decodeJSON reads a recorder's body into a map, failing the test on bad JSON.
func decodeJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not a JSON object (%d): %s", w.Code, w.Body.String())
	}
	return out
}

// seedInstructor and seedStudent create the rows most scheduling tests need.
func seedInstructor(t *testing.T, db *gorm.DB, username string) models.User {
	t.Helper()
	u := models.User{Username: username, FullName: "Instruktur " + username, Role: "instructor"}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func seedStudent(t *testing.T, db *gorm.DB, name string, instructorID uint, quota float64) models.Student {
	t.Helper()
	s := models.Student{Name: name, InstructorID: instructorID, TotalQuotaHours: quota,
		RemainingQuotaHours: quota, WhatsApp: "62812" + fmt.Sprintf("%08d", len(name)*1000+int(instructorID)),
		Gender: "male", IsActive: true}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

// End to end through a real handler on the test database: the double-booking
// rule refuses a second student in the same instructor's slot.
func TestAdminCreateLearningPlanRefusesInstructorClash(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins1")
	a := seedStudent(t, db, "Ani", ins.ID, 10)
	b := seedStudent(t, db, "Budi", ins.ID, 10)
	manager := asUser{ID: 99, Role: "manager"}
	day := time.Now().AddDate(0, 0, 7).Format("2006-01-02")

	book := func(studentID uint, start, end string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"student_id":%d,"scheduled_date":%q,"start_time":%q,"end_time":%q}`, studentID, day, start, end)
		return callHandler(t, AdminCreateLearningPlan, http.MethodPost, "/plans", "/plans", body, manager)
	}
	if w := book(a.ID, "09:00", "10:00"); w.Code != http.StatusCreated {
		t.Fatalf("first booking: %d %s", w.Code, w.Body.String())
	}
	w := book(b.ID, "09:30", "10:30")
	if w.Code != http.StatusConflict || !strings.Contains(decodeJSON(t, w)["error"].(string), "Instruktur sudah mengajar Ani") {
		t.Fatalf("clashing booking: %d %s", w.Code, w.Body.String())
	}
	if w := book(b.ID, "10:00", "11:00"); w.Code != http.StatusCreated {
		t.Fatalf("back-to-back booking: %d %s", w.Code, w.Body.String())
	}
}
