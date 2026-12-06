package handlers

// The public student page (publicstudent.go) and the student's own write
// surface (publicstudentportal.go): the last-4 gate and its cookie, login by
// WhatsApp number, the QR image, opening a session, rating one, reading
// pre-read files, and the staff view of the ratings.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// stuPublicEnv sets the gate secret and a plain-HTTP base URL, and gives the
// test fresh attempt limiters.
func stuPublicEnv(t *testing.T) {
	t.Helper()
	t.Setenv("JWT_SECRET", "stu-test-secret")
	t.Setenv("PUBLIC_BASE_URL", "http://localhost:4200")
	prevUnlock, prevLogin := unlockLimiter, loginLimiter
	unlockLimiter = newAttemptLimiter(time.Hour, maxUnlockPerHour)
	loginLimiter = newAttemptLimiter(loginWindow, maxLoginAttempts)
	t.Cleanup(func() { unlockLimiter, loginLimiter = prevUnlock, prevLogin })
}

// stuPublicStudent seeds a student with a page token and QR code.
func stuPublicStudent(t *testing.T, db *gorm.DB, name string, instructorID uint, quota float64) models.Student {
	t.Helper()
	s := seedStudent(t, db, name, instructorID, quota)
	stuGiveTokens(t, db, &s)
	return s
}

func stuPublic(t *testing.T, h gin.HandlerFunc, method, route, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	rq := stuReq{method: method, route: route, path: path, cookies: cookies}
	if body != "" {
		rq.body, rq.contentType = stuJSON(body)
	}
	return stuDo(t, h, rq)
}

func stuValidCookie(s models.Student) *http.Cookie {
	return stuUnlockCookie(*s.PublicToken, time.Now().Add(time.Hour))
}

func stuPage(t *testing.T, w *httptest.ResponseRecorder) publicStudentPage {
	t.Helper()
	var p publicStudentPage
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("not a page (%d): %s", w.Code, w.Body.String())
	}
	return p
}

// ==================== PublicStudentPage and the gate ====================

func TestStuPublicStudentPageGate(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := stuPublicStudent(t, db, "Ani Lestari", ins.ID, 10)
	other := stuPublicStudent(t, db, "Budi", ins.ID, 10)
	tok := *s.PublicToken
	get := func(cookies ...*http.Cookie) *httptest.ResponseRecorder {
		return stuPublic(t, PublicStudentPage, http.MethodGet, "/students/:token", "/students/"+tok, "", cookies...)
	}

	if w := stuPublic(t, PublicStudentPage, http.MethodGet, "/students/:token", "/students/nope", ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", w.Code)
	}
	if _, ok := findStudentByToken(""); ok {
		t.Fatal("an empty token resolved to a student")
	}
	exp := time.Now().Add(time.Hour)
	gated := map[string]*http.Cookie{
		"no cookie":         nil,
		"no signature part": {Name: unlockCookieName, Value: "just-one-part"},
		"unparseable time":  {Name: unlockCookieName, Value: "yesterday." + unlockSignature(tok, exp.Unix())},
		"expired":           stuUnlockCookie(tok, time.Now().Add(-time.Minute)),
		"another student's": stuUnlockCookie(*other.PublicToken, exp),
		"forged signature":  {Name: unlockCookieName, Value: exp.UTC().Format(time.RFC3339) + ".deadbeef"},
	}
	for name, ck := range gated {
		var w *httptest.ResponseRecorder
		if ck == nil {
			w = get()
		} else {
			w = get(ck)
		}
		got := decodeJSON(t, w)
		if w.Code != http.StatusOK || got["gate"] != "whatsapp_last4" || got["name_masked"] != "Ani* L******" || got["remaining_quota_hours"] != nil {
			t.Errorf("%s: %d %v", name, w.Code, got)
		}
	}
	w := get(stuUnlockCookie(tok, exp))
	if p := stuPage(t, w); w.Code != http.StatusOK || p.Name != "Ani Lestari" || p.QRCode != *s.QRCode || p.RemainingQuotaHours != 10 {
		t.Fatalf("unlocked page: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "meeting_point") {
		t.Fatal("the public page carries the meeting point")
	}
}

func TestStuBuildPublicStudentPage(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	course := stuSeedCourse(t, db, "Komputer", models.QuotaUnitMeetings)
	mats := stuSeedCurriculum(t, db, course.ID, "Pengenalan", "Mengetik", "Spreadsheet", "Presentasi")
	db.Create(&models.MaterialFile{MaterialID: mats[1].ID, StoredName: "m2.pdf", OriginalName: "mengetik.pdf",
		MimeType: "application/pdf", SizeBytes: 42})
	foreign := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	foreignMat := stuSeedCurriculum(t, db, foreign.ID, "Pola")[0]

	s := stuPublicStudent(t, db, "Ani", ins.ID, 8)
	db.Model(&s).Update("course_id", course.ID)
	s.CourseID = &course.ID
	t1, t2 := time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour)
	first := stuSeedSession(t, db, s.ID, ins.ID, t1.Add(-time.Hour), &t1, 1)
	db.Model(&first).Updates(map[string]interface{}{"material_id": mats[0].ID, "meeting_number": 1})
	second := stuSeedSession(t, db, s.ID, ins.ID, t2.Add(-time.Hour), &t2, 1)
	db.Model(&second).Updates(map[string]interface{}{"material_id": foreignMat.ID, "meeting_number": 2, "material_note": "pola"})
	db.Create(&models.SessionFeedback{StudentSessionID: first.ID, StudentID: s.ID, Rating: 5, Comment: "mantap"})
	open := stuSeedSession(t, db, s.ID, ins.ID, time.Now(), nil, 0)
	db.Model(&open).Updates(map[string]interface{}{"source": "student", "meeting_number": 3})
	stuSeedPlan(t, db, s.ID, ins.ID, -1, "08:00", "09:00", "planned") // missed: not "next"
	next := stuSeedPlan(t, db, s.ID, ins.ID, 2, "10:00", "11:00", "planned")
	db.Model(&next).Updates(map[string]interface{}{"material_id": mats[2].ID, "material_note": "bawa laptop"})

	p := buildPublicStudentPage(stuReload(t, db, s.ID))
	if p.InstructorName != "Instruktur ins" || p.QuotaUnit != models.QuotaUnitMeetings || p.MeetingNumber != 3 || !p.IsActive {
		t.Fatalf("header: %+v", p)
	}
	if len(p.Sessions) != 2 || p.Sessions[0].ID != second.ID || p.Sessions[1].ID != first.ID {
		t.Fatalf("history (closed only, newest first): %+v", p.Sessions)
	}
	// Another course's material renders as nothing; the note still shows.
	if p.Sessions[0].Material != nil || p.Sessions[0].MaterialNote != "pola" || p.Sessions[0].Feedback != nil {
		t.Fatalf("second session: %+v", p.Sessions[0])
	}
	if m := p.Sessions[1].Material; m == nil || m.Title != "Pengenalan" || p.Sessions[1].Feedback == nil ||
		p.Sessions[1].Feedback.Rating != 5 || p.Sessions[1].CheckOutTime == "" {
		t.Fatalf("first session: %+v", p.Sessions[1])
	}
	if p.NextLesson == nil || p.NextLesson.ScheduledDate != stuDate(2) || p.NextLesson.Material == nil ||
		p.NextLesson.Material.Title != "Spreadsheet" || p.NextLesson.MaterialNote != "bawa laptop" {
		t.Fatalf("next lesson: %+v", p.NextLesson)
	}
	if len(p.UpcomingMaterials) != 1 || p.UpcomingMaterials[0].Title != "Presentasi" {
		t.Fatalf("read-ahead: %+v", p.UpcomingMaterials)
	}
	if p.ActiveSession == nil || p.ActiveSession.ID != open.ID || p.ActiveSession.Source != "student" || p.CanStartSession {
		t.Fatalf("active session: %+v can start %v", p.ActiveSession, p.CanStartSession)
	}

	// No full name, no course, a plan naming material outside any curriculum.
	bare := models.User{Username: "pak_eko", Role: "instructor"}
	db.Create(&bare)
	b := stuPublicStudent(t, db, "Budi", bare.ID, 4)
	plan := stuSeedPlan(t, db, b.ID, bare.ID, 1, "07:00", "08:00", "planned")
	db.Model(&plan).Update("material_id", mats[3].ID)
	q := buildPublicStudentPage(stuReload(t, db, b.ID))
	if q.InstructorName != "pak_eko" || q.QuotaUnit != models.QuotaUnitHours || q.MeetingNumber != 1 || !q.CanStartSession ||
		len(q.Sessions) != 0 || len(q.UpcomingMaterials) != 0 || q.ActiveSession != nil {
		t.Fatalf("bare page: %+v", q)
	}
	if q.NextLesson == nil || q.NextLesson.Material != nil {
		t.Fatalf("material outside the student's curriculum leaked: %+v", q.NextLesson)
	}
	if studentCurriculum(models.Student{}) != nil {
		t.Fatal("a student with no course has a curriculum")
	}
}

// ==================== PublicStudentUnlock ====================

func TestStuPublicStudentUnlock(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	short := stuPublicStudent(t, db, "Budi", ins.ID, 10)
	db.Model(&short).Update("whats_app", "12")
	tok := *s.PublicToken
	unlock := func(token, body string) *httptest.ResponseRecorder {
		return stuPublic(t, PublicStudentUnlock, http.MethodPost, "/students/:token/unlock", "/students/"+token+"/unlock", body)
	}
	if w := unlock(tok, `{"last4":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := unlock("nope", `{"last4":"1234"}`); w.Code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", w.Code)
	}
	if w := unlock(tok, `{"last4":"0000"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong digits: %d", w.Code)
	}
	if w := unlock(*short.PublicToken, `{"last4":"12"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("a number shorter than four digits: %d", w.Code)
	}
	w := unlock(tok, `{"last4":" `+s.WhatsApp[len(s.WhatsApp)-4:]+` "}`)
	if w.Code != http.StatusOK || stuPage(t, w).Name != "Ani" {
		t.Fatalf("unlock: %d %s", w.Code, w.Body.String())
	}
	var ck *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == unlockCookieName {
			ck = c
		}
	}
	if ck == nil || ck.Path != "/api/public/students/"+tok || !ck.HttpOnly || ck.Secure || ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("gate cookie: %+v", ck)
	}
	if !strings.Contains(stuPublic(t, PublicStudentPage, http.MethodGet, "/students/:token", "/students/"+tok, "", ck).Body.String(), `"qr_code"`) {
		t.Fatal("the issued cookie does not unlock the page")
	}
	// Five guesses an hour per token, counted before any lookup.
	for i := 0; i < maxUnlockPerHour-3; i++ { // three attempts on this token so far
		unlock(tok, `{"last4":"0000"}`)
	}
	if w := unlock(tok, `{"last4":"0000"}`); w.Code != http.StatusTooManyRequests {
		t.Fatalf("sixth attempt: %d", w.Code)
	}
}

// ==================== PublicStudentLogin ====================

func TestStuPublicStudentLogin(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	solo := stuPublicStudent(t, db, "Ani Lestari", ins.ID, 10)
	db.Model(&solo).Update("whats_app", "081211112222") // seeded in local form
	kid1 := stuPublicStudent(t, db, "Budi", ins.ID, 10)
	kid2 := stuPublicStudent(t, db, "Citra", ins.ID, 10)
	db.Model(&models.Student{}).Where("id IN ?", []uint{kid1.ID, kid2.ID}).Update("whats_app", "6281933334444")
	noLink := seedStudent(t, db, "Dodi", ins.ID, 10)
	db.Model(&noLink).Update("whats_app", "6281955556666")
	login := func(body string) *httptest.ResponseRecorder {
		return stuPublic(t, PublicStudentLogin, http.MethodPost, "/login", "/login", body)
	}

	w := login(`{"whatsapp":"+62 812-1111-2222"}`)
	if w.Code != http.StatusOK || decodeJSON(t, w)["token"] != *solo.PublicToken {
		t.Fatalf("single match: %d %s", w.Code, w.Body.String())
	}
	if cks := w.Result().Cookies(); len(cks) != 1 || cks[0].Path != "/api/public/students/"+*solo.PublicToken {
		t.Fatalf("single match cookie: %+v", cks)
	}
	// A parent's number shared by two children: a chooser, and no cookie.
	w = login(`{"whatsapp":"081933334444"}`)
	choices, _ := decodeJSON(t, w)["students"].([]interface{})
	if w.Code != http.StatusOK || len(choices) != 2 || len(w.Result().Cookies()) != 0 {
		t.Fatalf("shared number: %d %s", w.Code, w.Body.String())
	}
	if c := choices[0].(map[string]interface{}); c["name_masked"] == "Budi" || c["token"] == "" {
		t.Fatalf("chooser entry: %v", c)
	}
	for name, body := range map[string]string{
		"no page token yet": `{"whatsapp":"6281955556666"}`,
		"unknown number":    `{"whatsapp":"6289999999999"}`,
		"too few digits":    `{"whatsapp":"0812"}`,
	} {
		if w := login(body); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if w := login(`{"whatsapp":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	stuFailWhen(t, db, "query", stuOnTable("students"))
	if w := login(`{"whatsapp":"081211112222"}`); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("failed lookup: %d", w.Code)
	}
}

// Only failures spend the per-IP budget; once it is spent the IP waits.
func TestStuPublicStudentLoginIsThrottledPerIP(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	loginLimiter = newAttemptLimiter(loginWindow, 2)
	login := func(phone string) int {
		return stuPublic(t, PublicStudentLogin, http.MethodPost, "/login", "/login", `{"whatsapp":"`+phone+`"}`).Code
	}
	for i := 0; i < 3; i++ {
		if code := login(s.WhatsApp); code != http.StatusOK {
			t.Fatalf("successful login %d: %d", i, code)
		}
	}
	login("6289999999999")
	login("6289999999998")
	if code := login(s.WhatsApp); code != http.StatusTooManyRequests {
		t.Fatalf("after two failures: %d", code)
	}
}

// ==================== PublicStudentQR ====================

func TestStuPublicStudentQR(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	noCode := seedStudent(t, db, "Budi", ins.ID, 10)
	tok := "tok-without-qr"
	db.Model(&noCode).Update("public_token", tok)
	huge := stuPublicStudent(t, db, "Citra", ins.ID, 10)
	db.Model(&huge).Update("qr_code", strings.Repeat("q", 3000)) // byte mode holds at most 2331 at level M
	qr := func(token string) *httptest.ResponseRecorder {
		return stuPublic(t, PublicStudentQR, http.MethodGet, "/students/:token/qr.png", "/students/"+token+"/qr.png", "")
	}
	if w := qr("nope"); w.Code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", w.Code)
	}
	if w := qr(tok); w.Code != http.StatusNotFound {
		t.Fatalf("student without a code: %d", w.Code)
	}
	w := qr(*s.PublicToken)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" ||
		w.Header().Get("Cache-Control") != "public, max-age=86400" || !bytes.HasPrefix(w.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("QR image: %d %v", w.Code, w.Header())
	}
	if w := qr(*huge.PublicToken); w.Code != http.StatusInternalServerError {
		t.Fatalf("unencodable code: %d", w.Code)
	}
}

// ==================== attempt limiter sweep ====================

func TestStuAttemptLimiterSweepsExpiredEntries(t *testing.T) {
	l := newAttemptLimiter(time.Minute, 3)
	old := time.Now().Add(-time.Hour)
	for i := 0; i <= 10000; i++ {
		l.entries[fmt.Sprintf("ip-%d", i)] = attemptRecord{count: 3, window: old}
	}
	if l.exceeded("fresh") {
		t.Fatal("a first attempt was over the cap")
	}
	if len(l.entries) != 1 {
		t.Fatalf("expired entries were not swept: %d left", len(l.entries))
	}
}

// ==================== PublicStudentStartSession ====================

func stuStartOwn(t *testing.T, s models.Student, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return stuPublic(t, PublicStudentStartSession, http.MethodPost, "/students/:token/sessions",
		"/students/"+*s.PublicToken+"/sessions", "", cookies...)
}

func TestStuPublicStudentStartSession(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	today := stuSeedPlan(t, db, s.ID, ins.ID, 0, "08:00", "09:00", "planned")
	db.Model(&today).Update("material_note", "parkir mundur")
	stuEnableNotify(t, db, NotifySessionStarted)

	if w := stuPublic(t, PublicStudentStartSession, http.MethodPost, "/students/:token/sessions", "/students/nope/sessions", ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", w.Code)
	}
	if w := stuStartOwn(t, s); w.Code != http.StatusUnauthorized {
		t.Fatalf("locked page: %d", w.Code)
	}
	w := stuStartOwn(t, s, stuValidCookie(s))
	if w.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	if p := stuPage(t, w); p.ActiveSession == nil || p.ActiveSession.Source != "student" || p.CanStartSession {
		t.Fatalf("page after starting: %+v", p)
	}
	var got models.StudentSession
	db.Where("student_id = ?", s.ID).First(&got)
	if got.Source != "student" || got.InstructorID != ins.ID || got.AssignedInstructorID == nil || *got.AssignedInstructorID != ins.ID ||
		got.MeetingNumber != 1 || got.MaterialNote != "parkir mundur" || got.CheckOutTime != nil {
		t.Fatalf("student-opened session: %+v", got)
	}
	// No quota moves when a student opens a session.
	if st := stuReload(t, db, s.ID); st.RemainingQuotaHours != 10 {
		t.Fatalf("opening took quota: %v", st.RemainingQuotaHours)
	}
	if p := stuPlan(t, db, today.ID); p.Status != "completed" {
		t.Fatalf("today's lesson: %s", p.Status)
	}
	if msgs := stuMessages(t, db, NotifySessionStarted); len(msgs) != 1 {
		t.Fatalf("session-started message: %+v", msgs)
	}
	// One open session per student.
	if w := stuStartOwn(t, s, stuValidCookie(s)); w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "sedang berlangsung") {
		t.Fatalf("second start: %d %s", w.Code, w.Body.String())
	}

	archived := stuPublicStudent(t, db, "Budi", ins.ID, 10)
	db.Model(&archived).Update("is_active", false)
	if w := stuStartOwn(t, archived, stuValidCookie(archived)); w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "tidak aktif") {
		t.Fatalf("archived: %d %s", w.Code, w.Body.String())
	}
	empty := stuPublicStudent(t, db, "Citra", ins.ID, 10)
	db.Model(&empty).Update("remaining_quota_hours", 0)
	if w := stuStartOwn(t, empty, stuValidCookie(empty)); w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "Kuota Anda sudah habis") {
		t.Fatalf("no quota: %d %s", w.Code, w.Body.String())
	}
}

func TestStuPublicStudentStartSessionInsertFailures(t *testing.T) {
	stuPublicEnv(t)
	t.Run("instructor busy with someone else", func(t *testing.T) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
		stuDuplicateOpenSession(t, db)
		w := stuStartOwn(t, s, stuValidCookie(s))
		if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "sedang mengajar murid lain") {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("other insert failure", func(t *testing.T) {
		db := newTestDB(t)
		ins := seedInstructor(t, db, "ins")
		s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
		stuFailWhen(t, db, "create", stuOnTable("student_sessions"))
		if w := stuStartOwn(t, s, stuValidCookie(s)); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
}

// ==================== PublicStudentSubmitFeedback ====================

func TestStuPublicStudentSubmitFeedback(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	db.Model(&ins).Update("whats_app", "6281700001111")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	other := stuPublicStudent(t, db, "Budi", ins.ID, 10)
	out := time.Now().Add(-time.Hour)
	done := stuSeedSession(t, db, s.ID, ins.ID, out.Add(-time.Hour), &out, 1)
	open := stuSeedSession(t, db, s.ID, ins.ID, time.Now(), nil, 0)
	theirs := stuSeedSession(t, db, other.ID, ins.ID, out.Add(-time.Hour), &out, 1)
	stuEnableNotify(t, db, NotifyFeedbackReceived)
	rate := func(sessionID uint, body string) *httptest.ResponseRecorder {
		return stuPublic(t, PublicStudentSubmitFeedback, http.MethodPost, "/students/:token/sessions/:id/feedback",
			fmt.Sprintf("/students/%s/sessions/%d/feedback", *s.PublicToken, sessionID), body, stuValidCookie(s))
	}
	cases := []struct {
		name    string
		session uint
		body    string
		code    int
	}{
		{"broken JSON", done.ID, `{"rating":"x"}`, http.StatusBadRequest},
		{"out of range", done.ID, `{"rating":6}`, http.StatusBadRequest},
		{"another student's session", theirs.ID, `{"rating":4}`, http.StatusNotFound},
		{"still open", open.ID, `{"rating":4}`, http.StatusBadRequest},
		{"comment too long", done.ID, `{"rating":4,"comment":"` + strings.Repeat("é", MaxFeedbackCommentRunes+1) + `"}`, http.StatusBadRequest},
		{"body too large", done.ID, `{"rating":4,"comment":"` + strings.Repeat("a", feedbackBodyLimit) + `"}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		if w := rate(tc.session, tc.body); w.Code != tc.code {
			t.Errorf("%s: %d %s", tc.name, w.Code, w.Body.String())
		}
	}
	if w := stuPublic(t, PublicStudentSubmitFeedback, http.MethodPost, "/students/:token/sessions/:id/feedback",
		fmt.Sprintf("/students/%s/sessions/%d/feedback", *s.PublicToken, done.ID), `{"rating":5}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("locked page: %d", w.Code)
	}

	w := rate(done.ID, `{"rating":5}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("rate: %d %s", w.Code, w.Body.String())
	}
	if p := stuPage(t, w); len(p.Sessions) != 1 || p.Sessions[0].Feedback == nil || p.Sessions[0].Feedback.Rating != 5 {
		t.Fatalf("page after rating: %+v", p.Sessions)
	}
	msgs := stuMessages(t, db, NotifyFeedbackReceived)
	if len(msgs) != 1 || msgs[0].ChatID != "6281700001111@c.us" || !strings.Contains(msgs[0].Content, "(tanpa komentar)") {
		t.Fatalf("instructor notification: %+v", msgs)
	}
	// Submit-once: a second rating is refused, not an overwrite.
	if w := rate(done.ID, `{"rating":1,"comment":"ganti"}`); w.Code != http.StatusConflict {
		t.Fatalf("second rating: %d %s", w.Code, w.Body.String())
	}
	var fb []models.SessionFeedback
	db.Where("student_session_id = ?", done.ID).Find(&fb)
	if len(fb) != 1 || fb[0].Rating != 5 {
		t.Fatalf("stored ratings: %+v", fb)
	}

	out2 := time.Now()
	later := stuSeedSession(t, db, s.ID, ins.ID, out2.Add(-time.Hour), &out2, 1)
	stuFailWhen(t, db, "create", stuOnTable("session_feedback"))
	if w := rate(later.ID, `{"rating":4}`); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed save: %d", w.Code)
	}
}

// ==================== PublicStudentMaterialFile ====================

func TestStuPublicStudentMaterialFile(t *testing.T) {
	stuPublicEnv(t)
	dir := t.TempDir()
	t.Setenv("UPLOAD_DIR", dir)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	course := stuSeedCourse(t, db, "Komputer", models.QuotaUnitMeetings)
	otherCourse := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	mats := stuSeedCurriculum(t, db, course.ID, "Pengenalan", "Lama")
	db.Model(&mats[1]).Update("is_active", false)
	foreign := stuSeedCurriculum(t, db, otherCourse.ID, "Pola")[0]
	gone := stuSeedCurriculum(t, db, course.ID, "Dihapus")[0]
	db.Delete(&gone)
	file := func(materialID uint, stored string) models.MaterialFile {
		f := models.MaterialFile{MaterialID: materialID, StoredName: stored, OriginalName: "Bab \"1\".pdf", MimeType: "application/pdf", SizeBytes: 9}
		db.Create(&f)
		return f
	}
	ok := file(mats[0].ID, "ok.pdf")
	if err := os.WriteFile(filepath.Join(dir, "ok.pdf"), []byte("%PDF-body"), 0o644); err != nil {
		t.Fatal(err)
	}
	inactive := file(mats[1].ID, "inactive.pdf")
	foreignFile := file(foreign.ID, "foreign.pdf")
	orphan := file(gone.ID, "orphan.pdf")

	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&s).Update("course_id", course.ID)
	noCourse := stuPublicStudent(t, db, "Budi", ins.ID, 10)
	fetch := func(st models.Student, id string) *httptest.ResponseRecorder {
		return stuPublic(t, PublicStudentMaterialFile, http.MethodGet, "/students/:token/files/:id",
			"/students/"+*st.PublicToken+"/files/"+id, "", stuValidCookie(st))
	}
	if w := fetch(noCourse, fmt.Sprint(ok.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("student with no course: %d", w.Code)
	}
	if w := stuPublic(t, PublicStudentMaterialFile, http.MethodGet, "/students/:token/files/:id",
		"/students/"+*s.PublicToken+"/files/1", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("locked page: %d", w.Code)
	}
	for name, id := range map[string]string{
		"injection-shaped id":      "1 OR 1=1",
		"unknown file":             "999",
		"another course's file":    fmt.Sprint(foreignFile.ID),
		"inactive material's file": fmt.Sprint(inactive.ID),
		"deleted material's file":  fmt.Sprint(orphan.ID),
	} {
		if w := fetch(s, strings.ReplaceAll(id, " ", "%20")); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	w := fetch(s, fmt.Sprint(ok.ID))
	if w.Code != http.StatusOK || w.Body.String() != "%PDF-body" || w.Header().Get("Content-Type") != "application/pdf" ||
		w.Header().Get("Content-Disposition") != `inline; filename="Bab 1.pdf"` || w.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("file: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
}

// ==================== ListSessionFeedback ====================

func TestStuListSessionFeedback(t *testing.T) {
	db := newTestDB(t)
	a := seedInstructor(t, db, "insa")
	b := seedInstructor(t, db, "insb")
	s := seedStudent(t, db, "Ani", a.ID, 10)
	out := time.Now()
	sa := stuSeedSession(t, db, s.ID, a.ID, out.Add(-time.Hour), &out, 1)
	sb := stuSeedSession(t, db, s.ID, b.ID, out.Add(-2*time.Hour), &out, 1)
	db.Create(&models.SessionFeedback{StudentSessionID: sa.ID, StudentID: s.ID, Rating: 5, Comment: "bagus"})
	db.Create(&models.SessionFeedback{StudentSessionID: sb.ID, StudentID: s.ID, Rating: 2})
	list := func(as asUser) map[string]interface{} {
		w := callHandler(t, ListSessionFeedback, http.MethodGet, "/feedback", "/feedback", "", as)
		if w.Code != http.StatusOK {
			t.Fatalf("list as %v: %d %s", as, w.Code, w.Body.String())
		}
		return decodeJSON(t, w)
	}
	if all := list(stuManager); all["count"] != 2.0 || all["average"] != 3.5 {
		t.Fatalf("manager view: %v", all)
	}
	own := list(stuAs(a.ID))
	rows := own["data"].([]interface{})
	if own["count"] != 1.0 || own["average"] != 5.0 {
		t.Fatalf("instructor view: %v", own)
	}
	if r := rows[0].(map[string]interface{}); r["student_name"] != "Ani" || r["comment"] != "bagus" || r["instructor_id"] != float64(a.ID) {
		t.Fatalf("row: %v", r)
	}
	if none := list(stuAs(9999)); none["count"] != 0.0 || none["average"] != 0.0 {
		t.Fatalf("instructor with no ratings: %v", none)
	}
	if err := db.Migrator().DropTable(&models.SessionFeedback{}); err != nil {
		t.Fatal(err)
	}
	if w := callHandler(t, ListSessionFeedback, http.MethodGet, "/feedback", "/feedback", "", stuManager); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed read: %d", w.Code)
	}
}
