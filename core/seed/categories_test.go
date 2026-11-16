package seed

import (
	"testing"

	"handayani-core/database"
	"handayani-core/handlers"
	"handayani-core/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupSeedDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.CourseCategory{}, &models.Course{}); err != nil {
		t.Fatal(err)
	}
	database.DB = db
	return db
}

// The seeder runs on every boot. Keyed by name, it used to re-create any
// default a manager had renamed or deleted, so the kategori screen filled up
// with ghosts that came back after each restart.
func TestSeedCourseCategoriesDoesNotResurrectDefaults(t *testing.T) {
	db := setupSeedDB(t)

	SeedCourseCategories()
	var seeded int64
	db.Model(&models.CourseCategory{}).Count(&seeded)
	if want := int64(len(handlers.DefaultCourseCategories())); seeded != want {
		t.Fatalf("fresh install seeded %d categories, want the %d defaults", seeded, want)
	}

	db.Model(&models.CourseCategory{}).Where("name = ?", "Mengemudi").Update("name", "Mengemudi Mobil")
	db.Where("name = ?", "Bahasa Mandarin").Delete(&models.CourseCategory{})

	SeedCourseCategories()

	var back int64
	db.Model(&models.CourseCategory{}).Where("name IN ?", []string{"Mengemudi", "Bahasa Mandarin"}).Count(&back)
	if back != 0 {
		t.Errorf("%d renamed/deleted default(s) came back on the next boot", back)
	}
}

// Adoption still runs on a populated table: a course whose category has no
// master row would otherwise have no icon, tagline or quota unit.
func TestSeedCourseCategoriesAdoptsOrphansOnEveryBoot(t *testing.T) {
	db := setupSeedDB(t)
	SeedCourseCategories()

	db.Create(&models.Course{Category: "Barista", Specifics: "Dasar"})
	SeedCourseCategories()

	var adopted models.CourseCategory
	db.Where("name = ?", "Barista").First(&adopted)
	if adopted.ID == 0 {
		t.Fatal("an orphaned course category was not adopted")
	}
	if adopted.QuotaUnit != models.QuotaUnitHours {
		t.Errorf("adopted unit = %q, want the safe default jam", adopted.QuotaUnit)
	}
}
