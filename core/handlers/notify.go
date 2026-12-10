package handlers

// Sending the catalogue's notifications.
//
// Every sender here is best-effort and non-fatal: a lesson must still close, a
// rating must still save, and a student must still be created when WhatsApp is
// down. Failures land in the message log via SendAndLog rather than surfacing
// to the caller, which is exactly what that log is for.
//
// Nothing sends unless its catalogue entry is enabled, so a fresh install is
// silent until a manager turns each one on deliberately.

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	qrcode "github.com/skip2/go-qrcode"
	"gorm.io/gorm"
)

// notifyWeekdays and notifyMonths spell dates the way the messages are read:
// "Selasa, 10 Maret 2026", never "10/03/2026", which a reader can take for
// either day-month or month-day.
var (
	notifyWeekdays = [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	notifyMonths   = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni",
		"Juli", "Agustus", "September", "Oktober", "November", "Desember"}
)

// notifyDate renders a date for a message: "Selasa, 10 Maret 2026". It fills
// {tanggal}, which the shipped templates put after "hari".
func notifyDate(t time.Time) string {
	return fmt.Sprintf("%s, %s", notifyWeekdays[t.Weekday()], notifyDay(t))
}

// notifyDay is a date without the weekday: "10 Maret 2026".
func notifyDay(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), notifyMonths[t.Month()-1], t.Year())
}

// notifyClock renders a time of day the Indonesian way: "09.05".
func notifyClock(t time.Time) string {
	return t.Format("15.04")
}

// notifyClockText turns a stored "HH:MM" into "HH.MM" for a message.
func notifyClockText(hhmm string) string {
	return strings.Replace(hhmm, ":", ".", 1)
}

// notifyVars are the substitutions available to a template. Every field maps
// to one placeholder; the catalogue decides which are offered per kind.
type notifyVars map[string]string

// renderTemplate substitutes {tokens}. Unknown tokens are left alone — a typo
// should cost one odd-looking word, not the whole message. Save-time
// validation is what actually keeps them out.
func renderTemplate(tmpl string, vars notifyVars) string {
	if len(vars) == 0 {
		return tmpl
	}
	pairs := make([]string, 0, len(vars)*2)
	for k, v := range vars {
		pairs = append(pairs, k, v)
	}
	return strings.NewReplacer(pairs...).Replace(tmpl)
}

// notify renders and sends one notification if its kind is enabled, and
// reports whether it was queued.
//
// Returns false quietly when disabled or when the recipient has no number —
// both are ordinary states, not errors worth logging. Queued is not delivered:
// the worker sends later, and its outcome lands in the message log.
func notify(notifyType, phone string, refID *uint, vars notifyVars) bool {
	s, ok := notificationSetting(notifyType)
	if !ok || !s.Enabled || strings.TrimSpace(phone) == "" {
		return false
	}
	chatID := normalizeWhatsApp(phone) + "@c.us"
	if _, err := SendAndLog(chatID, renderTemplate(s.TemplateText, vars), notifyType, refID); err != nil {
		log.Printf("[notify] %s to %s failed: %v", notifyType, phone, err)
		return false
	}
	return true
}

// notifyWithQR is notify for the two kinds that carry the student's QR as an
// image. Falls back to a text-only send if the QR cannot be produced, because
// a welcome without a picture beats no welcome at all.
func notifyWithQR(notifyType string, student models.Student, refID *uint, vars notifyVars) {
	s, ok := notificationSetting(notifyType)
	if !ok || !s.Enabled || strings.TrimSpace(student.WhatsApp) == "" {
		return
	}
	chatID := normalizeWhatsApp(student.WhatsApp) + "@c.us"
	caption := renderTemplate(s.TemplateText, vars)

	if student.QRCode != nil && *student.QRCode != "" {
		// Same encoding as the /qr.png endpoint: the bare code, not a URL —
		// fewer modules scan faster off a phone screen held at an angle.
		if png, err := qrcode.Encode(*student.QRCode, qrcode.Medium, 512); err == nil {
			if _, err := SendImageAndLog(chatID, caption, "qr-"+*student.QRCode+".png",
				"image/png", png, notifyType, refID); err != nil {
				log.Printf("[notify] %s image to %s failed: %v", notifyType, student.WhatsApp, err)
			}
			return
		}
	}
	if _, err := SendAndLog(chatID, caption, notifyType, refID); err != nil {
		log.Printf("[notify] %s to %s failed: %v", notifyType, student.WhatsApp, err)
	}
}

// ==================== VARIABLE BUILDERS ====================

// staffContact loads a user's display name and WhatsApp number.
//
// The column is whats_app — GORM's snake_case mapping of User.WhatsApp, whose
// json tag "whatsapp" is NOT a column name. Selecting the json tag makes the
// query error and the caller silently send nothing, which is exactly how the
// instructor notifications first shipped broken. One helper so the column is
// written once.
func staffContact(id uint) (name, phone string, ok bool) {
	var u models.User
	if err := database.DB.Select("full_name, username, whats_app").
		Where("id = ?", id).First(&u).Error; err != nil {
		return "", "", false
	}
	name = u.FullName
	if name == "" {
		name = u.Username
	}
	return name, u.WhatsApp, true
}

// instructorName resolves a display name for a user id, falling back to the
// username so a message never addresses an empty string.
func instructorName(id uint) string {
	name, _, _ := staffContact(id)
	return name
}

// courseName renders a student's course, or "" when they have none — which is
// a legitimate state for the personalised programmes.
func courseName(student models.Student) string {
	if student.CourseID == nil {
		return ""
	}
	var course models.Course
	if err := database.DB.First(&course, *student.CourseID).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(course.Category + " " + course.Specifics)
}

// hoursText formats an hour count the way Indonesian writes decimals.
func hoursText(h float64) string {
	return strings.Replace(fmt.Sprintf("%.2f", h), ".", ",", 1)
}

// studentVars builds the substitutions every student-facing template shares.
func studentVars(student models.Student) notifyVars {
	link := ""
	if student.PublicToken != nil {
		link = StudentPageURL(*student.PublicToken)
	}
	return notifyVars{
		"{nama}":       student.Name,
		"{instruktur}": instructorName(student.InstructorID),
		"{kursus}":     courseName(student),
		"{link}":       link,
		"{sisa_kuota}": hoursText(student.RemainingQuotaHours),
		// The unit is a token rather than literal text in the templates
		// because it varies per student: a driving student's balance is in
		// hours, a sewing student's is in meetings, and "Sisa kuota Anda: 8
		// jam" is simply wrong for the second one.
		"{satuan_kuota}": QuotaUnitFor(student),
	}
}

// withSession adds the per-session substitutions.
func withSession(vars notifyVars, session models.StudentSession) notifyVars {
	vars["{pertemuan}"] = fmt.Sprintf("%d", session.MeetingNumber)
	vars["{tanggal}"] = notifyDate(session.CheckInTime)
	vars["{jam}"] = notifyClock(session.CheckInTime)
	vars["{materi}"] = sessionMaterialText(session)
	return vars
}

// sessionMaterialText renders what a session taught: the curriculum item's
// title when there is one, else the instructor's free-text note.
func sessionMaterialText(session models.StudentSession) string {
	if session.MaterialID != nil {
		var m models.CourseMaterial
		if err := database.DB.Select("title").First(&m, *session.MaterialID).Error; err == nil {
			return m.Title
		}
	}
	if session.MaterialNote != "" {
		return session.MaterialNote
	}
	return "-"
}

// ==================== EVENT SENDERS ====================

// leadNoCourseText fills {kursus} for a prospect who picked "not sure yet",
// so the greeting never reads "Kursus yang Anda minati: " with nothing after.
const leadNoCourseText = "belum dipilih, tim kami akan membantu Anda memilih"

// NotifyLeadSignup greets a prospect who signed up on the website, and reports
// whether they should expect the message soon, so the form only promises one
// that is on its way.
//
// The greeting is queued whether or not WhatsApp is connected — the queue
// sends it once the session is back, and the log shows it either way — but
// it is only promised while the session is up.
func NotifyLeadSignup(lead models.StudentCrm) bool {
	kursus := lead.CourseName
	if strings.TrimSpace(kursus) == "" {
		kursus = leadNoCourseText
	}
	queued := notify(NotifyLeadWelcome, lead.Phone, &lead.ID, notifyVars{
		"{nama}":   lead.Name,
		"{kursus}": kursus,
	})
	return queued && waConnected()
}

// waConnected reports whether a message queued now should go out soon: a WAHA
// client is configured and the last status WAHA reported for ITS session is
// WORKING. Rows are kept per session name, and a session configured earlier
// keeps its last status forever, so only the current one counts. Best effort
// — the stored status trails WAHA by one webhook.
func waConnected() bool {
	client := WA()
	if client == nil {
		return false
	}
	var n int64
	database.DB.Model(&models.WhatsAppSession{}).
		Where("session_name = ? AND status = ?", client.Session, "WORKING").Count(&n)
	return n > 0
}

// NotifyStudentWelcome greets a newly registered student, QR included.
func NotifyStudentWelcome(student models.Student) {
	notifyWithQR(NotifyWelcome, student, &student.ID, studentVars(student))
}

// NotifyStudentLinkResend re-sends the page link and QR.
func NotifyStudentLinkResend(student models.Student) {
	notifyWithQR(NotifyStudentLink, student, &student.ID, studentVars(student))
}

// NotifySessionOpened confirms to the student that their lesson has started.
func NotifySessionOpened(student models.Student, session models.StudentSession) {
	notify(NotifySessionStarted, student.WhatsApp, &session.ID,
		withSession(studentVars(student), session))
}

// NotifySessionClosed sends the post-lesson summary, the rating request, and a
// quota warning when the balance has fallen below the configured threshold.
//
// student must be the state AFTER the deduction, so {sisa_kuota} is what the
// student actually has left rather than what they had before the lesson.
func NotifySessionClosed(student models.Student, session models.StudentSession) {
	vars := withSession(studentVars(student), session)
	notify(NotifySessionDone, student.WhatsApp, &session.ID, vars)
	notify(NotifyFeedbackRequest, student.WhatsApp, &session.ID, vars)

	// quota_low reuses LeadTimeMinutes as an hours threshold (labelled as such
	// in the UI). Only fires on the crossing: comparing the balance before and
	// after means a student is warned once, not after every lesson.
	if s, ok := notificationSetting(NotifyQuotaLow); ok && s.Enabled {
		threshold := float64(s.LeadTimeMinutes)
		before := student.RemainingQuotaHours + session.DeductedHours
		if student.RemainingQuotaHours <= threshold && before > threshold {
			notify(NotifyQuotaLow, student.WhatsApp, &session.ID, vars)
		}
	}
}

// NotifyFeedbackToInstructor tells an instructor a student rated their session.
func NotifyFeedbackToInstructor(session models.StudentSession, student models.Student, rating int, comment string) {
	name, phone, ok := staffContact(session.InstructorID)
	if !ok {
		return
	}
	if comment == "" {
		comment = "(tanpa komentar)"
	}
	notify(NotifyFeedbackReceived, phone, &session.ID, notifyVars{
		"{instruktur}": name,
		"{murid}":      student.Name,
		"{rating}":     fmt.Sprintf("%d", rating),
		"{komentar}":   comment,
		"{pertemuan}":  fmt.Sprintf("%d", session.MeetingNumber),
	})
}

// ==================== SCHEDULED SENDERS ====================

// sendSessionReminders messages students whose lesson starts within the
// configured lead time and has not been reminded yet.
//
// reminder_sent on the plan is the idempotency guard: the dispatcher ticks
// every minute, and without it a student inside the window would be reminded
// once a minute until the lesson began.
func sendSessionReminders(now time.Time) {
	s, ok := notificationSetting(NotifySessionReminder)
	if !ok || !s.Enabled {
		return
	}
	lead := time.Duration(s.LeadTimeMinutes) * time.Minute
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// Every day the lead window touches, not just today: a lesson at 00:30
	// with a two-hour lead is due its reminder at 22:30 the evening before,
	// and reading only today's plans sent it at midnight instead.
	windowEnd := now.Add(lead)
	lastDay := time.Date(windowEnd.Year(), windowEnd.Month(), windowEnd.Day(), 0, 0, 0, 0, now.Location())
	var plans []models.LearningPlan
	if err := database.DB.Preload("Student").
		Where("status = ? AND reminder_sent = ? AND scheduled_date >= ? AND scheduled_date < ?",
			"planned", false, today, lastDay.AddDate(0, 0, 1)).
		Where("student_id IN (?)", activeStudentIDs()).
		Find(&plans).Error; err != nil {
		return
	}

	for _, plan := range plans {
		start, err := planStartTime(plan, now.Location())
		if err != nil {
			continue
		}
		// Inside the window and not yet past. A lesson already under way is
		// not worth a "starting soon".
		if start.Sub(now) > lead || start.Before(now) {
			continue
		}
		vars := studentVars(plan.Student)
		vars["{tanggal}"] = notifyDate(start)
		vars["{jam}"] = notifyClock(start)
		vars["{materi}"] = planMaterialText(plan)
		vars["{pertemuan}"] = ""

		// Marked before sending, so a send that fails or a process that dies
		// mid-flight cannot produce a reminder loop. The message log records
		// what actually went out.
		if database.DB.Model(&models.LearningPlan{}).
			Where("id = ? AND reminder_sent = ?", plan.ID, false).
			Update("reminder_sent", true).RowsAffected == 0 {
			continue // another tick claimed it
		}
		notify(NotifySessionReminder, plan.Student.WhatsApp, &plan.ID, vars)
	}
}

// activeStudentIDs is the subquery of students who can still take a lesson.
//
// Archiving (by hand, or when the quota runs out) leaves the student's
// planned lessons in place, and an archived student cannot open a session.
// Without this, someone who had quit kept getting "your lesson starts soon",
// and their instructor's morning schedule still sent them out to teach them.
func activeStudentIDs() *gorm.DB {
	return database.DB.Model(&models.Student{}).Select("id").Where("is_active = ?", true)
}

// planMaterialText renders what a scheduled lesson will teach.
func planMaterialText(plan models.LearningPlan) string {
	if plan.MaterialID != nil {
		var m models.CourseMaterial
		if err := database.DB.Select("title").First(&m, *plan.MaterialID).Error; err == nil {
			return m.Title
		}
	}
	if plan.MaterialNote != "" {
		return plan.MaterialNote
	}
	return "-"
}

// planStartTime combines a plan's date with its "HH:MM" start.
func planStartTime(plan models.LearningPlan, loc *time.Location) (time.Time, error) {
	t, err := time.Parse("15:04", plan.StartTime)
	if err != nil {
		return time.Time{}, err
	}
	d := plan.ScheduledDate
	return time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), 0, 0, loc), nil
}

// dailyScheduleCatchUp is how long after its configured minute the daily
// schedule is still sent if that minute was missed.
const dailyScheduleCatchUp = 60

// sendDailySchedules gives each instructor their day, once, at the configured
// minute past midnight.
func sendDailySchedules(now time.Time) {
	s, ok := notificationSetting(NotifyDailySchedule)
	if !ok || !s.Enabled {
		return
	}
	// LeadTimeMinutes is minutes past midnight for this kind. Due from that
	// minute for dailyScheduleCatchUp more, not in that minute alone: a
	// restart, a worker-lock handover or a slow tick over that one minute
	// used to skip the instructors' day entirely.
	mins := now.Hour()*60 + now.Minute()
	if mins < s.LeadTimeMinutes || mins >= s.LeadTimeMinutes+dailyScheduleCatchUp {
		return
	}

	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var plans []models.LearningPlan
	if err := database.DB.Preload("Student").
		Where("status = ? AND scheduled_date >= ? AND scheduled_date < ?",
			"planned", today, today.AddDate(0, 0, 1)).
		Where("student_id IN (?)", activeStudentIDs()).
		Order("start_time ASC").Find(&plans).Error; err != nil {
		return
	}

	// Claim the day, once, after the plans have been read: a pass that could
	// not read them leaves the day for the next tick.
	day := now.Format("2006-01-02")
	if database.DB.Model(&models.NotificationSchedule{}).
		Where("notification_type = ? AND (last_sent_date IS NULL OR last_sent_date <> ?)", NotifyDailySchedule, day).
		Update("last_sent_date", day).RowsAffected == 0 {
		return // already sent today
	}

	byInstructor := map[uint][]models.LearningPlan{}
	for _, p := range plans {
		byInstructor[p.InstructorID] = append(byInstructor[p.InstructorID], p)
	}
	for instructorID, list := range byInstructor {
		name, phone, ok := staffContact(instructorID)
		if !ok {
			continue
		}
		lines := make([]string, 0, len(list))
		for _, p := range list {
			lines = append(lines, fmt.Sprintf("• %s–%s %s", notifyClockText(p.StartTime), notifyClockText(p.EndTime), p.Student.Name))
		}
		id := instructorID
		notify(NotifyDailySchedule, phone, &id, notifyVars{
			"{instruktur}":   name,
			"{tanggal}":      notifyDate(now),
			"{jumlah_murid}": fmt.Sprintf("%d", len(list)),
			"{jadwal}":       strings.Join(lines, "\n"),
		})
	}
}

// runNotificationDispatcher runs the time-driven notifications until ctx ends.
//
// A one-minute tick rather than a cron library: the two schedule kinds are
// "within N minutes of a lesson" and "at one time of day", both of which a
// minute tick expresses directly, and it adds no dependency. Idempotency lives
// in the senders (reminder_sent, the exact-minute match), not here, so a
// restart mid-day neither repeats nor skips.
func runNotificationDispatcher(ctx context.Context) {
	// Align to the next minute so the daily send lands on its configured
	// minute rather than drifting by however long boot took.
	align := time.NewTimer(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)))
	defer align.Stop()
	select {
	case <-ctx.Done():
		return
	case <-align.C:
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			runDispatch(now)
		}
	}
}

// dispatchTicks runs one dispatch pass per tick until ticks is closed. Split out
// of the goroutine so a test can feed it ticks instead of waiting on the clock.
func dispatchTicks(ticks <-chan time.Time) {
	for now := range ticks {
		runDispatch(now)
	}
}

// runDispatch is one pass. Separate so a panic in one sender cannot take the
// dispatcher goroutine down with it.
func runDispatch(now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[notify] dispatcher recovered: %v", r)
		}
	}()
	sendSessionReminders(now)
	sendDailySchedules(now)
}
