package handlers

// Regression tests for two boolean columns that could be set but never
// cleared.
//
// Found live: hiding an instructor from the landing page had no effect. GORM
// omits a zero-value field carrying a `gorm:"default:..."` tag from both the
// INSERT and the ON DUPLICATE KEY UPDATE, so `false` never reached the
// database and the column kept its default of true. The tags are gone and the
// defaults live in code; these tests are what stops them coming back.

import (
	"testing"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func setupFlagDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.InstructorProfile{}, &models.CourseCategory{}); err != nil {
		t.Fatal(err)
	}
	database.DB = db
	return db
}

// The exact upsert UpdateInstructor performs. Extracted so the test exercises
// the real persistence path rather than a simplified one — the handler itself
// cannot be tested here because it reads models.User, whose role enum breaks
// AutoMigrate on sqlite.
func upsertProfile(db *gorm.DB, p models.InstructorProfile) error {
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"gender", "age", "vehicle", "transmission", "is_public",
		}),
	}).Create(&p).Error
}

// The bug, exactly: a manager hides an instructor, and they stay on the
// landing page.
func TestHidingAnInstructorPersists(t *testing.T) {
	db := setupFlagDB(t)

	if err := upsertProfile(db, models.InstructorProfile{
		UserID: 7, Gender: "Laki-laki", Age: 40, IsPublic: true,
	}); err != nil {
		t.Fatal(err)
	}

	// Now hide them.
	if err := upsertProfile(db, models.InstructorProfile{
		UserID: 7, Gender: "Laki-laki", Age: 40, IsPublic: false,
	}); err != nil {
		t.Fatal(err)
	}

	var stored models.InstructorProfile
	db.Where("user_id = ?", 7).First(&stored)
	if stored.IsPublic {
		t.Fatal("is_public is still true after hiding — a `default` tag is dropping the false")
	}
}

// And the first write must be able to be false too, not only a later change.
func TestCreatingAHiddenInstructorPersists(t *testing.T) {
	db := setupFlagDB(t)
	if err := upsertProfile(db, models.InstructorProfile{UserID: 8, IsPublic: false}); err != nil {
		t.Fatal(err)
	}
	var stored models.InstructorProfile
	db.Where("user_id = ?", 8).First(&stored)
	if stored.IsPublic {
		t.Fatal("an instructor created as hidden came back public")
	}
}

// Turning a flag back ON has to work as well — a fix that wrote false
// unconditionally would pass the tests above and break this one.
func TestUnhidingAnInstructorPersists(t *testing.T) {
	db := setupFlagDB(t)
	if err := upsertProfile(db, models.InstructorProfile{UserID: 9, IsPublic: false}); err != nil {
		t.Fatal(err)
	}
	if err := upsertProfile(db, models.InstructorProfile{UserID: 9, IsPublic: true}); err != nil {
		t.Fatal(err)
	}
	var stored models.InstructorProfile
	db.Where("user_id = ?", 9).First(&stored)
	if !stored.IsPublic {
		t.Fatal("an instructor made public again is still hidden")
	}
}

// Same class of bug on the category master: a category created as hidden
// would have appeared on the landing page.
func TestCreatingAHiddenCategoryPersists(t *testing.T) {
	db := setupFlagDB(t)
	cat := models.CourseCategory{Name: "Draf", QuotaUnit: models.QuotaUnitHours, IsActive: false}
	if err := db.Create(&cat).Error; err != nil {
		t.Fatal(err)
	}
	var stored models.CourseCategory
	db.Where("name = ?", "Draf").First(&stored)
	if stored.IsActive {
		t.Fatal("a category created as hidden came back visible")
	}
}
