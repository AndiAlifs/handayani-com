package seed

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/handlers"
	"handayani-core/models"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// pplSeedDB is a fresh database holding every table the seeders write,
// installed as database.DB for the test.
func pplSeedDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"),
		&gorm.Config{Logger: logger.Discard, NowFunc: func() time.Time { return time.Now().Local() }})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.User{}, &models.Attendance{}, &models.LeaveRequest{},
		&models.OfficeLocation{}, &models.ManagerOffice{}, &models.SystemSettings{},
		&models.Student{}, &models.StudentSession{}, &models.LearningPlan{},
		&models.CourseCategory{}, &models.Course{}); err != nil {
		t.Fatal(err)
	}
	prev := database.DB
	database.DB = db
	t.Cleanup(func() {
		database.DB = prev
		_ = sqlDB.Close()
	})
	return db
}

func pplLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

var pplCallbackSeq atomic.Int64

// pplFailCreates makes every insert into table fail.
func pplFailCreates(t *testing.T, db *gorm.DB, table string) {
	t.Helper()
	name := fmt.Sprintf("ppl_fail_create_%d", pplCallbackSeq.Add(1))
	if err := db.Callback().Create().Before("gorm:create").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == table {
			_ = tx.AddError(errors.New("insert refused"))
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func pplCount(t *testing.T, db *gorm.DB, model interface{}, where ...interface{}) int64 {
	t.Helper()
	var n int64
	q := db.Model(model)
	if len(where) > 0 {
		q = q.Where(where[0], where[1:]...)
	}
	if err := q.Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

// pplUser inserts a user directly, skipping bcrypt for speed.
func pplUser(t *testing.T, db *gorm.DB, username, role string) models.User {
	t.Helper()
	u := models.User{Username: username, FullName: username, PasswordHash: "x", Role: role}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func pplPoolSize() int {
	n := 0
	for _, pool := range instructorStudentPools {
		n += len(pool)
	}
	return n
}

// A fresh install gets the whole demo dataset, and a restart adds nothing:
// every seeder is insert-only and keyed so it can run on every boot.
func TestPplRunAllSeedsOnceAndIsIdempotent(t *testing.T) {
	db := pplSeedDB(t)
	t.Setenv("SEED_ADMIN_PASSWORD", "")
	buf := pplLog(t)

	if err := RunAll(true); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(buf.String(), "insecure default password") {
		t.Error("no warning for the default admin passwords")
	}
	if n := pplCount(t, db, &models.User{}, "role = ?", "manager"); n != 3 {
		t.Errorf("%d managers, want 3", n)
	}
	var admin, admin2 models.User
	db.Where("username = ?", "admin").First(&admin)
	db.Where("username = ?", "admin2").First(&admin2)
	if !admin.IsSuperAdmin || admin2.IsSuperAdmin {
		t.Errorf("super admin flags: admin=%v admin2=%v", admin.IsSuperAdmin, admin2.IsSuperAdmin)
	}
	if bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte("admin")) != nil {
		t.Error("admin's password is not the documented default")
	}
	if n := pplCount(t, db, &models.User{}, "role = ?", "instructor"); n != 9 {
		t.Errorf("%d instructors, want 9", n)
	}
	if n := pplCount(t, db, &models.OfficeLocation{}); n != 7 {
		t.Errorf("%d offices, want 7", n)
	}
	if n := pplCount(t, db, &models.ManagerOffice{}); n != 7 {
		t.Errorf("%d office assignments, want 7", n)
	}
	if n := pplCount(t, db, &models.ManagerOffice{}, "manager_id = ?", admin.ID); n != 2 {
		t.Errorf("admin manages %d offices, want 2", n)
	}
	if n := pplCount(t, db, &models.User{}, "role = ?", "employee"); n != 8 {
		t.Errorf("%d employees, want karyawan1-7 plus hidayat", n)
	}
	var hidayat models.User
	db.Preload("Office").Where("username = ?", "hidayat").First(&hidayat)
	if hidayat.Office == nil || hidayat.Office.Name != "Kampus B" {
		t.Errorf("hidayat's office = %+v, want Kampus B", hidayat.Office)
	}
	if n := pplCount(t, db, &models.Student{}); n != int64(pplPoolSize()) {
		t.Errorf("%d students, want %d", n, pplPoolSize())
	}
	if n := pplCount(t, db, &models.LearningPlan{}); n != int64(pplPoolSize()) {
		t.Errorf("%d learning plans, want one per student", n)
	}
	if n := pplCount(t, db, &models.StudentSession{}, "check_out_time IS NOT NULL"); n != 9 {
		t.Errorf("%d completed sample sessions, want one per instructor", n)
	}
	if n := pplCount(t, db, &models.StudentSession{}, "check_out_time IS NULL"); n != 9 {
		t.Errorf("%d open sample sessions, want one per instructor", n)
	}
	if n := pplCount(t, db, &models.SystemSettings{}); n != 2 {
		t.Errorf("%d settings, want 2", n)
	}
	if n := pplCount(t, db, &models.CourseCategory{}); n != int64(len(handlers.DefaultCourseCategories())) {
		t.Errorf("%d categories, want the defaults", n)
	}
	if n := pplCount(t, db, &models.Attendance{}); n == 0 {
		t.Error("no attendance history was seeded")
	}

	tables := []interface{}{&models.User{}, &models.OfficeLocation{}, &models.ManagerOffice{},
		&models.Student{}, &models.LearningPlan{}, &models.StudentSession{}, &models.SystemSettings{},
		&models.CourseCategory{}}
	before := make([]int64, len(tables))
	for i, m := range tables {
		before[i] = pplCount(t, db, m)
	}
	buf.Reset()
	if err := RunAll(true); err != nil {
		t.Fatal(err)
	}
	for i, m := range tables {
		if after := pplCount(t, db, m); after != before[i] {
			t.Errorf("%T grew from %d to %d on a restart", m, before[i], after)
		}
	}
	for _, skip := range []string{"Admin user 'admin' already exists", "Instructor user 'instructor1' already exists",
		"Office 'Kantor Kendari' already exists", "Employee 'karyawan1' already exists",
		"Employee 'hidayat' already exists", "System setting 'session_duration_hours' already exists",
		"already exists for instructor", "Learning plan for"} {
		if !strings.Contains(buf.String(), skip) {
			t.Errorf("restart did not report %q", skip)
		}
	}
	pplAssertOneAttendancePerUserDay(t, db)
}

func pplAssertOneAttendancePerUserDay(t *testing.T, db *gorm.DB) {
	t.Helper()
	var rows []models.Attendance
	db.Find(&rows)
	seen := map[string]bool{}
	for _, a := range rows {
		key := fmt.Sprintf("%d|%s", a.UserID, a.ClockInTime.Local().Format("2006-01-02"))
		if seen[key] {
			t.Fatalf("user %d has two attendance rows on %s", a.UserID, a.ClockInTime.Format("2006-01-02"))
		}
		seen[key] = true
	}
}

// Without demo data an install gets only what it needs: the settings, the
// categories and one super admin, whose password must be supplied. No demo
// managers, instructors, offices, employees or students.
func TestPplRunAllWithoutDemo(t *testing.T) {
	db := pplSeedDB(t)
	pplLog(t)

	t.Setenv("SEED_ADMIN_PASSWORD", "")
	err := RunAll(false)
	if err == nil || !strings.Contains(err.Error(), "SEED_ADMIN_PASSWORD") {
		t.Fatalf("no admin password: err = %v, want it to name SEED_ADMIN_PASSWORD", err)
	}
	if n := pplCount(t, db, &models.User{}); n != 0 {
		t.Fatalf("%d users created without an admin password", n)
	}

	t.Setenv("SEED_ADMIN_PASSWORD", "ppl-prod-pass")
	if err := RunAll(false); err != nil {
		t.Fatal(err)
	}
	var users []models.User
	db.Find(&users)
	if len(users) != 1 || users[0].Username != "admin" || !users[0].IsSuperAdmin || users[0].Role != "manager" {
		t.Fatalf("users = %+v, want the one super admin", users)
	}
	if bcrypt.CompareHashAndPassword([]byte(users[0].PasswordHash), []byte("ppl-prod-pass")) != nil {
		t.Error("admin does not use SEED_ADMIN_PASSWORD")
	}
	for _, m := range []interface{}{&models.OfficeLocation{}, &models.Student{}, &models.LearningPlan{},
		&models.StudentSession{}, &models.Attendance{}} {
		if n := pplCount(t, db, m); n != 0 {
			t.Errorf("%T: %d demo rows seeded with demo off", m, n)
		}
	}
	if n := pplCount(t, db, &models.SystemSettings{}); n != 2 {
		t.Errorf("%d settings, want 2", n)
	}
	if n := pplCount(t, db, &models.CourseCategory{}); n != int64(len(handlers.DefaultCourseCategories())) {
		t.Errorf("%d categories, want the defaults", n)
	}

	// Once the admin exists the variable is no longer needed.
	t.Setenv("SEED_ADMIN_PASSWORD", "")
	if err := RunAll(false); err != nil {
		t.Fatalf("restart without the variable: %v", err)
	}
}

func TestPplSeedFirstAdminRefusesAnUnhashablePassword(t *testing.T) {
	db := pplSeedDB(t)
	pplLog(t)
	t.Setenv("SEED_ADMIN_PASSWORD", strings.Repeat("p", 73))
	if err := SeedFirstAdmin(); err == nil || !strings.Contains(err.Error(), "hashing") {
		t.Fatalf("err = %v, want a hashing error", err)
	}
	if n := pplCount(t, db, &models.User{}); n != 0 {
		t.Errorf("%d users created", n)
	}
}

// SEED_ADMIN_PASSWORD replaces the guessable defaults; one bcrypt refuses
// (over 72 bytes) means no admin is created rather than one with a bad hash.
func TestPplSeedSuperAdminsPassword(t *testing.T) {
	db := pplSeedDB(t)
	t.Setenv("SEED_ADMIN_PASSWORD", "ppl-strong-pass")
	pplLog(t)
	SeedSuperAdmins()
	var admins []models.User
	db.Where("role = ?", "manager").Find(&admins)
	if len(admins) != 3 {
		t.Fatalf("%d admins, want 3", len(admins))
	}
	for _, a := range admins {
		if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte("ppl-strong-pass")) != nil {
			t.Errorf("%s does not use SEED_ADMIN_PASSWORD", a.Username)
		}
	}

	db2 := pplSeedDB(t)
	t.Setenv("SEED_ADMIN_PASSWORD", strings.Repeat("p", 73))
	buf := pplLog(t)
	SeedSuperAdmins()
	if n := pplCount(t, db2, &models.User{}); n != 0 {
		t.Errorf("%d admins created with an unhashable password", n)
	}
	if !strings.Contains(buf.String(), "Failed to hash password for admin") {
		t.Errorf("hash failure not logged: %q", buf.String())
	}
}

// A refused insert is logged and skipped; the seeder carries on with the next
// row instead of aborting startup.
func TestPplSeedersSurviveRefusedInserts(t *testing.T) {
	db := pplSeedDB(t)
	t.Setenv("SEED_ADMIN_PASSWORD", "")
	buf := pplLog(t)
	SeedOffices()
	SeedSystemSettings()
	pplFailCreates(t, db, "users")
	pplFailCreates(t, db, "office_locations")
	pplFailCreates(t, db, "system_settings")
	db.Where("1 = 1").Delete(&models.SystemSettings{})
	SeedSuperAdmins()
	SeedInstructors()
	SeedEmployees()
	SeedSystemSettings()
	db.Where("name = ?", "Kampus A").Delete(&models.OfficeLocation{})
	SeedOffices()

	if n := pplCount(t, db, &models.User{}); n != 0 {
		t.Errorf("%d users despite every insert being refused", n)
	}
	for _, msg := range []string{"Failed to create admin user admin", "Failed to create instructor user instructor1",
		"Failed to create employee karyawan1", "Failed to create employee hidayat",
		"Failed to create system setting 'session_duration_hours'", "Failed to create office Kampus A"} {
		if !strings.Contains(buf.String(), msg) {
			t.Errorf("not logged: %q", msg)
		}
	}
}

type pplNoEntropy struct{}

func (pplNoEntropy) Read([]byte) (int, error) { return 0, errors.New("entropy source unavailable") }

// bcrypt draws its salt from crypto/rand. If that fails no account is created
// at all, rather than one with an unusable hash.
func TestPplSeedersSkipAccountsWhenHashingFails(t *testing.T) {
	db := pplSeedDB(t)
	buf := pplLog(t)
	SeedOffices()
	prev := rand.Reader
	rand.Reader = pplNoEntropy{}
	t.Cleanup(func() { rand.Reader = prev })

	SeedInstructors()
	SeedEmployees()

	rand.Reader = prev
	if n := pplCount(t, db, &models.User{}); n != 0 {
		t.Errorf("%d accounts created without a password hash", n)
	}
	for _, msg := range []string{"Failed to hash password for instructor1", "Failed to hash password for karyawan1",
		"Failed to hash password for hidayat"} {
		if !strings.Contains(buf.String(), msg) {
			t.Errorf("not logged: %q", msg)
		}
	}
}

func TestPplSeedDefaultOfficeAssignmentPreconditions(t *testing.T) {
	db := pplSeedDB(t)
	buf := pplLog(t)

	SeedDefaultOfficeAssignment()
	pplUser(t, db, "admin", "manager")
	SeedDefaultOfficeAssignment()
	pplUser(t, db, "admin2", "manager")
	SeedDefaultOfficeAssignment()
	pplUser(t, db, "admin_kendari", "manager")
	db.Create(&models.OfficeLocation{Name: "Satu", Latitude: 1, Longitude: 1, AllowedRadiusMeters: 1, ClockInTime: "08:00"})
	SeedDefaultOfficeAssignment()
	for _, msg := range []string{"Admin user not found", "Admin2 user not found",
		"Admin Kendari user not found", "Not enough offices"} {
		if !strings.Contains(buf.String(), msg) {
			t.Errorf("not logged: %q", msg)
		}
	}
	if n := pplCount(t, db, &models.ManagerOffice{}); n != 0 {
		t.Errorf("%d assignments made without the preconditions", n)
	}

	db.Where("1 = 1").Delete(&models.OfficeLocation{})
	SeedOffices()
	SeedDefaultOfficeAssignment()
	SeedDefaultOfficeAssignment()
	if n := pplCount(t, db, &models.ManagerOffice{}); n != 7 {
		t.Errorf("%d assignments after two runs, want 7", n)
	}

	if err := db.Migrator().DropTable(&models.OfficeLocation{}); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	SeedDefaultOfficeAssignment()
	SeedEmployees()
	if !strings.Contains(buf.String(), "No offices found, skipping assignment") ||
		!strings.Contains(buf.String(), "Not enough offices found, skipping employee creation") {
		t.Errorf("log: %q", buf.String())
	}
}

// Attendance history: at most one row per employee per day, status counts
// bounded per run, and only an approved row names the office that approved it.
func TestPplSeedAttendanceRecords(t *testing.T) {
	db := pplSeedDB(t)
	buf := pplLog(t)

	SeedAttendanceRecords()
	if !strings.Contains(buf.String(), "No employees found") {
		t.Errorf("empty roster not reported: %q", buf.String())
	}
	for i := 1; i <= 8; i++ {
		pplUser(t, db, fmt.Sprintf("emp%d", i), "employee")
	}
	buf.Reset()
	SeedAttendanceRecords()
	if !strings.Contains(buf.String(), "No offices found, skipping attendance records") {
		t.Errorf("missing offices not reported: %q", buf.String())
	}
	SeedOffices()

	// Status and lateness are random; a few runs make every kind certain to
	// appear, and each run must keep its own bounds.
	sawRejected, sawPending := false, false
	for round := 0; round < 20 && !(sawRejected && sawPending); round++ {
		db.Where("1 = 1").Delete(&models.Attendance{})
		SeedAttendanceRecords()
		var rows []models.Attendance
		db.Find(&rows)
		if len(rows) < 7*6 || len(rows) > 7*8 {
			t.Fatalf("round %d: %d records, want 6-7 employees on each of 7 days", round, len(rows))
		}
		rejected, pending := 0, 0
		for _, a := range rows {
			switch a.Status {
			case "rejected":
				rejected++
			case "pending":
				pending++
			}
			if (a.Status == "approved") != (a.ApprovedOfficeID != nil) {
				t.Fatalf("status %s with approved office %v", a.Status, a.ApprovedOfficeID)
			}
			if a.IsLate != (a.MinutesLate > 0) {
				t.Fatalf("is_late=%v with %d minutes late", a.IsLate, a.MinutesLate)
			}
			if a.ClockOutTime != nil && (a.WorkHours == nil || *a.WorkHours < 8 || *a.WorkHours > 9) {
				t.Fatalf("clocked-out row with work hours %v", a.WorkHours)
			}
		}
		if rejected > 3 || pending > 3 {
			t.Fatalf("round %d: %d rejected / %d pending, want at most 3 each", round, rejected, pending)
		}
		sawRejected = sawRejected || rejected > 0
		sawPending = sawPending || pending > 0
	}
	if !sawRejected || !sawPending {
		t.Errorf("20 runs never produced rejected=%v pending=%v rows", sawRejected, sawPending)
	}

	buf.Reset()
	SeedAttendanceRecords()
	if !strings.Contains(buf.String(), "already exists, skipping") {
		t.Error("existing day rows were not skipped")
	}
	pplAssertOneAttendancePerUserDay(t, db)

	pplFailCreates(t, db, "attendances")
	db.Where("1 = 1").Delete(&models.Attendance{})
	buf.Reset()
	SeedAttendanceRecords()
	if !strings.Contains(buf.String(), "Failed to create attendance record") ||
		!strings.Contains(buf.String(), "Created 0 attendance records") {
		t.Errorf("refused inserts not reported: %q", buf.String())
	}

	if err := db.Migrator().DropTable(&models.OfficeLocation{}); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	SeedAttendanceRecords()
	if !strings.Contains(buf.String(), "No offices found, skipping attendance records") {
		t.Errorf("unreadable offices not reported: %q", buf.String())
	}
	if err := db.Migrator().DropTable(&models.User{}); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	SeedAttendanceRecords()
	if !strings.Contains(buf.String(), "No employees found") {
		t.Errorf("unreadable users not reported: %q", buf.String())
	}
}

func TestPplSeedInstructorStudentsAndPlans(t *testing.T) {
	t.Run("no instructors", func(t *testing.T) {
		pplSeedDB(t)
		buf := pplLog(t)
		SeedInstructorStudentsAndPlans()
		if !strings.Contains(buf.String(), "No instructor users found") {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("users unreadable", func(t *testing.T) {
		db := pplSeedDB(t)
		buf := pplLog(t)
		_ = db.Migrator().DropTable(&models.User{})
		SeedInstructorStudentsAndPlans()
		if !strings.Contains(buf.String(), "Failed to load instructors") {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("instructor without a pool", func(t *testing.T) {
		db := pplSeedDB(t)
		buf := pplLog(t)
		pplUser(t, db, "instruktur_baru", "instructor")
		SeedInstructorStudentsAndPlans()
		if pplCount(t, db, &models.Student{}) != 0 || !strings.Contains(buf.String(), "No student pool defined") {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("pool seeded with plans and sample sessions", func(t *testing.T) {
		db := pplSeedDB(t)
		pplLog(t)
		ins := pplUser(t, db, "instructor1", "instructor")
		// The first pool member already exists with too little quota for the
		// 1.5 h sample session: their balance must not go negative.
		low := models.Student{Name: "Aulia Rahman", InstructorID: ins.ID, TotalQuotaHours: 1,
			RemainingQuotaHours: 1, Gender: "male", IsActive: true}
		db.Create(&low)
		SeedInstructorStudentsAndPlans()

		if n := pplCount(t, db, &models.Student{}, "instructor_id = ?", ins.ID); n != 3 {
			t.Errorf("%d students, want the pool of 3", n)
		}
		var got models.Student
		db.First(&got, low.ID)
		if got.RemainingQuotaHours != 1 {
			t.Errorf("low-quota student's balance changed to %v", got.RemainingQuotaHours)
		}
		var planned, completed int64
		db.Model(&models.LearningPlan{}).Where("status = ?", "planned").Count(&planned)
		db.Model(&models.LearningPlan{}).Where("status = ?", "completed").Count(&completed)
		if planned != 2 || completed != 1 {
			t.Errorf("plans planned=%d completed=%d, want alternating 2/1", planned, completed)
		}
		var open models.StudentSession
		db.Preload("Student").Where("check_out_time IS NULL").First(&open)
		if open.Student.Name != "Nadia Putri" {
			t.Errorf("open session is for %q, want the second student", open.Student.Name)
		}
	})
	t.Run("deducts the sample session from a funded student", func(t *testing.T) {
		db := pplSeedDB(t)
		pplLog(t)
		pplUser(t, db, "instruktur_bambang", "instructor")
		SeedInstructorStudentsAndPlans()
		var first models.Student
		db.Where("name = ?", "Andi Setiawan").First(&first)
		if first.RemainingQuotaHours != 18.5 {
			t.Errorf("first student has %v h left, want 20 - 1.5", first.RemainingQuotaHours)
		}
	})
	t.Run("refused student inserts", func(t *testing.T) {
		db := pplSeedDB(t)
		buf := pplLog(t)
		pplUser(t, db, "instructor1", "instructor")
		pplFailCreates(t, db, "students")
		SeedInstructorStudentsAndPlans()
		if !strings.Contains(buf.String(), "Failed to create student 'Aulia Rahman'") ||
			!strings.Contains(buf.String(), "No students available for instructor 'instructor1'") {
			t.Errorf("log: %q", buf.String())
		}
		if pplCount(t, db, &models.LearningPlan{}) != 0 {
			t.Error("plans created with no students")
		}
	})
	t.Run("refused plan and session inserts", func(t *testing.T) {
		db := pplSeedDB(t)
		buf := pplLog(t)
		pplUser(t, db, "instructor1", "instructor")
		pplFailCreates(t, db, "learning_plans")
		pplFailCreates(t, db, "student_sessions")
		SeedInstructorStudentsAndPlans()
		for _, msg := range []string{"Failed to create learning plan for 'Aulia Rahman'",
			"Failed to create completed sample session", "Failed to create active sample session"} {
			if !strings.Contains(buf.String(), msg) {
				t.Errorf("not logged: %q", msg)
			}
		}
	})
	t.Run("one usable student gets only the completed session", func(t *testing.T) {
		db := pplSeedDB(t)
		pplLog(t)
		ins := pplUser(t, db, "instructor1", "instructor")
		db.Create(&models.Student{Name: "Aulia Rahman", InstructorID: ins.ID, TotalQuotaHours: 24,
			RemainingQuotaHours: 24, Gender: "male", IsActive: true})
		pplFailCreates(t, db, "students")
		SeedInstructorStudentsAndPlans()
		if n := pplCount(t, db, &models.StudentSession{}); n != 1 {
			t.Errorf("%d sessions, want just the completed one", n)
		}
		if n := pplCount(t, db, &models.StudentSession{}, "check_out_time IS NULL"); n != 0 {
			t.Errorf("an open session was seeded for a one-student instructor")
		}
	})
	t.Run("existing sessions are not duplicated", func(t *testing.T) {
		db := pplSeedDB(t)
		pplLog(t)
		pplUser(t, db, "instructor1", "instructor")
		SeedInstructorStudentsAndPlans()
		SeedInstructorStudentsAndPlans()
		if n := pplCount(t, db, &models.StudentSession{}); n != 2 {
			t.Errorf("%d sessions after two runs, want 2", n)
		}
	})
	t.Run("no students means no sessions", func(t *testing.T) {
		db := pplSeedDB(t)
		seedInstructorSampleSessions(models.User{ID: 1}, nil)
		if n := pplCount(t, db, &models.StudentSession{}); n != 0 {
			t.Errorf("%d sessions for an empty roster", n)
		}
	})
}

// The category seeder's failure paths: an unreadable category table skips
// seeding outright, refused inserts are logged per category, and a missing
// courses table skips only the adoption pass.
func TestPplSeedCourseCategoriesFailures(t *testing.T) {
	t.Run("category table unreadable", func(t *testing.T) {
		db := pplSeedDB(t)
		buf := pplLog(t)
		_ = db.Migrator().DropTable(&models.CourseCategory{})
		SeedCourseCategories()
		if !strings.Contains(buf.String(), "Course category seeding skipped") {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("refused inserts", func(t *testing.T) {
		db := pplSeedDB(t)
		buf := pplLog(t)
		db.Create(&models.Course{Category: "Barista", Specifics: "Dasar"})
		pplFailCreates(t, db, "course_categories")
		SeedCourseCategories()
		if pplCount(t, db, &models.CourseCategory{}) != 0 {
			t.Error("categories written despite refused inserts")
		}
		if !strings.Contains(buf.String(), "Failed to seed course category") ||
			!strings.Contains(buf.String(), `Failed to adopt course category "Barista"`) {
			t.Errorf("log: %q", buf.String())
		}
	})
	t.Run("courses table missing", func(t *testing.T) {
		db := pplSeedDB(t)
		buf := pplLog(t)
		_ = db.Migrator().DropTable(&models.Course{})
		SeedCourseCategories()
		if pplCount(t, db, &models.CourseCategory{}) == 0 {
			t.Error("defaults were not seeded")
		}
		if !strings.Contains(buf.String(), "Course category adoption skipped") {
			t.Errorf("log: %q", buf.String())
		}
	})
}
