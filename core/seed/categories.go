package seed

import (
	"log"

	"handayani-core/database"
	"handayani-core/handlers"
	"handayani-core/models"
)

// SeedCourseCategories fills the category master.
//
// Two passes, both insert-only. Nothing here ever updates an existing row: a
// manager's edited tagline, icon or sort order must survive a restart, and the
// quota unit especially must not be reset to the shipped default underneath
// enrolled students.
//
// Pass 1 inserts the default categories (DefaultCourseCategories), carrying the
// exact icons, taglines and images that used to be hardcoded in
// course-pricing.component.ts — so a fresh install renders the landing page
// that already existed rather than a different one. Only into an empty table:
// keyed by name, it used to re-create any default a manager had renamed or
// deleted, on every restart.
//
// Pass 2 adopts any other category name already present in `courses`. That
// table's rows come from seed/content_catalog.sql and from the admin panel's own free
// text, so without this a course could sit in a category with no master row:
// no icon, no tagline, and no quota unit, which would make its students'
// balances read as hours whatever they were sold as.
func SeedCourseCategories() {
	var total int64
	if err := database.DB.Model(&models.CourseCategory{}).Count(&total).Error; err != nil {
		log.Printf("Course category seeding skipped: %v", err)
		return
	}
	if total == 0 {
		for _, cat := range handlers.DefaultCourseCategories() {
			cat.IsActive = true
			if err := database.DB.Create(&cat).Error; err != nil {
				log.Printf("Failed to seed course category %q: %v", cat.Name, err)
				continue
			}
			log.Printf("Seeded course category %q", cat.Name)
		}
	}

	// Distinct category names in use that have no master row yet.
	var orphans []string
	if err := database.DB.Model(&models.Course{}).
		Distinct().
		Where("category <> '' AND category NOT IN (?)",
			database.DB.Model(&models.CourseCategory{}).Select("name")).
		Pluck("category", &orphans).Error; err != nil {
		// courses is created by the baseline SQL and may be absent on a
		// partially loaded database. Not fatal: the defaults are in.
		log.Printf("Course category adoption skipped: %v", err)
		return
	}

	// Adopted with the safe defaults: a generic icon and hours, because
	// guessing the unit wrong is the one mistake here that corrupts balances.
	// A manager sets the real values on the kategori screen, and the unit stays
	// changeable for as long as nobody is enrolled.
	next := 100
	for _, name := range orphans {
		cat := models.CourseCategory{
			Name:      name,
			Icon:      "book",
			QuotaUnit: models.QuotaUnitHours,
			SortOrder: next,
			IsActive:  true,
		}
		next++
		if err := database.DB.Create(&cat).Error; err != nil {
			log.Printf("Failed to adopt course category %q: %v", name, err)
			continue
		}
		log.Printf("Adopted course category %q from the course catalogue", name)
	}
}
