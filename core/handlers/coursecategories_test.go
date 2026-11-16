package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// CourseCategory and Course both migrate on sqlite — neither carries an
// association back to users.role, which is the MySQL enum that makes
// AutoMigrate(&Student{}) impossible. `students` is created by hand below
// because Student itself does carry that association.
func setupCategoryDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.CourseCategory{}, &models.Course{}); err != nil {
		t.Fatal(err)
	}
	// Only the columns activeStudentsInCategory actually reads.
	if err := db.Exec(`CREATE TABLE students (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		course_id INTEGER, is_active NUMERIC, deleted_at DATETIME
	)`).Error; err != nil {
		t.Fatal(err)
	}
	database.DB = db
	return db
}

func categoryRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/c", ListCourseCategories)
	r.POST("/c", CreateCourseCategory)
	r.PUT("/c/:id", UpdateCourseCategory)
	r.DELETE("/c/:id", DeleteCourseCategory)
	return r
}

func doJSON(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// Every shipped default must survive the validation a manager's edit faces.
// A default that cannot be re-saved is a trap: the manager opens the form,
// changes a tagline, and the save is rejected for a field they never touched.
func TestDefaultCategoriesPassValidation(t *testing.T) {
	for _, cat := range DefaultCourseCategories() {
		if msg := validateCourseCategory(cat); msg != "" {
			t.Errorf("shipped category %q is invalid: %s", cat.Name, msg)
		}
	}
}

// The landing page renders the icon by name; an unknown key renders nothing at
// all, so it is caught here rather than discovered as a blank card.
func TestValidateCourseCategoryRejectsUnknownIcon(t *testing.T) {
	cat := models.CourseCategory{Name: "Baru", Icon: "helicopter", QuotaUnit: models.QuotaUnitHours}
	if msg := validateCourseCategory(cat); msg == "" {
		t.Error("an unknown icon was accepted")
	}
}

// A typo'd unit silently becoming 'jam' is how a meetings-based course starts
// billing by the clock, so it is rejected rather than normalized.
func TestValidateCourseCategoryRejectsUnknownUnit(t *testing.T) {
	for _, unit := range []string{"", "hours", "Jam", "sesi"} {
		cat := models.CourseCategory{Name: "Baru", QuotaUnit: unit}
		if msg := validateCourseCategory(cat); msg == "" {
			t.Errorf("unit %q was accepted", unit)
		}
	}
}

func TestCreateCourseCategoryRejectsDuplicateName(t *testing.T) {
	setupCategoryDB(t)
	r := categoryRouter()

	body := `{"name":"Barista","icon":"book","quotaUnit":"pertemuan","isActive":true}`
	if w := doJSON(r, http.MethodPost, "/c", body); w.Code != http.StatusCreated {
		t.Fatalf("first create: %d (%s)", w.Code, w.Body.String())
	}
	if w := doJSON(r, http.MethodPost, "/c", body); w.Code != http.StatusConflict {
		t.Fatalf("duplicate name: %d, want 409", w.Code)
	}
}

// courses.category holds the NAME, so a rename has to carry the courses with
// it or every course in the category is orphaned from its icon, tagline and
// quota unit.
func TestRenamingACategoryCascadesToCourses(t *testing.T) {
	db := setupCategoryDB(t)
	r := categoryRouter()

	cat := models.CourseCategory{Name: "Komputer", Icon: "laptop", QuotaUnit: models.QuotaUnitMeetings, IsActive: true}
	db.Create(&cat)
	db.Create(&models.Course{Category: "Komputer", Specifics: "Office Dasar"})
	db.Create(&models.Course{Category: "Menjahit", Specifics: "Dasar"})

	w := doJSON(r, http.MethodPut, "/c/1",
		`{"name":"Komputer & Digital","icon":"laptop","quotaUnit":"pertemuan","isActive":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", w.Code, w.Body.String())
	}

	var moved int64
	db.Model(&models.Course{}).Where("category = ?", "Komputer & Digital").Count(&moved)
	if moved != 1 {
		t.Errorf("%d course(s) followed the rename, want 1", moved)
	}
	// A different category must not be dragged along.
	var untouched int64
	db.Model(&models.Course{}).Where("category = ?", "Menjahit").Count(&untouched)
	if untouched != 1 {
		t.Errorf("an unrelated category's courses were rewritten")
	}
}

// The important one. Flipping the unit would reinterpret every enrolled
// student's balance — 24 hours becomes 24 meetings — with no error and no log,
// and no way back without knowing what the numbers were. Refused, not warned.
func TestQuotaUnitCannotChangeWhileStudentsAreEnrolled(t *testing.T) {
	db := setupCategoryDB(t)
	r := categoryRouter()

	db.Create(&models.CourseCategory{Name: "Mengemudi", Icon: "car", QuotaUnit: models.QuotaUnitHours, IsActive: true})
	course := models.Course{Category: "Mengemudi", Specifics: "Manual"}
	db.Create(&course)
	db.Exec(`INSERT INTO students (course_id, is_active) VALUES (?, 1)`, course.ID)

	w := doJSON(r, http.MethodPut, "/c/1",
		`{"name":"Mengemudi","icon":"car","quotaUnit":"pertemuan","isActive":true}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409 (%s)", w.Code, w.Body.String())
	}

	var after models.CourseCategory
	db.First(&after, 1)
	if after.QuotaUnit != models.QuotaUnitHours {
		t.Fatalf("unit changed to %q despite the refusal", after.QuotaUnit)
	}
}

// The guard must not block ordinary edits. An archived student is not enrolled,
// so their old balance cannot be misread by a change made now.
func TestQuotaUnitChangesWhenOnlyArchivedStudentsRemain(t *testing.T) {
	db := setupCategoryDB(t)
	r := categoryRouter()

	db.Create(&models.CourseCategory{Name: "Menjahit", Icon: "scissors", QuotaUnit: models.QuotaUnitHours, IsActive: true})
	course := models.Course{Category: "Menjahit", Specifics: "Dasar"}
	db.Create(&course)
	db.Exec(`INSERT INTO students (course_id, is_active) VALUES (?, 0)`, course.ID)

	w := doJSON(r, http.MethodPut, "/c/1",
		`{"name":"Menjahit","icon":"scissors","quotaUnit":"pertemuan","isActive":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var after models.CourseCategory
	db.First(&after, 1)
	if after.QuotaUnit != models.QuotaUnitMeetings {
		t.Errorf("unit = %q, want pertemuan", after.QuotaUnit)
	}
}

// courses.duration is rendered in the category's unit, so a unit change has to
// re-render it or the landing page and the RAG sync keep the old word.
func TestChangingTheUnitRerendersCourseDurations(t *testing.T) {
	db := setupCategoryDB(t)
	r := categoryRouter()

	db.Create(&models.CourseCategory{Name: "Komputer", Icon: "laptop", QuotaUnit: models.QuotaUnitHours, IsActive: true})
	db.Create(&models.Course{Category: "Komputer", Specifics: "Office", DurationValue: 10, Duration: "10 Pertemuan (10 Jam)"})
	// A legacy row nobody has re-entered keeps its free text.
	db.Create(&models.Course{Category: "Komputer", Specifics: "Lama", Duration: "2 Bulan"})

	w := doJSON(r, http.MethodPut, "/c/1",
		`{"name":"Komputer","icon":"laptop","quotaUnit":"pertemuan","isActive":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", w.Code, w.Body.String())
	}

	var office, legacy models.Course
	db.Where("specifics = ?", "Office").First(&office)
	db.Where("specifics = ?", "Lama").First(&legacy)
	if office.Duration != "10 Pertemuan" {
		t.Errorf("duration = %q after the unit change, want 10 Pertemuan", office.Duration)
	}
	if legacy.Duration != "2 Bulan" {
		t.Errorf("legacy free text was overwritten with %q", legacy.Duration)
	}
}

// An instructor's mapping to a deleted course must go with the course: a
// leftover row makes them "restricted" to nothing, which the murid picker
// reads as never offering them at all.
func TestDeletingACourseRemovesItsInstructorMappings(t *testing.T) {
	db := setupCategoryDB(t)
	if err := db.AutoMigrate(&models.InstructorCourse{}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.DELETE("/courses/:id", DeleteCourse)

	course := models.Course{Category: "Komputer", Specifics: "Office"}
	db.Create(&course)
	db.Create(&models.InstructorCourse{InstructorID: 7, CourseID: course.ID})
	db.Create(&models.InstructorCourse{InstructorID: 7, CourseID: course.ID + 100})

	if w := doJSON(r, http.MethodDelete, "/courses/1", ""); w.Code != http.StatusNoContent {
		t.Fatalf("status %d (%s)", w.Code, w.Body.String())
	}
	var left []models.InstructorCourse
	db.Find(&left)
	if len(left) != 1 || left[0].CourseID != course.ID+100 {
		t.Errorf("mappings after delete = %+v, want only the unrelated one", left)
	}
}

// With the course gone QuotaUnitFor falls back to hours, so deleting a course
// with active students would start billing a meetings student by the clock.
// Moving it across units would reinterpret their balance the same way.
func TestCourseWithActiveStudentsKeepsItsUnit(t *testing.T) {
	db := setupCategoryDB(t)
	if err := db.AutoMigrate(&models.InstructorCourse{}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.PUT("/courses/:id", UpdateCourse)
	r.DELETE("/courses/:id", DeleteCourse)

	db.Create(&models.CourseCategory{Name: "Menjahit", Icon: "scissors", QuotaUnit: models.QuotaUnitMeetings, IsActive: true})
	db.Create(&models.CourseCategory{Name: "Mengemudi", Icon: "car", QuotaUnit: models.QuotaUnitHours, IsActive: true})
	db.Create(&models.CourseCategory{Name: "Komputer", Icon: "laptop", QuotaUnit: models.QuotaUnitMeetings, IsActive: true})
	course := models.Course{Category: "Menjahit", Specifics: "Dasar", DurationValue: 8}
	db.Create(&course)
	db.Exec(`INSERT INTO students (course_id, is_active) VALUES (?, 1)`, course.ID)

	if w := doJSON(r, http.MethodDelete, "/courses/1", ""); w.Code != http.StatusConflict {
		t.Fatalf("delete with an active student: %d, want 409", w.Code)
	}
	if w := doJSON(r, http.MethodPut, "/courses/1",
		`{"category":"Mengemudi","specifics":"Dasar","durationValue":8}`); w.Code != http.StatusConflict {
		t.Fatalf("move to an hours category: %d, want 409", w.Code)
	}
	// Same unit is fine: the balance means the same thing there.
	if w := doJSON(r, http.MethodPut, "/courses/1",
		`{"category":"Komputer","specifics":"Dasar","durationValue":8}`); w.Code != http.StatusOK {
		t.Fatalf("move to another meetings category: %d, want 200", w.Code)
	}

	// Once the student is archived both are allowed.
	db.Exec(`UPDATE students SET is_active = 0`)
	if w := doJSON(r, http.MethodDelete, "/courses/1", ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete with only archived students: %d, want 204", w.Code)
	}
}

// Deleting a category still in use would leave its courses with no quota unit,
// which silently reverts their students' balances to being read as hours.
func TestDeletingACategoryInUseIsRefused(t *testing.T) {
	db := setupCategoryDB(t)
	r := categoryRouter()

	db.Create(&models.CourseCategory{Name: "Komputer", Icon: "laptop", QuotaUnit: models.QuotaUnitMeetings, IsActive: true})
	db.Create(&models.Course{Category: "Komputer", Specifics: "Office"})

	if w := doJSON(r, http.MethodDelete, "/c/1", ""); w.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409", w.Code)
	}

	// Empty it and the delete goes through.
	db.Where("category = ?", "Komputer").Delete(&models.Course{})
	if w := doJSON(r, http.MethodDelete, "/c/1", ""); w.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", w.Code)
	}
}

// The admin screen and the landing page share this endpoint, so a retired
// category must still be listed — with its flag — or it becomes uneditable
// while its courses are still attached to it.
func TestListIncludesInactiveCategories(t *testing.T) {
	db := setupCategoryDB(t)
	r := categoryRouter()
	db.Create(&models.CourseCategory{Name: "Lama", Icon: "book", QuotaUnit: models.QuotaUnitHours, IsActive: false})

	w := doJSON(r, http.MethodGet, "/c", "")
	if !strings.Contains(w.Body.String(), `"name":"Lama"`) {
		t.Fatalf("inactive category missing from the list: %s", w.Body.String())
	}
}

// The course handler writes courses.duration from the numeric value, and is
// its only writer — which is what keeps the two from drifting. The value is
// meetings for every category; an hours-based one also states the hours that
// buys. A zero value means a legacy row whose free text must be left alone
// rather than overwritten with "0 jam".
func TestRenderCourseDuration(t *testing.T) {
	cases := []struct {
		meetings int
		unit     string
		hpm      float64
		want     string
	}{
		{10, models.QuotaUnitHours, 1, "10 Pertemuan (10 Jam)"},
		{10, models.QuotaUnitHours, 1.5, "10 Pertemuan (15 Jam)"},
		{5, models.QuotaUnitHours, 2.5, "5 Pertemuan (12,5 Jam)"},
		{3, models.QuotaUnitHours, 0.75, "3 Pertemuan (2,25 Jam)"},
		// A missing setting reads as the shipped one hour, never as zero.
		{8, "", 0, "8 Pertemuan (8 Jam)"},
		// A meetings category ignores the setting entirely.
		{10, models.QuotaUnitMeetings, 1.5, "10 Pertemuan"},
		{0, models.QuotaUnitHours, 1, ""},
		{-3, models.QuotaUnitMeetings, 1, ""},
	}
	for _, c := range cases {
		if got := renderCourseDuration(c.meetings, c.unit, c.hpm); got != c.want {
			t.Errorf("renderCourseDuration(%d, %q, %v) = %q, want %q", c.meetings, c.unit, c.hpm, got, c.want)
		}
	}
}

// The user-confirmed rule: a driving course is sold in meetings, and hours
// per meeting decides the hours that buys. Changing the setting must carry
// every course in the category with it, or the landing page keeps promising
// the old hours.
func TestChangingHoursPerMeetingRerendersCourseDurations(t *testing.T) {
	db := setupCategoryDB(t)
	r := categoryRouter()

	db.Create(&models.CourseCategory{Name: "Mengemudi", Icon: "car", QuotaUnit: models.QuotaUnitHours, HoursPerMeeting: 1, IsActive: true})
	db.Create(&models.Course{Category: "Mengemudi", Specifics: "Manual", DurationValue: 10, Duration: "10 Pertemuan (10 Jam)"})
	db.Create(&models.Course{Category: "Menjahit", Specifics: "Dasar", DurationValue: 10, Duration: "10 Pertemuan"})

	w := doJSON(r, http.MethodPut, "/c/1",
		`{"name":"Mengemudi","icon":"car","quotaUnit":"jam","hoursPerMeeting":1.5,"isActive":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", w.Code, w.Body.String())
	}

	var manual, other models.Course
	db.Where("specifics = ?", "Manual").First(&manual)
	db.Where("specifics = ?", "Dasar").First(&other)
	if manual.Duration != "10 Pertemuan (15 Jam)" {
		t.Errorf("duration = %q, want 10 Pertemuan (15 Jam)", manual.Duration)
	}
	if manual.DurationValue != 10 {
		t.Errorf("meetings changed to %d; only the hours should follow the setting", manual.DurationValue)
	}
	if other.Duration != "10 Pertemuan" {
		t.Errorf("another category's course was rewritten to %q", other.Duration)
	}

	// A later save that does not mention the setting keeps it rather than
	// resetting it to zero or to one.
	if w := doJSON(r, http.MethodPut, "/c/1",
		`{"name":"Mengemudi","icon":"car","quotaUnit":"jam","isActive":true}`); w.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", w.Code, w.Body.String())
	}
	var stored models.CourseCategory
	db.First(&stored, 1)
	if stored.HoursPerMeeting != 1.5 {
		t.Errorf("hours per meeting = %v after a save without it, want 1.5 kept", stored.HoursPerMeeting)
	}
}

func TestCreateCourseCategoryDefaultsHoursPerMeetingToOne(t *testing.T) {
	db := setupCategoryDB(t)
	r := categoryRouter()

	if w := doJSON(r, http.MethodPost, "/c",
		`{"name":"Otomotif","icon":"car","quotaUnit":"jam","isActive":true}`); w.Code != http.StatusCreated {
		t.Fatalf("status %d (%s)", w.Code, w.Body.String())
	}
	var stored models.CourseCategory
	db.Where("name = ?", "Otomotif").First(&stored)
	if stored.HoursPerMeeting != 1 {
		t.Errorf("hours per meeting = %v, want the shipped 1", stored.HoursPerMeeting)
	}
}

// Zero would sell a course that grants no hours; the ceiling catches a value
// typed in minutes. A meetings category never converts, so it is not checked.
func TestValidateCourseCategoryHoursPerMeeting(t *testing.T) {
	for _, hpm := range []float64{0, -1, 12.5, 60} {
		cat := models.CourseCategory{Name: "Mengemudi", QuotaUnit: models.QuotaUnitHours, HoursPerMeeting: hpm}
		if msg := validateCourseCategory(cat); msg == "" {
			t.Errorf("hours per meeting %v was accepted", hpm)
		}
	}
	for _, hpm := range []float64{0.25, 1, 1.5, 12} {
		cat := models.CourseCategory{Name: "Mengemudi", QuotaUnit: models.QuotaUnitHours, HoursPerMeeting: hpm}
		if msg := validateCourseCategory(cat); msg != "" {
			t.Errorf("hours per meeting %v was rejected: %s", hpm, msg)
		}
	}
	meetings := models.CourseCategory{Name: "Menjahit", QuotaUnit: models.QuotaUnitMeetings}
	if msg := validateCourseCategory(meetings); msg != "" {
		t.Errorf("a meetings category was held to the hours rule: %s", msg)
	}
}

// The boot step converts only text the old code or the old catalogue wrote
// from the same number. Months included: the catalogue no longer sells by the
// month, and the owner chose to keep each number as the session count until
// a manager corrects it — so "3 Bulan" becomes "3 Pertemuan".
func TestRenderLegacyCourseDurations(t *testing.T) {
	db := setupCategoryDB(t)
	db.Create(&models.CourseCategory{Name: "Mengemudi", Icon: "car", QuotaUnit: models.QuotaUnitHours, HoursPerMeeting: 1, IsActive: true})
	db.Create(&models.CourseCategory{Name: "Menjahit", Icon: "scissors", QuotaUnit: models.QuotaUnitMeetings, IsActive: true})

	rows := []models.Course{
		{Category: "Mengemudi", Specifics: "legacy-meetings", DurationValue: 10, Duration: "10 Pertemuan"},
		{Category: "Mengemudi", Specifics: "old-renderer", DurationValue: 24, Duration: "24 Jam"},
		{Category: "Mengemudi", Specifics: "already", DurationValue: 5, Duration: "5 Pertemuan (5 Jam)"},
		{Category: "Mengemudi", Specifics: "mismatch", DurationValue: 8, Duration: "10 Pertemuan"},
		{Category: "Menjahit", Specifics: "months", DurationValue: 3, Duration: "3 Bulan"},
		// An hours-based category's month text gets its hours too.
		{Category: "Mengemudi", Specifics: "months-hours", DurationValue: 2, Duration: "2 Bulan"},
		{Category: "Menjahit", Specifics: "meetings", DurationValue: 6, Duration: "6 Pertemuan"},
		{Category: "Menjahit", Specifics: "unentered", DurationValue: 0, Duration: "Sesuai jadwal"},
	}
	for i := range rows {
		db.Create(&rows[i])
	}

	want := map[string]string{
		"legacy-meetings": "10 Pertemuan (10 Jam)",
		"old-renderer":    "24 Pertemuan (24 Jam)",
		"already":         "5 Pertemuan (5 Jam)",
		// Text that does not describe its own number is not ours to rewrite.
		"mismatch":     "10 Pertemuan",
		"months":       "3 Pertemuan",
		"months-hours": "2 Pertemuan (2 Jam)",
		"meetings":     "6 Pertemuan",
		"unentered":    "Sesuai jadwal",
	}
	check := func(round string) {
		for specifics, w := range want {
			var c models.Course
			db.Where("specifics = ?", specifics).First(&c)
			if c.Duration != w {
				t.Errorf("%s: %s = %q, want %q", round, specifics, c.Duration, w)
			}
		}
	}

	RenderLegacyCourseDurations()
	check("first boot")
	// It runs on every boot, so a second pass must change nothing.
	RenderLegacyCourseDurations()
	check("second boot")
}
