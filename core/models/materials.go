package models

// Curriculum, pre-read files, and student session feedback.
//
// Go-owned and AutoMigrated. These are brand-new tables with exactly one
// owner, so the knowledge.go rule — content tables whose DDL belongs to
// database/migrations/0001_baseline.sql must stay out of AutoMigrate — does not apply to them.
//
// JSON is snake_case, matching instructor.go (Student/StudentSession) rather
// than the camelCase content structs, because every consumer of these is the
// instructor/student surface.

import "time"

// CourseMaterial is one ordered item of a course's curriculum.
//
// CourseID is a soft FK: courses.id lives in a table whose DDL is owned by
// database/migrations/0001_baseline.sql, so there is no database-level constraint here. Same
// idiom as WhatsAppContact.StudentCrmID and students_crm.course_id.
//
// A course with NO rows here is a personalized course (driving, the children's
// class) — that absence is the whole mechanism, there is no separate flag.
type CourseMaterial struct {
	InstructorBase
	CourseID uint `gorm:"index" json:"course_id"`
	// SortOrder is 1-based: meeting N draws material with SortOrder N.
	SortOrder   int            `json:"sort_order"`
	Title       string         `gorm:"type:varchar(160)" json:"title"`
	Description string         `gorm:"type:text" json:"description"`
	IsActive    bool           `gorm:"default:true" json:"is_active"`
	Files       []MaterialFile `gorm:"foreignKey:MaterialID" json:"files,omitempty"`
}

// MaterialFile is one uploaded pre-read attachment (PDF or image).
//
// StoredName is a generated random name with a MAPPED extension — never the
// uploader's filename, which must not reach the filesystem as a path component.
// OriginalName is kept only to fill the download header.
type MaterialFile struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	MaterialID   uint      `gorm:"index" json:"material_id"`
	StoredName   string    `gorm:"type:varchar(64);uniqueIndex" json:"-"`
	OriginalName string    `gorm:"type:varchar(255)" json:"original_name"`
	MimeType     string    `gorm:"type:varchar(100)" json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
}

// SessionFeedback is the student's rating of one completed session.
//
// StudentSessionID is unique: one feedback per session, submit-once. Both the
// instructor who taught it and managers can read it, attributed.
type SessionFeedback struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	StudentSessionID uint      `gorm:"uniqueIndex" json:"student_session_id"`
	StudentID        uint      `gorm:"index" json:"student_id"`
	Rating           int       `json:"rating"`
	Comment          string    `gorm:"type:text" json:"comment"`
	CreatedAt        time.Time `json:"created_at"`
}

// TableName is mandatory: GORM's pluralizer would produce "session_feedbacks",
// which the staff-side join query does not use.
func (SessionFeedback) TableName() string { return "session_feedback" }
