package models

import (
	"time"

	"gorm.io/gorm"
)

// InstructorBase is a drop-in replacement for gorm.Model that serialises ID as lowercase "id".
type InstructorBase struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// Student represents the learner managed by the instructor.
type Student struct {
	InstructorBase
	Name                string  `json:"name"`
	InstructorID        uint    `json:"instructor_id"`
	Instructor          User    `gorm:"foreignKey:InstructorID" json:"instructor,omitempty"`
	TotalQuotaHours     float64 `json:"total_quota_hours"`
	RemainingQuotaHours float64 `json:"remaining_quota_hours"`
	WhatsApp            string  `json:"whatsapp"`
	Gender              string  `gorm:"type:varchar(8);check:chk_students_gender,gender IN ('male','female');default:'male'" json:"gender"`
	MeetingPoint        string  `json:"meeting_point"`
	IsActive            bool    `gorm:"default:true" json:"is_active"`

	// CourseID resolves which curriculum and pre-read files apply. Soft FK —
	// courses.id belongs to the baseline SQL, so there is no DB constraint
	// (same idiom as WhatsAppContact.StudentCrmID). Nullable so AutoMigrate can
	// add it to a populated table, and because a student may have no course:
	// that simply means no curriculum and no pre-read.
	//
	// One course per student is deliberate: this row holds a single quota pair
	// and auto-archives at zero, so one student row = one package.
	// Re-enrollment means a new row. See the design spec §3.4.
	CourseID *uint `gorm:"index" json:"course_id"`

	// PublicToken keys the student's public page URL (/s/<token>). Nullable and
	// json:"-" on purpose: nullable so AutoMigrate can add a uniqueIndex to a
	// populated table (a unique index allows many NULLs, but not many
	// empty strings), and hidden from the wire so no list response can leak
	// every student's page in one request. Rotate this if a link leaks.
	PublicToken *string `gorm:"type:varchar(32);uniqueIndex" json:"-"`
	// QRCode is the short, human-typable code carried in the student's QR.
	// PERMANENT — never regenerate it; screenshots and printouts depend on it.
	QRCode *string `gorm:"type:varchar(16);uniqueIndex" json:"-"`
}

// StudentSession tracks learning session time and quota deduction.
type StudentSession struct {
	InstructorBase
	StudentID     uint       `json:"student_id"`
	InstructorID  uint       `json:"instructor_id"`
	CheckInTime   time.Time  `json:"check_in_time"`
	CheckOutTime  *time.Time `json:"check_out_time"`
	DeductedHours float64    `json:"deducted_hours"`
	Latitude      float64    `json:"latitude"`
	Longitude     float64    `json:"longitude"`
	Notes         string     `gorm:"type:text" json:"notes"`
	Student       Student    `gorm:"foreignKey:StudentID" json:"student"`

	// AssignedInstructorID is who the student was assigned to when the session
	// opened, alongside InstructorID (who actually taught). A substitute
	// session is exactly AssignedInstructorID != InstructorID — derived, so
	// there is no boolean to fall out of sync, and it stays correct after the
	// student is later reassigned.
	AssignedInstructorID *uint `json:"assigned_instructor_id"`

	// MeetingNumber is the 1-based ordinal of this session for this student,
	// assigned at check-in and PERSISTED. Deriving it at read time would
	// silently renumber a student's whole history the moment a manager
	// corrects or force-closes one old session — including the "Pertemuan
	// ke-3" they already screenshotted.
	MeetingNumber int `gorm:"default:0" json:"meeting_number"`

	// Material planned for this session, copied from the LearningPlan at
	// check-in so history records what was actually taught even if the plan is
	// edited afterwards. MaterialNote carries the personalized plan for
	// courses that have no curriculum.
	MaterialID   *uint  `json:"material_id"`
	MaterialNote string `gorm:"type:varchar(500)" json:"material_note"`

	// Source is who opened the session. A 'student' session is one the learner
	// started from their own page; only an instructor can ever close one,
	// because check-out is what moves quota.
	Source string `gorm:"type:varchar(16);check:chk_student_sessions_source,source IN ('instructor','student');default:'instructor'" json:"source"`

	// ReservedQuota is what the lesson this session opened held on the
	// calendar, in the student's quota unit, kept reserved while the session
	// is open. Opening a session marks its lesson completed, which released
	// that reservation, but the quota is only deducted at check-out: for the
	// length of the lesson the student's hours were free to book twice.
	ReservedQuota float64 `gorm:"default:0" json:"-"`
}

// LearningPlan is the schedule created by an instructor.
type LearningPlan struct {
	InstructorBase
	InstructorID  uint      `json:"instructor_id"`
	StudentID     uint      `json:"student_id"`
	Student       Student   `gorm:"foreignKey:StudentID" json:"student"`
	ScheduledDate time.Time `json:"scheduled_date"`
	StartTime     string    `json:"start_time"`
	EndTime       string    `json:"end_time"`
	Status        string    `gorm:"type:varchar(16);check:chk_learning_plans_status,status IN ('planned','completed','cancelled');default:'planned'" json:"status"`
	ReminderSent  bool      `gorm:"default:false" json:"reminder_sent"`

	// What will be taught, set BEFORE the lesson so the student can pre-read.
	// The plan is the only entity that exists ahead of check-in, which is why
	// the material hangs here and not only on StudentSession.
	// MaterialNote is the free-text plan for courses with no curriculum.
	MaterialID   *uint  `json:"material_id"`
	MaterialNote string `gorm:"type:varchar(500)" json:"material_note"`
}
