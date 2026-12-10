package handlers

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"gorm.io/gorm"
)

// msgEnable switches a notification kind on with the given lead time and
// wording (blank wording keeps the shipped default).
func msgEnable(t *testing.T, db *gorm.DB, kind string, lead int, tmpl string) {
	t.Helper()
	if err := db.Create(&models.NotificationSchedule{NotificationType: kind, Enabled: true,
		LeadTimeMinutes: lead, TemplateText: tmpl}).Error; err != nil {
		t.Fatal(err)
	}
}

// msgNotifyFixture is a student with a course, a QR, a page link and an
// instructor who has a WhatsApp number.
type msgNotifyFixture struct {
	instructor models.User
	student    models.Student
	course     models.Course
}

func msgNotifySetup(t *testing.T) (*gorm.DB, msgNotifyFixture) {
	t.Helper()
	db := msgDB(t)
	msgOpenPolicy(t, db)
	t.Setenv("PUBLIC_BASE_URL", "https://ypa.test/")
	ins := models.User{Username: "budi", FullName: "Pak Budi", Role: "instructor", WhatsApp: "081299990000", PasswordHash: "x"}
	db.Create(&ins)
	course := models.Course{Category: "Menjahit", Specifics: "Dasar"}
	db.Create(&course)
	db.Create(&models.CourseCategory{Name: "Menjahit", QuotaUnit: models.QuotaUnitMeetings})
	student := models.Student{Name: "Ani", InstructorID: ins.ID, WhatsApp: "0812-1111-2222", Gender: "female",
		IsActive: true, RemainingQuotaHours: 6.5, TotalQuotaHours: 10, CourseID: &course.ID,
		PublicToken: msgStr("tok123"), QRCode: msgStr("QR42")}
	db.Create(&student)
	return db, msgNotifyFixture{instructor: ins, student: student, course: course}
}

// The welcome carries the QR as an image, captioned with every student
// token filled in.
func TestMsgNotifyStudentWelcomeSendsQRImage(t *testing.T) {
	db, fx := msgNotifySetup(t)
	msgEnable(t, db, NotifyWelcome, 0, "Halo {nama}, kursus {kursus} bersama {instruktur}. {link}")

	NotifyStudentWelcome(fx.student)

	rows := msgLogs(t, db)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	r := rows[0]
	if r.MessageType != "image" || r.MediaFilename != "qr-QR42.png" || r.MediaMimeType != "image/png" ||
		r.ChatID != "6281211112222@c.us" || r.Context != NotifyWelcome || r.ContextRefID == nil || *r.ContextRefID != fx.student.ID {
		t.Fatalf("row = %+v", r)
	}
	if r.Content != "Halo Ani, kursus Menjahit Dasar bersama Pak Budi. https://ypa.test/s/tok123" {
		t.Fatalf("caption = %q", r.Content)
	}
	png, err := base64.StdEncoding.DecodeString(*r.MediaPayload)
	if err != nil || !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatalf("payload is not a PNG (%v)", err)
	}
}

// Without a QR (or with one that cannot be encoded) the welcome still goes,
// as text.
func TestMsgNotifyWithQRFallsBackToText(t *testing.T) {
	db, fx := msgNotifySetup(t)
	msgEnable(t, db, NotifyStudentLink, 0, "Link {nama}: {link}")

	noQR := fx.student
	noQR.QRCode = nil
	NotifyStudentLinkResend(noQR)

	tooLong := fx.student
	tooLong.QRCode = msgStr(strings.Repeat("a", 3000)) // beyond any QR version
	NotifyStudentLinkResend(tooLong)

	rows := msgLogs(t, db)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	for _, r := range rows {
		if r.MessageType != "text" || r.Content != "Link Ani: https://ypa.test/s/tok123" || r.Context != NotifyStudentLink {
			t.Fatalf("row = %+v", r)
		}
	}
}

// Disabled kinds and students without a number send nothing; an opted-out
// student's welcome is recorded as blocked, image and text alike.
func TestMsgNotifyWithQRSkipsAndBlocks(t *testing.T) {
	db, fx := msgNotifySetup(t)
	NotifyStudentWelcome(fx.student) // not enabled
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("a disabled kind sent %d message(s)", len(rows))
	}

	msgEnable(t, db, NotifyWelcome, 0, "")
	noPhone := fx.student
	noPhone.WhatsApp = "  "
	NotifyStudentWelcome(noPhone)
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("a student without a number got %d message(s)", len(rows))
	}

	if _, err := recordOptOut("6281211112222", "keyword", "STOP"); err != nil {
		t.Fatal(err)
	}
	NotifyStudentWelcome(fx.student) // image path
	noQR := fx.student
	noQR.QRCode = nil
	NotifyStudentWelcome(noQR) // text path
	rows := msgLogs(t, db)
	if len(rows) != 2 || rows[0].Status != statusBlocked || rows[0].MessageType != "image" ||
		rows[1].Status != statusBlocked || rows[1].MessageType != "text" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestMsgStaffContactAndCourseName(t *testing.T) {
	db, fx := msgNotifySetup(t)
	bare := models.User{Username: "siti", Role: "instructor", WhatsApp: "0813", PasswordHash: "x"}
	db.Create(&bare)

	if name, phone, ok := staffContact(fx.instructor.ID); !ok || name != "Pak Budi" || phone != "081299990000" {
		t.Fatalf("named = %q %q %v", name, phone, ok)
	}
	if name, _, ok := staffContact(bare.ID); !ok || name != "siti" {
		t.Fatalf("no full name should fall back to the username, got %q %v", name, ok)
	}
	if name, _, ok := staffContact(9999); ok || name != "" {
		t.Fatalf("missing user = %q %v", name, ok)
	}
	if got := instructorName(9999); got != "" {
		t.Fatalf("instructorName(missing) = %q", got)
	}

	if got := courseName(models.Student{}); got != "" {
		t.Fatalf("no course = %q", got)
	}
	if got := courseName(models.Student{CourseID: msgUint(9999)}); got != "" {
		t.Fatalf("missing course = %q", got)
	}
	if got := courseName(fx.student); got != "Menjahit Dasar" {
		t.Fatalf("course = %q", got)
	}
}

func TestMsgSessionAndPlanMaterialText(t *testing.T) {
	db, fx := msgNotifySetup(t)
	m := models.CourseMaterial{CourseID: fx.course.ID, SortOrder: 1, Title: "Pola Rok"}
	db.Create(&m)

	for _, tc := range []struct {
		id   *uint
		note string
		want string
	}{
		{&m.ID, "ignored", "Pola Rok"},
		{msgUint(9999), "catatan bebas", "catatan bebas"}, // material gone: fall back to the note
		{nil, "", "-"},
	} {
		if got := sessionMaterialText(models.StudentSession{MaterialID: tc.id, MaterialNote: tc.note}); got != tc.want {
			t.Errorf("session %v/%q = %q, want %q", tc.id, tc.note, got, tc.want)
		}
		if got := planMaterialText(models.LearningPlan{MaterialID: tc.id, MaterialNote: tc.note}); got != tc.want {
			t.Errorf("plan %v/%q = %q, want %q", tc.id, tc.note, got, tc.want)
		}
	}
}

func TestMsgRenderTemplateWithoutVarsIsUnchanged(t *testing.T) {
	if got := renderTemplate("Halo {nama}", nil); got != "Halo {nama}" {
		t.Fatalf("got %q", got)
	}
}

func msgSession(fx msgNotifyFixture, deducted float64) models.StudentSession {
	s := models.StudentSession{StudentID: fx.student.ID, InstructorID: fx.instructor.ID, MeetingNumber: 3,
		CheckInTime: time.Date(2026, 3, 10, 9, 5, 0, 0, time.Local), DeductedHours: deducted, MaterialNote: "Jahit lurus"}
	s.ID = 77
	return s
}

func TestMsgNotifySessionOpened(t *testing.T) {
	db, fx := msgNotifySetup(t)
	msgEnable(t, db, NotifySessionStarted, 0, "{nama} ke-{pertemuan} {tanggal} {jam} {materi} {sisa_kuota} {satuan_kuota}")

	NotifySessionOpened(fx.student, msgSession(fx, 0))
	rows := msgLogs(t, db)
	if len(rows) != 1 || rows[0].Content != "Ani ke-3 Selasa, 10 Maret 2026 09.05 Jahit lurus 6,50 pertemuan" ||
		rows[0].Context != NotifySessionStarted || *rows[0].ContextRefID != 77 {
		t.Fatalf("rows = %+v", rows)
	}
}

// The quota warning fires on the lesson that crosses the threshold, once.
func TestMsgNotifySessionClosedWarnsOnCrossing(t *testing.T) {
	db, fx := msgNotifySetup(t)
	msgEnable(t, db, NotifySessionDone, 0, "selesai {sisa_kuota}")
	msgEnable(t, db, NotifyFeedbackRequest, 0, "nilai {link}")
	msgEnable(t, db, NotifyQuotaLow, 4, "sisa {sisa_kuota} {satuan_kuota}")

	after := fx.student
	after.RemainingQuotaHours = 3
	NotifySessionClosed(after, msgSession(fx, 2)) // 5 -> 3 crosses 4
	contexts := func() []string {
		var out []string
		for _, r := range msgLogs(t, db) {
			out = append(out, r.Context+": "+r.Content)
		}
		return out
	}
	want := []string{"session_done: selesai 3,00", "feedback_request: nilai https://ypa.test/s/tok123", "quota_low: sisa 3,00 pertemuan"}
	if got := contexts(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("sent %v, want %v", got, want)
	}

	after.RemainingQuotaHours = 2
	NotifySessionClosed(after, msgSession(fx, 1)) // 3 -> 2, already below
	if got := contexts(); len(got) != 5 {
		t.Fatalf("second lesson sent %v; the warning must not repeat", got[3:])
	}
}

func TestMsgNotifySessionClosedWithoutQuotaWarning(t *testing.T) {
	db, fx := msgNotifySetup(t)
	msgEnable(t, db, NotifySessionDone, 0, "")
	after := fx.student
	after.RemainingQuotaHours = 0
	NotifySessionClosed(after, msgSession(fx, 5)) // would cross, but quota_low is off
	rows := msgLogs(t, db)
	if len(rows) != 1 || rows[0].Context != NotifySessionDone {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestMsgNotifyFeedbackToInstructor(t *testing.T) {
	db, fx := msgNotifySetup(t)
	msgEnable(t, db, NotifyFeedbackReceived, 0, "{instruktur}: {murid} {rating}/5 ke-{pertemuan} — {komentar}")

	NotifyFeedbackToInstructor(msgSession(fx, 1), fx.student, 5, "")
	rows := msgLogs(t, db)
	if len(rows) != 1 || rows[0].Content != "Pak Budi: Ani 5/5 ke-3 — (tanpa komentar)" ||
		rows[0].ChatID != "6281299990000@c.us" || rows[0].ContactType != "instructor" {
		t.Fatalf("rows = %+v", rows)
	}

	orphan := msgSession(fx, 1)
	orphan.InstructorID = 9999
	NotifyFeedbackToInstructor(orphan, fx.student, 4, "bagus")
	if rows := msgLogs(t, db); len(rows) != 1 {
		t.Fatalf("an unknown instructor was messaged: %d rows", len(rows))
	}
}

func msgPlan(t *testing.T, db *gorm.DB, fx msgNotifyFixture, day time.Time, start, status string, reminded bool) models.LearningPlan {
	t.Helper()
	p := models.LearningPlan{InstructorID: fx.instructor.ID, StudentID: fx.student.ID, ScheduledDate: day,
		StartTime: start, EndTime: "23:59", Status: status, MaterialNote: "Pola " + start}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	if reminded {
		db.Model(&p).Update("reminder_sent", true)
	}
	return p
}

// Reminders go to lessons starting within the lead time, once each.
func TestMsgSendSessionReminders(t *testing.T) {
	db, fx := msgNotifySetup(t)
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.Local)
	now := day.Add(10 * time.Hour)

	due := msgPlan(t, db, fx, day, "11:00", "planned", false)
	msgPlan(t, db, fx, day, "13:00", "planned", false)                  // beyond the lead time
	msgPlan(t, db, fx, day, "09:30", "planned", false)                  // already started
	msgPlan(t, db, fx, day, "pagi", "planned", false)                   // unparseable
	msgPlan(t, db, fx, day, "10:30", "planned", true)                   // already reminded
	msgPlan(t, db, fx, day, "10:45", "cancelled", false)                // not planned
	msgPlan(t, db, fx, day.AddDate(0, 0, 1), "10:15", "planned", false) // tomorrow

	sendSessionReminders(now) // disabled: nothing
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("disabled reminders sent %d", len(rows))
	}

	msgEnable(t, db, NotifySessionReminder, 120, "{nama} {tanggal} {jam} {materi} [{pertemuan}]")
	sendSessionReminders(now)
	sendSessionReminders(now.Add(time.Minute)) // the next tick must not repeat it
	rows := msgLogs(t, db)
	if len(rows) != 1 || rows[0].Content != "Ani Selasa, 10 Maret 2026 11.00 Pola 11:00 []" ||
		rows[0].Context != NotifySessionReminder || *rows[0].ContextRefID != due.ID {
		t.Fatalf("rows = %+v", rows)
	}
	var got models.LearningPlan
	db.First(&got, due.ID)
	if !got.ReminderSent {
		t.Fatal("the reminded plan was not marked")
	}
}

// A lesson just after midnight is due its reminder the evening before, when
// the lead window crosses into tomorrow.
func TestMsgSendSessionRemindersAcrossMidnight(t *testing.T) {
	db, fx := msgNotifySetup(t)
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.Local)
	early := msgPlan(t, db, fx, day.AddDate(0, 0, 1), "00:30", "planned", false)
	msgPlan(t, db, fx, day.AddDate(0, 0, 1), "09:00", "planned", false) // tomorrow, outside the window
	msgEnable(t, db, NotifySessionReminder, 120, "{nama} {tanggal} {jam}")

	sendSessionReminders(day.Add(22*time.Hour + 45*time.Minute))
	rows := msgLogs(t, db)
	if len(rows) != 1 || *rows[0].ContextRefID != early.ID || rows[0].Content != "Ani Rabu, 11 Maret 2026 00.30" {
		t.Fatalf("rows = %+v", rows)
	}
}

// When another tick claims the plan between the read and the mark, this one
// sends nothing.
func TestMsgSendSessionRemindersLosesClaimRace(t *testing.T) {
	db, fx := msgNotifySetup(t)
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.Local)
	plan := msgPlan(t, db, fx, day, "11:00", "planned", false)
	msgEnable(t, db, NotifySessionReminder, 120, "")

	fired := false
	if err := db.Callback().Query().After("gorm:query").Register("msg_rival_tick", func(tx *gorm.DB) {
		if tx.Statement.Table == "learning_plans" && !fired {
			fired = true
			database.DB.Exec("UPDATE learning_plans SET reminder_sent = ? WHERE id = ?", true, plan.ID)
		}
	}); err != nil {
		t.Fatal(err)
	}

	sendSessionReminders(day.Add(10 * time.Hour))
	if !fired {
		t.Fatal("the rival claim never ran")
	}
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("sent %d reminder(s) for a plan another tick claimed", len(rows))
	}
}

func TestMsgSchedulersStopOnUnreadablePlans(t *testing.T) {
	db, _ := msgNotifySetup(t)
	msgEnable(t, db, NotifySessionReminder, 120, "")
	msgEnable(t, db, NotifyDailySchedule, 6*60, "")
	db.Migrator().DropTable(&models.LearningPlan{})

	now := time.Date(2026, 3, 10, 6, 0, 0, 0, time.Local)
	sendSessionReminders(now)
	sendDailySchedules(now)
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("sent %d message(s) with no plans readable", len(rows))
	}
}

// Each instructor gets their own day at the configured minute, and only then.
func TestMsgSendDailySchedules(t *testing.T) {
	db, fx := msgNotifySetup(t)
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.Local)
	at := day.Add(6 * time.Hour)
	msgPlan(t, db, fx, day, "13:00", "planned", false)
	msgPlan(t, db, fx, day, "09:00", "planned", false)
	msgPlan(t, db, fx, day, "10:00", "completed", false) // not planned
	orphan := models.LearningPlan{InstructorID: 9999, StudentID: fx.student.ID, ScheduledDate: day,
		StartTime: "08:00", EndTime: "09:00", Status: "planned"}
	db.Create(&orphan) // instructor without an account: skipped

	sendDailySchedules(at) // disabled
	msgEnable(t, db, NotifyDailySchedule, 6*60, "{instruktur} {tanggal} {jumlah_murid}\n{jadwal}")
	sendDailySchedules(at.Add(-time.Minute))                       // not yet due
	sendDailySchedules(at.Add(dailyScheduleCatchUp * time.Minute)) // past the catch-up window
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("sent %d outside the configured window or while disabled", len(rows))
	}

	sendDailySchedules(at)
	rows := msgLogs(t, db)
	want := "Pak Budi Selasa, 10 Maret 2026 2\n• 09.00–23.59 Ani\n• 13.00–23.59 Ani"
	if len(rows) != 1 || rows[0].Content != want || rows[0].Context != NotifyDailySchedule ||
		*rows[0].ContextRefID != fx.instructor.ID || rows[0].ChatID != "6281299990000@c.us" {
		t.Fatalf("rows = %+v", rows)
	}

	// Later ticks the same day do not send it again.
	sendDailySchedules(at.Add(time.Minute))
	sendDailySchedules(at.Add(30 * time.Minute))
	if rows := msgLogs(t, db); len(rows) != 1 {
		t.Fatalf("%d schedules sent in one day", len(rows))
	}
}

// A missed minute (a restart, a worker handover) is caught up later within
// the window, instead of the instructors getting nothing that day.
func TestPass8DailyScheduleCatchesUpAMissedMinute(t *testing.T) {
	db, fx := msgNotifySetup(t)
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.Local)
	msgPlan(t, db, fx, day, "09:00", "planned", false)
	msgEnable(t, db, NotifyDailySchedule, 6*60, "")

	sendDailySchedules(day.Add(6*time.Hour + 7*time.Minute)) // 06:00 was missed
	if rows := msgLogs(t, db); len(rows) != 1 {
		t.Fatalf("%d schedules after a missed minute, want 1", len(rows))
	}
	// The next day is sent again.
	next := day.AddDate(0, 0, 1)
	msgPlan(t, db, fx, next, "09:00", "planned", false)
	sendDailySchedules(next.Add(6 * time.Hour))
	if rows := msgLogs(t, db); len(rows) != 2 {
		t.Fatalf("%d schedules over two days, want 2", len(rows))
	}
}

// The dispatcher runs one pass per tick until its ticker stops.
func TestMsgDispatchTicksRunsEachTick(t *testing.T) {
	db, fx := msgNotifySetup(t)
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.Local)
	msgPlan(t, db, fx, day, "09:00", "planned", false)
	msgEnable(t, db, NotifyDailySchedule, 6*60, "")

	ticks := make(chan time.Time, 2)
	ticks <- day.Add(6 * time.Hour)
	ticks <- day.Add(6*time.Hour + time.Minute)
	close(ticks)
	dispatchTicks(ticks) // returns once the channel is drained and closed

	if rows := msgLogs(t, db); len(rows) != 1 || rows[0].Context != NotifyDailySchedule {
		t.Fatalf("rows = %+v", rows)
	}
}

// A panicking pass is recovered, so one bad tick cannot stop the dispatcher.
func TestMsgRunDispatchRecoversFromPanic(t *testing.T) {
	msgDB(t)
	saved := database.DB
	database.DB = nil
	defer func() { database.DB = saved }()
	runDispatch(time.Now()) // must not panic
}

func TestMsgListNotificationsMergesStoredSettings(t *testing.T) {
	db := msgDB(t)
	db.Create(&models.NotificationSchedule{NotificationType: NotifyWelcome, Enabled: true, TemplateText: "Halo {nama}"})
	db.Create(&models.NotificationSchedule{NotificationType: NotifySessionReminder, Enabled: true, LeadTimeMinutes: 30, TemplateText: "  "})
	db.Create(&models.NotificationSchedule{NotificationType: "retired_kind", Enabled: true}) // not in the catalogue

	w := callHandler(t, ListNotifications, http.MethodGet, "/n", "/n", "", msgManager)
	var out struct{ Data []NotificationSetting }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != len(NotificationCatalog) {
		t.Fatalf("returned %d kinds, want the %d in the catalogue", len(out.Data), len(NotificationCatalog))
	}
	byType := map[string]NotificationSetting{}
	for i, s := range out.Data {
		if s.Type != NotificationCatalog[i].Type {
			t.Fatalf("position %d is %s, want catalogue order (%s)", i, s.Type, NotificationCatalog[i].Type)
		}
		byType[s.Type] = s
	}
	if s := byType[NotifyWelcome]; !s.Enabled || s.TemplateText != "Halo {nama}" {
		t.Fatalf("welcome = %+v", s)
	}
	// A blank stored wording falls back to the shipped one.
	if s := byType[NotifySessionReminder]; !s.Enabled || s.LeadTimeMinutes != 30 || s.TemplateText != kindByType[NotifySessionReminder].Default {
		t.Fatalf("reminder = %+v", s)
	}
	// Untouched kinds are off, with their defaults.
	if s := byType[NotifyDailySchedule]; s.Enabled || s.LeadTimeMinutes != 6*60 {
		t.Fatalf("daily = %+v", s)
	}
}

func TestMsgNotificationSettingUnknownType(t *testing.T) {
	msgDB(t)
	if _, ok := notificationSetting("nope"); ok {
		t.Fatal("an unknown kind resolved")
	}
	if notify("nope", "0812", nil, nil) {
		t.Fatal("an unknown kind was sent")
	}
}

func msgPutNotification(t *testing.T, kind, body string) (int, map[string]any) {
	t.Helper()
	w := callHandler(t, UpdateNotification, http.MethodPut, "/n/:type", "/n/"+kind, body, msgManager)
	return w.Code, decodeJSON(t, w)
}

func TestMsgUpdateNotification(t *testing.T) {
	db := msgDB(t)

	// First save of a kind creates its row from the shipped defaults.
	code, got := msgPutNotification(t, NotifyQuotaLow, `{"enabled":true}`)
	if code != http.StatusOK || got["message"] != "Notifikasi sudah disimpan." {
		t.Fatalf("enable: %d %v", code, got)
	}
	var row models.NotificationSchedule
	db.Where("notification_type = ?", NotifyQuotaLow).First(&row)
	if !row.Enabled || row.LeadTimeMinutes != 4 || row.TemplateText != kindByType[NotifyQuotaLow].Default {
		t.Fatalf("created = %+v", row)
	}

	// A later save edits the same row.
	code, got = msgPutNotification(t, NotifyQuotaLow, `{"leadTimeMinutes":2,"templateText":"  sisa {sisa_kuota}  "}`)
	data := got["data"].(map[string]any)
	if code != http.StatusOK || data["leadTimeMinutes"] != float64(2) || data["templateText"] != "sisa {sisa_kuota}" || data["enabled"] != true {
		t.Fatalf("edit: %d %v", code, got)
	}

	// A blank wording restores the default rather than sending nothing.
	msgPutNotification(t, NotifyQuotaLow, `{"templateText":"   "}`)
	var n int64
	db.Model(&models.NotificationSchedule{}).Count(&n)
	db.Where("notification_type = ?", NotifyQuotaLow).First(&row)
	if n != 1 || row.TemplateText != kindByType[NotifyQuotaLow].Default || row.LeadTimeMinutes != 2 {
		t.Fatalf("rows %d, row = %+v", n, row)
	}
}

func TestMsgUpdateNotificationRejects(t *testing.T) {
	db := msgDB(t)
	cases := []struct {
		kind, body string
		code       int
		err        string
	}{
		{"upsell", `{"enabled":true}`, http.StatusNotFound, "Jenis notifikasi ini tidak kami kenali. Muat ulang halaman, lalu coba lagi."},
		{NotifyWelcome, `{"enabled":`, http.StatusBadRequest, requestUnreadableText},
		{NotifySessionReminder, `{"leadTimeMinutes":-1}`, http.StatusBadRequest, "Jeda waktu tidak boleh kurang dari 0."},
		// A time of day for this kind: 1440 never matches the dispatcher's clock.
		{NotifyDailySchedule, `{"leadTimeMinutes":1440}`, http.StatusBadRequest, "Jam kirim harus antara 00.00 dan 23.59."},
		{NotifyFeedbackReceived, `{"templateText":"{instruktur} {sisa_kuota}"}`, http.StatusBadRequest,
			"Placeholder ini tidak tersedia untuk notifikasi ini: {sisa_kuota}. Gunakan placeholder yang tercantum di atas kolom teks."},
	}
	for _, tc := range cases {
		code, got := msgPutNotification(t, tc.kind, tc.body)
		if code != tc.code || got["error"] != tc.err {
			t.Errorf("%s %s: %d %v", tc.kind, tc.body, code, got)
		}
	}
	var n int64
	db.Model(&models.NotificationSchedule{}).Count(&n)
	if n != 0 {
		t.Fatalf("rejected saves stored %d row(s)", n)
	}
}

func TestMsgUpdateNotificationSaveFailure(t *testing.T) {
	db := msgDB(t)
	msgFailWrites(t, db, "notification_schedules")
	code, got := msgPutNotification(t, NotifyWelcome, `{"enabled":true}`)
	if code != http.StatusInternalServerError || got["error"] != "Notifikasi belum tersimpan. Coba lagi." {
		t.Fatalf("got %d %v", code, got)
	}
}
