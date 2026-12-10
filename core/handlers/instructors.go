package handlers

// Instructor catalogue: profile, weekly schedule, and the courses they teach.
//
// This replaces MOCK_INSTRUCTORS in the Angular app. Before this file existed
// there was no /api/instructors route at all: the dashboard's schedule grid
// PUT 404'd, ApiService's catchError echoed the payload back, and the modal
// closed looking saved while nothing was written. The landing page 404'd too
// and rendered bundled mock instructors. Item 9 of the 2026-09-08 work order.
//
// The instructor IS a User with role='instructor' — the same row that opens
// sessions, deducts quota and receives the daily schedule notification. There
// used to be a second, mock-only instructor list with its own names; merging
// onto User was the deliberate choice (design spec §3), because an instructor
// who cannot open a session is not an instructor.
//
// camelCase bare bodies, matching the courses/mechanisms handlers beside it.

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The weekly grid. Deliberately a constant rather than configuration: making
// slots editable is a different feature, and rendering the grid from the
// response (which the frontend now does) is what actually fixed the reported
// symptom. Design spec §9.
var (
	scheduleDays      = []string{"Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu", "Minggu"}
	scheduleTimeSlots = []string{"09.00 - 12.00", "13.00 - 15.00", "15.00 - 17.00"}
)

const (
	slotAvailable = "Tersedia"
	slotHoliday   = "Libur"
	// slotBookedMask is what the public endpoint reports for any booked slot.
	// The status column holds the student's NAME, which must never reach the
	// landing page.
	slotBookedMask = "Terisi"

	instructorNameLimit = 255
	slotStatusLimit     = 64
)

// scheduleSlotDTO is one cell on the wire, matching the Angular ScheduleSlot.
type scheduleSlotDTO struct {
	Day      string `json:"day"`
	TimeSlot string `json:"timeSlot"`
	Status   string `json:"status"`
}

// instructorDTO is the shape the Angular Instructor model expects, extended
// with the fields the merge onto User made available.
//
// Name comes from users.full_name; the mock list called it `name` and the
// frontend still does, so the mapping happens here rather than renaming a
// column every consumer reads.
type instructorDTO struct {
	ID           uint              `json:"id"`
	Name         string            `json:"name"`
	Username     string            `json:"username"`
	WhatsApp     string            `json:"whatsapp"`
	Gender       string            `json:"gender"`
	Age          int               `json:"age"`
	Vehicle      string            `json:"vehicle"`
	Transmission string            `json:"transmission"`
	IsPublic     bool              `json:"isPublic"`
	CourseIDs    []uint            `json:"courseIds"`
	Schedule     []scheduleSlotDTO `json:"schedule"`
}

// instructorInput is the create/update body. Password is write-only for the
// obvious reason, and pointer-free because create requires it and update
// treats blank as "leave unchanged".
type instructorInput struct {
	Name         string `json:"name"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	WhatsApp     string `json:"whatsapp"`
	Gender       string `json:"gender"`
	Age          int    `json:"age"`
	Vehicle      string `json:"vehicle"`
	Transmission string `json:"transmission"`
	IsPublic     *bool  `json:"isPublic"`
	CourseIDs    []uint `json:"courseIds"`
}

// maskSlotStatus hides a booked slot's occupant.
//
// Anything that is not one of the two known statuses is a student's name, so
// the default masks rather than passes through — a new status word added later
// must not leak by being unrecognised.
func maskSlotStatus(status string) string {
	if status == slotAvailable || status == slotHoliday {
		return status
	}
	return slotBookedMask
}

// defaultSchedule is the grid a new instructor starts with: free all week,
// Sunday off — matching what the mock list used to generate.
func defaultSchedule() []models.InstructorScheduleSlot {
	slots := make([]models.InstructorScheduleSlot, 0, len(scheduleDays)*len(scheduleTimeSlots))
	for _, day := range scheduleDays {
		for _, ts := range scheduleTimeSlots {
			slots = append(slots, models.InstructorScheduleSlot{Day: day, TimeSlot: ts, Status: defaultSlotStatus(day)})
		}
	}
	return slots
}

// defaultSlotStatus is what a cell reads as before anybody has edited it.
// Shared by defaultSchedule and fullMatrix so an instructor with no stored
// rows (seeded, or created on the employees screen) is not published as
// bookable on Sunday when a new one would start with it off.
func defaultSlotStatus(day string) string {
	if day == "Minggu" {
		return slotHoliday
	}
	return slotAvailable
}

// fullMatrix returns every day/slot pair, filling gaps with the day's default.
//
// The grid is rendered from this rather than from the stored rows alone: an
// instructor created before a slot was added, or one whose rows were partially
// written, would otherwise render a grid with holes in it.
func fullMatrix(stored []models.InstructorScheduleSlot) []scheduleSlotDTO {
	byKey := make(map[string]string, len(stored))
	for _, s := range stored {
		byKey[s.Day+"|"+s.TimeSlot] = s.Status
	}
	out := make([]scheduleSlotDTO, 0, len(scheduleDays)*len(scheduleTimeSlots))
	for _, day := range scheduleDays {
		for _, ts := range scheduleTimeSlots {
			status, ok := byKey[day+"|"+ts]
			if !ok || status == "" {
				status = defaultSlotStatus(day)
			}
			out = append(out, scheduleSlotDTO{Day: day, TimeSlot: ts, Status: status})
		}
	}
	return out
}

// loadInstructors assembles the DTO list in four queries rather than one per
// instructor: the roster is read on every dashboard and landing-page load.
func loadInstructors(publicOnly bool) ([]instructorDTO, error) {
	var users []models.User
	if err := database.DB.Where("role = ?", "instructor").
		Order("full_name ASC").Find(&users).Error; err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return []instructorDTO{}, nil
	}

	ids := make([]uint, 0, len(users))
	for _, u := range users {
		ids = append(ids, u.ID)
	}

	profiles := make([]models.InstructorProfile, 0)
	database.DB.Where("user_id IN ?", ids).Find(&profiles)
	byUser := make(map[uint]models.InstructorProfile, len(profiles))
	for _, p := range profiles {
		byUser[p.UserID] = p
	}

	slots := make([]models.InstructorScheduleSlot, 0)
	database.DB.Where("instructor_id IN ?", ids).Find(&slots)
	slotsByUser := map[uint][]models.InstructorScheduleSlot{}
	for _, s := range slots {
		slotsByUser[s.InstructorID] = append(slotsByUser[s.InstructorID], s)
	}

	mappings := make([]models.InstructorCourse, 0)
	database.DB.Where("instructor_id IN ?", ids).Find(&mappings)
	coursesByUser := map[uint][]uint{}
	for _, m := range mappings {
		coursesByUser[m.InstructorID] = append(coursesByUser[m.InstructorID], m.CourseID)
	}

	out := make([]instructorDTO, 0, len(users))
	for _, u := range users {
		// An instructor with no profile row yet still appears, defaulting to
		// public — a seeded or employee-screen-created instructor has no
		// profile until somebody edits them, and hiding them would make the
		// roster look empty on a fresh install.
		profile, hasProfile := byUser[u.ID]
		isPublic := true
		if hasProfile {
			isPublic = profile.IsPublic
		}
		if publicOnly && !isPublic {
			continue
		}

		name := u.FullName
		if strings.TrimSpace(name) == "" {
			name = u.Username
		}

		schedule := fullMatrix(slotsByUser[u.ID])
		dto := instructorDTO{
			ID:           u.ID,
			Name:         name,
			Gender:       profile.Gender,
			Age:          profile.Age,
			Vehicle:      profile.Vehicle,
			Transmission: profile.Transmission,
			IsPublic:     isPublic,
			CourseIDs:    coursesByUser[u.ID],
			Schedule:     schedule,
		}
		if dto.CourseIDs == nil {
			// Serialize as [] rather than null: the frontend filters on it.
			dto.CourseIDs = []uint{}
		}
		if publicOnly {
			for i := range dto.Schedule {
				dto.Schedule[i].Status = maskSlotStatus(dto.Schedule[i].Status)
			}
		} else {
			// Staff-only identifiers, withheld from the public roster.
			dto.Username = u.Username
			dto.WhatsApp = u.WhatsApp
		}
		out = append(out, dto)
	}
	return out, nil
}

// ListInstructors and ListInstructorSchedules serve the same payload. The
// frontend reads the roster from /schedule (the mock endpoint's shape) and the
// list from the bare path; keeping both spares every caller a rename for no
// behavioural difference.
func ListInstructors(c *gin.Context) { respondInstructors(c, false) }

func ListInstructorSchedules(c *gin.Context) { respondInstructors(c, false) }

// ListPublicInstructorSchedules is the landing page's read: only instructors
// flagged public, and every booked slot masked before it leaves the gateway.
func ListPublicInstructorSchedules(c *gin.Context) { respondInstructors(c, true) }

func respondInstructors(c *gin.Context, publicOnly bool) {
	list, err := loadInstructors(publicOnly)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data instruktur tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, list)
}

func validateInstructorInput(in instructorInput, requirePassword bool) string {
	if strings.TrimSpace(in.Name) == "" {
		return "Isi nama lengkap."
	}
	if len([]rune(in.Name)) > instructorNameLimit {
		return "Nama lengkap paling banyak 255 karakter."
	}
	if in.Age < 0 || in.Age > 120 {
		return "Usia harus antara 0 dan 120 tahun."
	}
	// The columns' lengths (models.User, models.InstructorProfile): longer
	// values failed on Postgres as a bare "Data instruktur belum tersimpan. Coba lagi sebentar lagi.".
	if utf8.RuneCountInString(strings.TrimSpace(in.WhatsApp)) > 24 {
		return "Nomor WhatsApp paling banyak 24 karakter."
	}
	if utf8.RuneCountInString(in.Gender) > 16 || utf8.RuneCountInString(in.Transmission) > 16 {
		return "Jenis kelamin atau transmisi tidak dikenal. Pilih dari daftar yang tersedia."
	}
	if utf8.RuneCountInString(in.Vehicle) > 64 {
		return "Nama kendaraan paling banyak 64 karakter."
	}
	if requirePassword {
		if strings.TrimSpace(in.Username) == "" {
			return "Username wajib diisi."
		}
		if strings.ContainsAny(in.Username, " \t") {
			return "Username tidak boleh berisi spasi."
		}
		if len(in.Password) < 6 {
			return "Kata sandi minimal 6 karakter."
		}
	} else if in.Password != "" && len(in.Password) < 6 {
		return "Kata sandi minimal 6 karakter."
	}
	return ""
}

// CreateInstructor creates the login and the profile together.
//
// An instructor is a User, so this mints an account. That is a real
// consequence of merging the two lists and was accepted deliberately: without
// a login they cannot scan a QR, open a session, or be sent their schedule —
// which is most of what the system does for an instructor.
func CreateInstructor(c *gin.Context) {
	var in instructorInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if msg := validateInstructorInput(in, true); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	var clash int64
	database.DB.Model(&models.User{}).Where("username = ?", in.Username).Count(&clash)
	if clash > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Username ini sudah dipakai. Pilih username lain."})
		return
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Instruktur belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	user := models.User{
		Username:     in.Username,
		FullName:     strings.TrimSpace(in.Name),
		PasswordHash: string(hashed),
		Role:         "instructor",
		WhatsApp:     strings.TrimSpace(in.WhatsApp),
	}
	// The creating manager's first office, as CreateEmployee assigns it. A
	// login with no office is outside every regular manager's scope, so they
	// could create an instructor and then be refused when editing it.
	var office models.ManagerOffice
	if err := database.DB.Where("manager_id = ?", c.MustGet("userID").(uint)).
		Limit(1).Find(&office).Error; err == nil && office.OfficeID != 0 {
		user.OfficeID = &office.OfficeID
	}

	// One transaction: a user without a profile or schedule would appear in
	// the roster with an empty grid and no way to tell it apart from a
	// half-written record.
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		isPublic := true
		if in.IsPublic != nil {
			isPublic = *in.IsPublic
		}
		profile := models.InstructorProfile{
			UserID: user.ID, Gender: in.Gender, Age: in.Age,
			Vehicle: in.Vehicle, Transmission: in.Transmission, IsPublic: isPublic,
		}
		if err := tx.Create(&profile).Error; err != nil {
			return err
		}
		slots := defaultSchedule()
		for i := range slots {
			slots[i].InstructorID = user.ID
		}
		if err := tx.Create(&slots).Error; err != nil {
			return err
		}
		return replaceInstructorCourses(tx, user.ID, in.CourseIDs)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data instruktur belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusCreated, oneInstructor(user.ID))
}

// scopedInstructor loads instructor `id` for the acting manager, answering 404
// or 403 itself and returning false when the request must stop.
//
// The same cross-office guard UpdateEmployee and DeleteEmployee apply. An
// instructor is a login, so without it a manager could reset the password of
// an account in an office they do not run and sign in as that instructor.
func scopedInstructor(c *gin.Context, id uint) (models.User, bool) {
	var user models.User
	if err := database.DB.Where("id = ? AND role = ?", id, "instructor").
		Limit(1).Find(&user).Error; err != nil || user.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Instruktur tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return user, false
	}
	managerID := c.MustGet("userID").(uint)
	var manager models.User
	if err := database.DB.First(&manager, managerID).Error; err != nil {
		answerCurrentUserReadError(c, err, "Akun Anda tidak ditemukan. Silakan masuk lagi.")
		return user, false
	}
	if !managerScopesUser(managerID, manager, user) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Anda hanya bisa mengelola instruktur di kantor Anda."})
		return user, false
	}
	return user, true
}

func UpdateInstructor(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Instruktur tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	user, ok := scopedInstructor(c, id)
	if !ok {
		return
	}

	var in instructorInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}
	if msg := validateInstructorInput(in, false); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	err = database.DB.Transaction(func(tx *gorm.DB) error {
		updates := map[string]interface{}{
			"full_name": strings.TrimSpace(in.Name),
			"whats_app": strings.TrimSpace(in.WhatsApp),
		}
		// Blank means "leave the password alone", the same convention the WAHA
		// and AI settings screens use for their secrets: the form is never
		// sent the current value, so treating empty as a change would reset
		// the password every time somebody fixed a typo in the name.
		if in.Password != "" {
			hashed, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			updates["password_hash"] = string(hashed)
		}
		if err := tx.Model(&models.User{}).Where("id = ?", user.ID).Updates(updates).Error; err != nil {
			return err
		}

		isPublic := true
		if in.IsPublic != nil {
			isPublic = *in.IsPublic
		}
		profile := models.InstructorProfile{
			UserID: user.ID, Gender: in.Gender, Age: in.Age,
			Vehicle: in.Vehicle, Transmission: in.Transmission, IsPublic: isPublic,
		}
		// Upsert: an instructor seeded or created through the employees screen
		// has no profile row until the first edit.
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"gender", "age", "vehicle", "transmission", "is_public",
			}),
		}).Create(&profile).Error; err != nil {
			return err
		}
		return replaceInstructorCourses(tx, user.ID, in.CourseIDs)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Data instruktur belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusOK, oneInstructor(user.ID))
}

// DeleteInstructor refuses whenever the instructor has any teaching history.
//
// Two separate refusals, because they have different remedies:
//
//   - Active students: reassign them first. AdminReassignStudent exists for
//     exactly this, and deleting would leave them pointing at a user that no
//     longer exists — no sessions could be opened for them, their schedule
//     notifications would fail, and the roster would show an instructor
//     called "—".
//
//   - Any student row at all, active or archived: `students.instructor_id`
//     carries a real foreign key (fk_students_instructor), so the delete
//     cannot succeed regardless. It used to surface as a bare 500 from
//     the foreign-key violation. More to the point, those students' sessions are a
//     taught-hours ledger that payroll and the student's own history both
//     read, so the instructor's identity has to survive. Hiding them from
//     the landing page (isPublic) is the real answer, and is what this says.
//
// Soft-deleted students are counted too: the row still exists, so the
// constraint still holds.
//
// Sessions taught and lessons booked count as history as well.
// student_sessions.instructor_id and learning_plans.instructor_id carry no
// foreign key, so a substitute who never had a student of their own used to
// pass the student check, and deleting them left the sessions they taught
// pointing at nobody.
func DeleteInstructor(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Instruktur tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	user, ok := scopedInstructor(c, id)
	if !ok {
		return
	}
	if deleteInstructorAccount(c, user) {
		c.Status(http.StatusNoContent)
	}
}

// deleteInstructorAccount refuses while the instructor has students or any
// teaching history, and otherwise deletes the login with everything that hangs
// off it. It writes every refusal and failure to c itself and reports whether
// the account is gone; the caller writes the success response. DeleteEmployee
// goes through it too, so the employee endpoint cannot skip these checks.
func deleteInstructorAccount(c *gin.Context, user models.User) bool {
	var active int64
	if err := database.DB.Model(&models.Student{}).
		Where("instructor_id = ? AND is_active = ? AND deleted_at IS NULL", user.ID, true).
		Count(&active).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Murid instruktur ini tidak bisa diperiksa saat ini. Coba lagi sebentar lagi."})
		return false
	}
	if active > 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error": "Instruktur ini masih memegang murid aktif. Pindahkan muridnya ke instruktur " +
				"lain dulu.",
		})
		return false
	}

	// Unscoped throughout: a soft-deleted row still names the instructor, and
	// a soft-deleted student still holds the foreign key.
	var everTaught int64
	for _, model := range []interface{}{&models.Student{}, &models.StudentSession{}, &models.LearningPlan{}} {
		var n int64
		if err := database.DB.Unscoped().Model(model).
			Where("instructor_id = ?", user.ID).Count(&n).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Riwayat mengajar instruktur ini tidak bisa diperiksa saat ini. Coba lagi sebentar lagi."})
			return false
		}
		everTaught += n
	}
	if everTaught > 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error": "Instruktur ini punya riwayat mengajar, jadi datanya tidak bisa dihapus. " +
				"Riwayat sesi dan jam mengajarnya masih tercatat atas nama akun ini. " +
				"Agar tidak tampil ke publik, hapus centang \"Tampilkan instruktur ini " +
				"beserta jadwalnya di landing page\".",
		})
		return false
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("instructor_id = ?", user.ID).
			Delete(&models.InstructorScheduleSlot{}).Error; err != nil {
			return err
		}
		if err := tx.Where("instructor_id = ?", user.ID).
			Delete(&models.InstructorCourse{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", user.ID).
			Delete(&models.InstructorProfile{}).Error; err != nil {
			return err
		}
		// attendances and leave_requests carry real foreign keys to users, so
		// an instructor who ever clocked in would otherwise fail here with a
		// bare foreign-key violation. Cleared exactly as DeleteEmployee clears them.
		if err := tx.Where("user_id = ?", user.ID).Delete(&models.Attendance{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", user.ID).Delete(&models.LeaveRequest{}).Error; err != nil {
			return err
		}
		if err := deletePayrollRows(tx, user.ID); err != nil {
			return err
		}
		return tx.Delete(&models.User{}, user.ID).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Instruktur belum terhapus. Coba lagi sebentar lagi."})
		return false
	}
	return true
}

// UpdateInstructorSchedule saves the whole weekly grid.
//
// Upserts on (instructor_id, day, time_slot) rather than deleting and
// reinserting: the unique index makes a repeated save idempotent, and a
// delete-then-insert would leave the instructor with no schedule at all if the
// insert failed.
//
// Unknown days and slots are dropped rather than stored, so a stale client
// cannot accumulate rows the grid will never render.
func UpdateInstructorSchedule(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Instruktur tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if _, ok := scopedInstructor(c, id); !ok {
		return
	}

	var input []scheduleSlotDTO
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": bindErrorText(err)})
		return
	}

	valid := map[string]bool{}
	for _, day := range scheduleDays {
		for _, ts := range scheduleTimeSlots {
			valid[day+"|"+ts] = true
		}
	}

	rows := make([]models.InstructorScheduleSlot, 0, len(input))
	for _, s := range input {
		if !valid[s.Day+"|"+s.TimeSlot] {
			continue
		}
		status := strings.TrimSpace(s.Status)
		if status == "" {
			status = slotAvailable
		}
		if len([]rune(status)) > slotStatusLimit {
			status = string([]rune(status)[:slotStatusLimit])
		}
		rows = append(rows, models.InstructorScheduleSlot{
			InstructorID: uint(id), Day: s.Day, TimeSlot: s.TimeSlot, Status: status,
		})
	}

	if len(rows) > 0 {
		if err := database.DB.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "instructor_id"}, {Name: "day"}, {Name: "time_slot"},
			},
			DoUpdates: clause.AssignmentColumns([]string{"status"}),
		}).Create(&rows).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Jadwal instruktur belum tersimpan. Coba lagi sebentar lagi."})
			return
		}
	}

	stored := make([]models.InstructorScheduleSlot, 0)
	database.DB.Where("instructor_id = ?", id).Find(&stored)
	c.JSON(http.StatusOK, fullMatrix(stored))
}

// replaceInstructorCourses rewrites an instructor's course mapping.
//
// Delete-then-insert is safe here (unlike the schedule) because it runs inside
// the caller's transaction, and because an empty mapping is a legitimate state
// — an instructor who teaches nothing yet.
func replaceInstructorCourses(tx *gorm.DB, instructorID uint, courseIDs []uint) error {
	if err := tx.Where("instructor_id = ?", instructorID).
		Delete(&models.InstructorCourse{}).Error; err != nil {
		return err
	}
	if len(courseIDs) == 0 {
		return nil
	}
	// De-duplicated so a double-submitted form does not trip the unique index
	// and fail the whole save.
	seen := map[uint]bool{}
	rows := make([]models.InstructorCourse, 0, len(courseIDs))
	for _, id := range courseIDs {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		rows = append(rows, models.InstructorCourse{InstructorID: instructorID, CourseID: id})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

// oneInstructor re-reads a single instructor for a create/update response, so
// the client gets exactly what was stored rather than what it sent.
func oneInstructor(id uint) instructorDTO {
	list, err := loadInstructors(false)
	if err != nil {
		return instructorDTO{ID: id}
	}
	for _, dto := range list {
		if dto.ID == id {
			return dto
		}
	}
	return instructorDTO{ID: id}
}
