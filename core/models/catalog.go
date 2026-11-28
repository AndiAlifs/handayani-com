package models

// Course catalogue metadata and the instructor profile/schedule/course-mapping
// tables.
//
// Go-owned and AutoMigrated. These are brand-new tables with exactly one owner,
// so the knowledge.go rule — content tables whose DDL belongs to
// database/migrations/0001_baseline.sql must stay out of AutoMigrate — does not apply to them.
// The one table they reference across that boundary is `courses`, always by a
// soft FK, same idiom as CourseMaterial.CourseID.
//
// JSON is camelCase here, matching knowledge.go rather than instructor.go:
// every consumer is the course catalogue surface (the landing page and the
// kursus/instruktur admin screens), which already speaks camelCase.

import "time"

// Quota units. A course category is either sold by the hour (driving lessons,
// where the meter runs while the car moves) or by the meeting (a sewing or
// language class, where a session is a session however long it takes).
//
// This is the unit of BOTH student quota columns for anybody enrolled in a
// course of that category — see handlers/quotaunits.go.
const (
	QuotaUnitHours    = "jam"
	QuotaUnitMeetings = "pertemuan"
)

// CourseCategory is the master record behind courses.category.
//
// It exists because the landing page used to derive a category's icon, tagline
// and image from hardcoded maps keyed by the category name, so a category added
// through the admin panel rendered with a book icon, a generic tagline and a
// photograph of a car. Those three maps now read this table.
//
// Name is the join key, NOT an id: courses.category is a VARCHAR holding the
// name, its DDL belongs to
// database/migrations/0001_baseline.sql, and the AI service's
// knowledge-base query projects the name directly. A rename cascades in the
// same transaction as the update.
type CourseCategory struct {
	ID   uint   `gorm:"primaryKey" json:"id"`
	Name string `gorm:"type:varchar(64);uniqueIndex" json:"name"`
	// NameEn and TaglineEn carry the English landing page. Blank falls back to
	// the Indonesian: category copy lives in the database, so it cannot go in
	// the i18n files with the rest of the translations.
	NameEn    string `gorm:"type:varchar(64)" json:"nameEn"`
	Icon      string `gorm:"type:varchar(32)" json:"icon"`
	Tagline   string `gorm:"type:varchar(160)" json:"tagline"`
	TaglineEn string `gorm:"type:varchar(160)" json:"taglineEn"`
	// ImageName is a filename under assets/images/courses/, used when a course
	// carries no image of its own.
	ImageName string `gorm:"type:varchar(128)" json:"imageName"`
	// QuotaUnit is 'jam' or 'pertemuan'. Effectively immutable once students
	// are enrolled — changing it would silently reinterpret their balances,
	// so UpdateCourseCategory refuses. See the design spec §4.1.
	QuotaUnit string `gorm:"type:varchar(16);default:'jam'" json:"quotaUnit"`
	// HoursPerMeeting converts what an hours-based category sells — meetings,
	// "10 Pertemuan" — into the hours its students' quota is counted in. A
	// driving meeting is one hour today; the setting exists so that can change
	// without re-entering every course. Ignored for 'pertemuan' categories.
	//
	// Unlike IsActive below, a `default` tag is safe here: GORM omits a zero
	// value from the INSERT, but zero hours per meeting is invalid anyway, so
	// the column default of 1 is exactly the right outcome. It is also what
	// gives every existing row 1 when AutoMigrate adds the column.
	HoursPerMeeting float64 `gorm:"default:1" json:"hoursPerMeeting"`
	SortOrder       int     `json:"sortOrder"`
	// IsActive carries no `default` tag, for the same reason IsPublic below
	// does not: GORM omits a zero-value field that has one, so creating a
	// category as hidden would silently have created a visible one. The
	// seeder sets it explicitly and the form always sends it.
	IsActive  bool      `json:"isActive"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

// InstructorProfile is the teaching-side extension of a User with
// role='instructor'.
//
// A separate table rather than columns on User because these describe a driving
// instructor, not a system user, and User is shared by employees, managers and
// instructors — three of whom have no vehicle.
//
// UserID is the primary key, so the 1:1 is enforced by the schema rather than
// by convention.
type InstructorProfile struct {
	UserID       uint   `gorm:"primaryKey" json:"userId"`
	Gender       string `gorm:"type:varchar(16)" json:"gender"`
	Age          int    `json:"age"`
	Vehicle      string `gorm:"type:varchar(64)" json:"vehicle"`
	Transmission string `gorm:"type:varchar(16)" json:"transmission"`
	// IsPublic controls whether this instructor appears on the landing page.
	// The default (true) is applied in code, by the handler when the field is
	// absent and by loadInstructors when there is no profile row at all — NOT
	// by a `gorm:"default:true"` tag.
	//
	// That tag is load-bearing in its absence: GORM omits a zero-value field
	// that carries a `default`, so `false` was silently dropped from both the
	// insert and the upsert. The flag could be set but never cleared, and an
	// instructor a manager had hidden stayed on the landing page.
	IsPublic  bool      `json:"isPublic"`
	UpdatedAt time.Time `json:"-"`
}

// InstructorScheduleSlot is one cell of an instructor's weekly availability.
//
// Status is 'Tersedia', 'Libur', or a student's name for a booked slot — which
// is why the public read masks it (handlers/instructors.go).
//
// The unique index on (instructor_id, day, time_slot) is what makes saving the
// grid idempotent: the whole matrix upserts on conflict, so a repeated save
// cannot accumulate duplicate cells.
type InstructorScheduleSlot struct {
	ID           uint      `gorm:"primaryKey" json:"-"`
	InstructorID uint      `gorm:"uniqueIndex:uniq_instructor_slot;index" json:"instructorId"`
	Day          string    `gorm:"type:varchar(16);uniqueIndex:uniq_instructor_slot" json:"day"`
	TimeSlot     string    `gorm:"type:varchar(32);uniqueIndex:uniq_instructor_slot" json:"timeSlot"`
	Status       string    `gorm:"type:varchar(64)" json:"status"`
	UpdatedAt    time.Time `json:"-"`
}

// InstructorCourse maps an instructor to a course they teach.
//
// CourseID is a soft FK for the usual reason: courses.id belongs to
// database/migrations/0001_baseline.sql. The unique pair is what stops a double-submitted form
// from mapping the same course twice.
type InstructorCourse struct {
	ID           uint `gorm:"primaryKey" json:"-"`
	InstructorID uint `gorm:"uniqueIndex:uniq_instructor_course;index" json:"instructorId"`
	CourseID     uint `gorm:"uniqueIndex:uniq_instructor_course" json:"courseId"`
}
