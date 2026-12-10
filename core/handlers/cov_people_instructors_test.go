package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// pplInsOrg: an office run by a regular manager, a second office nobody here
// runs, and a super admin.
type pplInsOrg struct {
	mgr, super models.User
	mine, away models.OfficeLocation
}

func pplSeedInsOrg(t *testing.T, db *gorm.DB) pplInsOrg {
	t.Helper()
	var o pplInsOrg
	o.mine = pplOffice(t, db, "Kantor Saya", 1, 1, 100, "08:00")
	o.away = pplOffice(t, db, "Kantor Lain", 2, 2, 100, "08:00")
	o.mgr = pplUser(t, db, "mgr", "manager", nil)
	pplAssign(t, db, o.mgr.ID, o.mine.ID)
	o.super = pplSuper(t, db, "root")
	return o
}

func pplDTO(t *testing.T, w *httptest.ResponseRecorder) instructorDTO {
	t.Helper()
	var dto instructorDTO
	if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
		t.Fatalf("not an instructor (%d): %s", w.Code, w.Body.String())
	}
	return dto
}

func pplRoster(t *testing.T, h func(c *gin.Context)) []instructorDTO {
	t.Helper()
	w := callHandler(t, h, http.MethodGet, "/i", "/i", "", asUser{ID: 1, Role: "manager"})
	pplExpect(t, w, http.StatusOK, "")
	var list []instructorDTO
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	return list
}

func pplCreateIns(t *testing.T, body string, as asUser) *httptest.ResponseRecorder {
	t.Helper()
	return callHandler(t, CreateInstructor, http.MethodPost, "/instructors", "/instructors", body, as)
}

func pplSlot(dto instructorDTO, day, slot string) string {
	for _, s := range dto.Schedule {
		if s.Day == day && s.TimeSlot == slot {
			return s.Status
		}
	}
	return "<missing>"
}

func TestPplCreateInstructor(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	pplUser(t, db, "taken", "employee", nil)

	pplExpect(t, pplCreateIns(t, `{"name":1}`, pplAs(o.mgr)), http.StatusBadRequest, "")
	pplExpect(t, pplCreateIns(t, `{"username":"x","password":"rahasia"}`, pplAs(o.mgr)), http.StatusBadRequest, "Isi nama lengkap")
	pplExpect(t, pplCreateIns(t, `{"name":"A","username":" taken ","password":"rahasia"}`, pplAs(o.mgr)), http.StatusConflict, "Username ini sudah dipakai")
	pplExpect(t, pplCreateIns(t, fmt.Sprintf(`{"name":"A","username":"panjang","password":%q}`, strings.Repeat("p", 73)), pplAs(o.mgr)),
		http.StatusInternalServerError, "Instruktur belum tersimpan")

	w := pplCreateIns(t, `{"name":"  Pak Budi ","username":" budi ","password":"rahasia","whatsapp":" 62811 ",
		"gender":"male","age":40,"vehicle":"Avanza","transmission":"manual","courseIds":[3,3,0,5]}`, pplAs(o.mgr))
	pplExpect(t, w, http.StatusCreated, "")
	dto := pplDTO(t, w)
	if dto.Name != "Pak Budi" || dto.Username != "budi" || dto.WhatsApp != "62811" || !dto.IsPublic ||
		dto.Gender != "male" || dto.Age != 40 || dto.Vehicle != "Avanza" || len(dto.Schedule) != 21 {
		t.Errorf("response: %+v", dto)
	}
	if fmt.Sprint(dto.CourseIDs) != "[3 5]" {
		t.Errorf("courses %v, want de-duplicated [3 5] without the zero", dto.CourseIDs)
	}
	if pplSlot(dto, "Senin", "09.00 - 12.00") != slotAvailable || pplSlot(dto, "Minggu", "13.00 - 15.00") != slotHoliday {
		t.Errorf("default grid: %+v", dto.Schedule)
	}
	var u models.User
	db.First(&u, dto.ID)
	if u.Role != "instructor" || u.OfficeID == nil || *u.OfficeID != o.mine.ID ||
		bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("rahasia")) != nil {
		t.Errorf("stored user %+v (want the creating manager's office)", u)
	}
	var slots int64
	db.Model(&models.InstructorScheduleSlot{}).Where("instructor_id = ?", u.ID).Count(&slots)
	if slots != 21 {
		t.Errorf("%d stored slots, want the full default grid", slots)
	}

	// Hidden from the landing page, created by a super admin with no office,
	// and teaching nothing yet ([0] collapses to no mapping at all).
	w = pplCreateIns(t, `{"name":"Bu Sari","username":"sari","password":"rahasia","isPublic":false,"courseIds":[0]}`, pplAs(o.super))
	pplExpect(t, w, http.StatusCreated, "")
	sari := pplDTO(t, w)
	if sari.IsPublic || len(sari.CourseIDs) != 0 {
		t.Errorf("hidden instructor: %+v", sari)
	}
	var stored models.User
	db.First(&stored, sari.ID)
	if stored.OfficeID != nil {
		t.Errorf("officeless super admin's instructor got office %v", *stored.OfficeID)
	}

	// An id that is not in the roster re-reads as a bare DTO.
	if got := oneInstructor(424242); got.ID != 424242 || got.Name != "" || got.Schedule != nil {
		t.Errorf("unknown id: %+v", got)
	}
}

// Create refuses each malformed form with its own message, before anything
// is written.
func TestPplCreateInstructorValidation(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	cases := map[string]string{
		fmt.Sprintf(`{"name":%q,"username":"u","password":"rahasia"}`, strings.Repeat("n", 256)): "Nama lengkap paling banyak 255 karakter",
		`{"name":"A","username":"u","password":"rahasia","age":121}`:                             "Usia harus antara 0 dan 120 tahun",
		`{"name":"A","username":"   ","password":"rahasia"}`:                                     "Username wajib diisi",
		`{"name":"A","username":"pak budi","password":"rahasia"}`:                                "tidak boleh berisi spasi",
		`{"name":"A","username":"u","password":"12345"}`:                                         "Kata sandi minimal 6",
	}
	for body, msg := range cases {
		pplExpect(t, pplCreateIns(t, body, pplAs(o.mgr)), http.StatusBadRequest, msg)
	}
	var n int64
	db.Model(&models.User{}).Where("role = ?", "instructor").Count(&n)
	if n != 0 {
		t.Errorf("%d instructors created from invalid forms", n)
	}
}

// A failure anywhere in the create leaves nothing behind: no login without a
// profile or a grid.
func TestPplCreateInstructorIsAtomic(t *testing.T) {
	for _, tc := range []struct{ op, table string }{
		{"create", "users"}, {"create", "instructor_profiles"}, {"create", "instructor_schedule_slots"},
		{"create", "instructor_courses"}, {"delete", "instructor_courses"},
	} {
		t.Run(tc.op+" "+tc.table, func(t *testing.T) {
			db := newTestDB(t)
			o := pplSeedInsOrg(t, db)
			pplFailTable(t, db, tc.op, tc.table)
			w := pplCreateIns(t, `{"name":"Gagal","username":"gagal","password":"rahasia","courseIds":[1]}`, pplAs(o.mgr))
			pplExpect(t, w, http.StatusInternalServerError, "Data instruktur belum tersimpan")
			var n int64
			db.Model(&models.User{}).Where("username = ?", "gagal").Count(&n)
			if n != 0 {
				t.Error("a half-written instructor was left behind")
			}
		})
	}
}

// If the roster cannot be re-read after a successful create, the response
// still carries the new id rather than failing a write that happened.
func TestPplCreateInstructorRereadFailure(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	pplFailIf(t, db, "query", pplListQuery("users"))
	w := pplCreateIns(t, `{"name":"Pak Joko","username":"joko","password":"rahasia"}`, pplAs(o.mgr))
	pplExpect(t, w, http.StatusCreated, "")
	dto := pplDTO(t, w)
	var u models.User
	db.Where("username = ?", "joko").First(&u)
	if u.ID == 0 || dto.ID != u.ID || dto.Name != "" {
		t.Errorf("response %+v for stored user %d", dto, u.ID)
	}
	if got := oneInstructor(424242); got.ID != 424242 || got.Name != "" {
		t.Errorf("unknown id: %+v", got)
	}
}

// The landing page's roster: only public instructors, booked slots masked,
// staff identifiers withheld. The staff roster has everything.
func TestPplInstructorRosters(t *testing.T) {
	db := newTestDB(t)
	if list := pplRoster(t, ListPublicInstructorSchedules); len(list) != 0 {
		t.Fatalf("empty roster: %v", list)
	}

	shown := models.User{Username: "zaki", FullName: "Zaki", Role: "instructor", PasswordHash: "x", WhatsApp: "62899"}
	db.Create(&shown)
	db.Create(&models.InstructorProfile{UserID: shown.ID, IsPublic: true, Vehicle: "Brio"})
	db.Create(&models.InstructorScheduleSlot{InstructorID: shown.ID, Day: "Senin", TimeSlot: "09.00 - 12.00", Status: "Rina M."})
	db.Create(&models.InstructorCourse{InstructorID: shown.ID, CourseID: 7})
	hidden := models.User{Username: "yudi", FullName: "Yudi", Role: "instructor", PasswordHash: "x"}
	db.Create(&hidden)
	db.Create(&models.InstructorProfile{UserID: hidden.ID, IsPublic: false})
	// No profile row and a blank name: still listed, public, by username.
	bare := models.User{Username: "anon", FullName: "  ", Role: "instructor", PasswordHash: "x"}
	db.Create(&bare)
	pplUser(t, db, "staf", "employee", nil)

	pub := pplRoster(t, ListPublicInstructorSchedules)
	if len(pub) != 2 {
		t.Fatalf("public roster has %d, want the 2 public instructors", len(pub))
	}
	for _, d := range pub {
		if d.ID == hidden.ID {
			t.Error("a hidden instructor reached the landing page")
		}
		if d.Username != "" || d.WhatsApp != "" {
			t.Errorf("staff identifiers on the public roster: %+v", d)
		}
	}
	byID := map[uint]instructorDTO{}
	for _, d := range pub {
		byID[d.ID] = d
	}
	if s := pplSlot(byID[shown.ID], "Senin", "09.00 - 12.00"); s != slotBookedMask {
		t.Errorf("a booked slot leaked as %q", s)
	}
	if b := byID[bare.ID]; b.Name != "anon" || !b.IsPublic || len(b.CourseIDs) != 0 || b.CourseIDs == nil {
		t.Errorf("profile-less instructor: %+v", b)
	}

	for _, h := range []func(c *gin.Context){ListInstructors, ListInstructorSchedules} {
		staff := pplRoster(t, h)
		if len(staff) != 3 {
			t.Fatalf("staff roster has %d, want all 3 instructors", len(staff))
		}
		// Ordered by full name: the blank one first, then Yudi, then Zaki.
		if staff[2].ID != shown.ID || staff[2].Username != "zaki" || staff[2].WhatsApp != "62899" ||
			pplSlot(staff[2], "Senin", "09.00 - 12.00") != "Rina M." || fmt.Sprint(staff[2].CourseIDs) != "[7]" ||
			staff[2].Vehicle != "Brio" || staff[1].ID != hidden.ID || staff[1].IsPublic {
			t.Errorf("staff roster: %+v", staff)
		}
	}

	pplFailIf(t, db, "query", pplListQuery("users"))
	pplExpect(t, callHandler(t, ListInstructors, http.MethodGet, "/i", "/i", "", asUser{ID: 1, Role: "manager"}),
		http.StatusInternalServerError, "Data instruktur tidak bisa dimuat")
}

// The guard every per-instructor write shares: the id must be a number, an
// instructor, and in the acting manager's offices.
func TestPplInstructorWritesAreScoped(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	away := pplUser(t, db, "jauh", "instructor", &o.away.ID)
	emp := pplUser(t, db, "staf", "employee", &o.mine.ID)
	writes := []struct {
		name   string
		h      func(c *gin.Context)
		method string
		body   string
	}{
		{"update", UpdateInstructor, http.MethodPut, `{"name":"X"}`},
		{"delete", DeleteInstructor, http.MethodDelete, ""},
		{"schedule", UpdateInstructorSchedule, http.MethodPut, `[]`},
	}
	for _, wr := range writes {
		call := func(id interface{}, as asUser) *httptest.ResponseRecorder {
			return callHandler(t, wr.h, wr.method, "/i/:id", fmt.Sprintf("/i/%v", id), wr.body, as)
		}
		pplExpect(t, call("abc", pplAs(o.mgr)), http.StatusBadRequest, "Instruktur tidak ditemukan")
		pplExpect(t, call(emp.ID, pplAs(o.mgr)), http.StatusNotFound, "Instruktur tidak ditemukan")
		pplExpect(t, call(99999, pplAs(o.mgr)), http.StatusNotFound, "Instruktur tidak ditemukan")
		pplExpect(t, call(away.ID, pplGhost), http.StatusUnauthorized, "Akun Anda tidak ditemukan")
		pplExpect(t, call(away.ID, pplAs(o.mgr)), http.StatusForbidden, "di kantor Anda")
	}
	var n int64
	db.Model(&models.User{}).Where("id = ?", away.ID).Count(&n)
	if n != 1 {
		t.Error("an out-of-scope instructor was deleted")
	}
}

func TestPplUpdateInstructor(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	hash, _ := bcrypt.GenerateFromPassword([]byte("lama123"), bcrypt.MinCost)
	ins := models.User{Username: "budi", FullName: "Budi", Role: "instructor", PasswordHash: string(hash), OfficeID: &o.mine.ID}
	db.Create(&ins)
	db.Create(&models.InstructorCourse{InstructorID: ins.ID, CourseID: 1})
	call := func(body string) *httptest.ResponseRecorder {
		return callHandler(t, UpdateInstructor, http.MethodPut, "/i/:id", fmt.Sprintf("/i/%d", ins.ID), body, pplAs(o.mgr))
	}
	pplExpect(t, call(`[`), http.StatusBadRequest, "")
	pplExpect(t, call(`{"name":" "}`), http.StatusBadRequest, "Isi nama lengkap")
	pplExpect(t, call(`{"name":"Budi","password":"123"}`), http.StatusBadRequest, "Kata sandi minimal 6")

	// Blank password leaves it alone; no profile row yet, so the upsert creates
	// one; hiding from the landing page sticks.
	w := call(`{"name":" Budi S. ","whatsapp":"62812","gender":"male","age":35,"vehicle":"Jazz","transmission":"matic","isPublic":false,"courseIds":[2,4]}`)
	pplExpect(t, w, http.StatusOK, "")
	dto := pplDTO(t, w)
	if dto.Name != "Budi S." || dto.WhatsApp != "62812" || dto.IsPublic || dto.Age != 35 || fmt.Sprint(dto.CourseIDs) != "[2 4]" {
		t.Errorf("response: %+v", dto)
	}
	var u models.User
	db.First(&u, ins.ID)
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("lama123")) != nil {
		t.Error("a blank password changed the stored one")
	}
	// Second edit goes through the upsert's update path, and back to public by
	// default; a new password is hashed.
	pplExpect(t, call(`{"name":"Budi S.","password":"baru1234","vehicle":"Brio"}`), http.StatusOK, "")
	var p models.InstructorProfile
	db.First(&p, "user_id = ?", ins.ID)
	var u2 models.User
	db.First(&u2, ins.ID)
	if !p.IsPublic || p.Vehicle != "Brio" || bcrypt.CompareHashAndPassword([]byte(u2.PasswordHash), []byte("baru1234")) != nil {
		t.Errorf("profile %+v / password not updated", p)
	}
	var profiles int64
	db.Model(&models.InstructorProfile{}).Where("user_id = ?", ins.ID).Count(&profiles)
	if profiles != 1 {
		t.Errorf("%d profile rows, want the upsert to keep one", profiles)
	}

	pplExpect(t, call(fmt.Sprintf(`{"name":"Budi","password":%q}`, strings.Repeat("p", 73))), http.StatusInternalServerError, "Data instruktur belum tersimpan")
}

func TestPplUpdateInstructorFailures(t *testing.T) {
	for _, tc := range []struct{ op, table string }{
		{"update", "users"}, {"create", "instructor_profiles"}, {"delete", "instructor_courses"},
	} {
		t.Run(tc.op+" "+tc.table, func(t *testing.T) {
			db := newTestDB(t)
			o := pplSeedInsOrg(t, db)
			ins := pplUser(t, db, "budi", "instructor", &o.mine.ID)
			pplFailTable(t, db, tc.op, tc.table)
			w := callHandler(t, UpdateInstructor, http.MethodPut, "/i/:id", fmt.Sprintf("/i/%d", ins.ID),
				`{"name":"Nama Baru"}`, pplAs(o.mgr))
			pplExpect(t, w, http.StatusInternalServerError, "Data instruktur belum tersimpan")
			var u models.User
			db.First(&u, ins.ID)
			if u.FullName == "Nama Baru" {
				t.Error("the name change survived a failed transaction")
			}
		})
	}
}

func TestPplDeleteInstructor(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	del := func(id uint) *httptest.ResponseRecorder {
		return callHandler(t, DeleteInstructor, http.MethodDelete, "/i/:id", fmt.Sprintf("/i/%d", id), "", pplAs(o.mgr))
	}

	busy := pplUser(t, db, "sibuk", "instructor", &o.mine.ID)
	seedStudent(t, db, "Aktif", busy.ID, 5)
	pplExpect(t, del(busy.ID), http.StatusConflict, "masih memegang murid aktif")

	// Archived or soft-deleted students still hold the foreign key and the
	// taught-hours ledger.
	archived := pplUser(t, db, "arsip", "instructor", &o.mine.ID)
	st := seedStudent(t, db, "Lulus", archived.ID, 0)
	db.Model(&st).Update("is_active", false)
	pplExpect(t, del(archived.ID), http.StatusConflict, "punya riwayat mengajar")
	gone := pplUser(t, db, "hapus", "instructor", &o.mine.ID)
	st2 := seedStudent(t, db, "Dihapus", gone.ID, 3)
	db.Delete(&st2)
	pplExpect(t, del(gone.ID), http.StatusConflict, "punya riwayat mengajar")

	free := pplUser(t, db, "bebas", "instructor", &o.mine.ID)
	db.Create(&models.InstructorProfile{UserID: free.ID, IsPublic: true})
	db.Create(&models.InstructorScheduleSlot{InstructorID: free.ID, Day: "Senin", TimeSlot: "09.00 - 12.00", Status: slotAvailable})
	db.Create(&models.InstructorCourse{InstructorID: free.ID, CourseID: 2})
	pplAttendance(t, db, free.ID, pplToday(7, 0), "approved")
	db.Create(&models.LeaveRequest{UserID: free.ID, StartDate: time.Now(), EndDate: time.Now(), Status: "pending"})
	if w := del(free.ID); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	for _, c := range []struct {
		model interface{}
		col   string
	}{
		{&models.User{}, "id"}, {&models.InstructorProfile{}, "user_id"}, {&models.InstructorScheduleSlot{}, "instructor_id"},
		{&models.InstructorCourse{}, "instructor_id"}, {&models.Attendance{}, "user_id"}, {&models.LeaveRequest{}, "user_id"},
	} {
		var n int64
		db.Model(c.model).Where(c.col+" = ?", free.ID).Count(&n)
		if n != 0 {
			t.Errorf("%T rows left behind: %d", c.model, n)
		}
	}
}

// A substitute has no student of their own, but the sessions they taught and
// the lessons booked for them name them too, with no foreign key to stop the
// delete. Either one is teaching history.
func TestPplDeleteInstructorRefusesSessionAndLessonHistory(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	del := func(id uint) *httptest.ResponseRecorder {
		return callHandler(t, DeleteInstructor, http.MethodDelete, "/i/:id", fmt.Sprintf("/i/%d", id), "", pplAs(o.mgr))
	}
	owner := pplUser(t, db, "pemilik", "instructor", &o.mine.ID)
	st := seedStudent(t, db, "Murid", owner.ID, 10)

	sub := pplUser(t, db, "pengganti", "instructor", &o.mine.ID)
	out := time.Now()
	db.Create(&models.StudentSession{StudentID: st.ID, InstructorID: sub.ID, CheckInTime: out.Add(-2 * time.Hour),
		CheckOutTime: &out, DeductedHours: 2})
	pplExpect(t, del(sub.ID), http.StatusConflict, "punya riwayat mengajar")

	booked := pplUser(t, db, "terjadwal", "instructor", &o.mine.ID)
	db.Create(&models.LearningPlan{InstructorID: booked.ID, StudentID: st.ID, ScheduledDate: time.Now().AddDate(0, 0, 3),
		StartTime: "09:00", EndTime: "11:00", Status: "planned"})
	pplExpect(t, del(booked.ID), http.StatusConflict, "punya riwayat mengajar")

	for _, id := range []uint{sub.ID, booked.ID} {
		var n int64
		db.Model(&models.User{}).Where("id = ?", id).Count(&n)
		if n != 1 {
			t.Errorf("instructor %d deleted despite their history", id)
		}
	}
}

func TestPplDeleteInstructorFailures(t *testing.T) {
	t.Run("active-student check fails", func(t *testing.T) {
		db := newTestDB(t)
		o := pplSeedInsOrg(t, db)
		ins := pplUser(t, db, "i", "instructor", &o.mine.ID)
		pplFailIf(t, db, "query", func(tx *gorm.DB) bool { return tx.Statement.Table == "students" && !tx.Statement.Unscoped })
		w := callHandler(t, DeleteInstructor, http.MethodDelete, "/i/:id", fmt.Sprintf("/i/%d", ins.ID), "", pplAs(o.mgr))
		pplExpect(t, w, http.StatusInternalServerError, "Murid instruktur ini tidak bisa diperiksa")
	})
	t.Run("history check fails", func(t *testing.T) {
		db := newTestDB(t)
		o := pplSeedInsOrg(t, db)
		ins := pplUser(t, db, "i", "instructor", &o.mine.ID)
		pplFailIf(t, db, "query", func(tx *gorm.DB) bool { return tx.Statement.Table == "students" && tx.Statement.Unscoped })
		w := callHandler(t, DeleteInstructor, http.MethodDelete, "/i/:id", fmt.Sprintf("/i/%d", ins.ID), "", pplAs(o.mgr))
		pplExpect(t, w, http.StatusInternalServerError, "Riwayat mengajar instruktur ini tidak bisa diperiksa")
	})
	for _, table := range []string{"instructor_schedule_slots", "instructor_courses", "instructor_profiles",
		"attendances", "leave_requests", "users"} {
		t.Run("delete "+table+" fails", func(t *testing.T) {
			db := newTestDB(t)
			o := pplSeedInsOrg(t, db)
			ins := pplUser(t, db, "i", "instructor", &o.mine.ID)
			db.Create(&models.InstructorProfile{UserID: ins.ID, IsPublic: true})
			pplFailTable(t, db, "delete", table)
			w := callHandler(t, DeleteInstructor, http.MethodDelete, "/i/:id", fmt.Sprintf("/i/%d", ins.ID), "", pplAs(o.mgr))
			pplExpect(t, w, http.StatusInternalServerError, "Instruktur belum terhapus")
			var n int64
			db.Model(&models.InstructorProfile{}).Where("user_id = ?", ins.ID).Count(&n)
			if n != 1 {
				t.Error("the transaction did not roll back")
			}
		})
	}
}

func TestPplUpdateInstructorSchedule(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedInsOrg(t, db)
	ins := pplUser(t, db, "i", "instructor", &o.mine.ID)
	call := func(body string) *httptest.ResponseRecorder {
		return callHandler(t, UpdateInstructorSchedule, http.MethodPut, "/i/:id/schedule", fmt.Sprintf("/i/%d/schedule", ins.ID), body, pplAs(o.mgr))
	}
	pplExpect(t, call(`{"day":"Senin"}`), http.StatusBadRequest, "")

	long := strings.Repeat("é", 70)
	body := fmt.Sprintf(`[
		{"day":"Senin","timeSlot":"09.00 - 12.00","status":" Andi S. "},
		{"day":"Selasa","timeSlot":"13.00 - 15.00","status":"  "},
		{"day":"Rabu","timeSlot":"15.00 - 17.00","status":%q},
		{"day":"Hari Raya","timeSlot":"09.00 - 12.00","status":"Siapa"},
		{"day":"Senin","timeSlot":"07.00 - 08.00","status":"Pagi"}]`, long)
	w := call(body)
	pplExpect(t, w, http.StatusOK, "")
	var grid []scheduleSlotDTO
	if err := json.Unmarshal(w.Body.Bytes(), &grid); err != nil || len(grid) != 21 {
		t.Fatalf("grid: %v %s", err, w.Body.String())
	}
	dto := instructorDTO{Schedule: grid}
	if pplSlot(dto, "Senin", "09.00 - 12.00") != "Andi S." || pplSlot(dto, "Selasa", "13.00 - 15.00") != slotAvailable ||
		pplSlot(dto, "Rabu", "15.00 - 17.00") != strings.Repeat("é", slotStatusLimit) {
		t.Errorf("grid: %+v", grid)
	}
	var stored int64
	db.Model(&models.InstructorScheduleSlot{}).Where("instructor_id = ?", ins.ID).Count(&stored)
	if stored != 3 {
		t.Errorf("%d rows stored, want 3 (off-grid cells dropped)", stored)
	}

	// Saving again updates in place.
	pplExpect(t, call(`[{"day":"Senin","timeSlot":"09.00 - 12.00","status":"Libur"}]`), http.StatusOK, "")
	db.Model(&models.InstructorScheduleSlot{}).Where("instructor_id = ?", ins.ID).Count(&stored)
	var cell models.InstructorScheduleSlot
	db.Where("instructor_id = ? AND day = ? AND time_slot = ?", ins.ID, "Senin", "09.00 - 12.00").First(&cell)
	if stored != 3 || cell.Status != slotHoliday {
		t.Errorf("re-save: %d rows, Senin pagi = %q", stored, cell.Status)
	}
	// Nothing valid to save is not an error.
	pplExpect(t, call(`[{"day":"Hari Raya","timeSlot":"x"}]`), http.StatusOK, "")

	pplFailTable(t, db, "create", "instructor_schedule_slots")
	pplExpect(t, call(`[{"day":"Kamis","timeSlot":"09.00 - 12.00","status":"Tersedia"}]`), http.StatusInternalServerError, "Jadwal instruktur belum tersimpan")
}
