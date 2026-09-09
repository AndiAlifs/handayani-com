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
// its only writer — which is what keeps the two from drifting. A zero value
// means a legacy row whose free text must be left alone rather than
// overwritten with "0 jam".
func TestRenderCourseDuration(t *testing.T) {
	cases := []struct {
		value int
		unit  string
		want  string
	}{
		{24, models.QuotaUnitHours, "24 Jam"},
		{10, models.QuotaUnitMeetings, "10 Pertemuan"},
		{8, "", "8 Jam"},
		{0, models.QuotaUnitHours, ""},
		{-3, models.QuotaUnitMeetings, ""},
	}
	for _, c := range cases {
		if got := renderCourseDuration(c.value, c.unit); got != c.want {
			t.Errorf("renderCourseDuration(%d, %q) = %q, want %q", c.value, c.unit, got, c.want)
		}
	}
}
