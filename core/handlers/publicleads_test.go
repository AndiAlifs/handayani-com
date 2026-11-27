package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupLeadDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.StudentCrm{}, &models.Course{}, &models.NotificationSchedule{},
		&models.WhatsAppMessageLog{}, &models.WhatsAppOptOut{}, &models.WhatsAppSendPolicy{},
		&models.WhatsAppSession{}); err != nil {
		t.Fatal(err)
	}
	// One connection: each new connection to ":memory:" is a new, empty
	// database, and the parallel tests below would otherwise open several.
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	database.DB = db
	// The limiter is process-global; a previous test's sign-ups must not
	// count against this one.
	leadSignupLimiter = newAttemptLimiter(time.Hour, maxLeadSignupsPerHour)
	db.Create(&models.Course{ID: 7, Category: "Mengemudi", Specifics: "Manual 10 Pertemuan"})
	return db
}

// connectWhatsApp stands in a WAHA client and a WORKING session, the state
// in which the form may promise the greeting. The queue is not drained, so
// the fake is never actually called.
func connectWhatsApp(t *testing.T, db *gorm.DB) {
	t.Helper()
	fakeWAHA(t, okSend)
	t.Cleanup(func() { SetWAClient(nil) })
	db.Create(&models.WhatsAppSession{SessionName: "default", Status: "WORKING"})
}

func enableLeadWelcome(t *testing.T, db *gorm.DB) {
	t.Helper()
	k := kindByType[NotifyLeadWelcome]
	if err := db.Create(&models.NotificationSchedule{
		NotificationType: NotifyLeadWelcome, Enabled: true, TemplateText: k.Default,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

type leadResponse struct {
	OK            bool   `json:"ok"`
	MessageQueued bool   `json:"messageQueued"`
	Error         string `json:"error"`
}

func postLead(t *testing.T, body string) (int, leadResponse) {
	t.Helper()
	r := gin.New()
	r.POST("/api/public/leads", PublicCreateLead)
	req := httptest.NewRequest(http.MethodPost, "/api/public/leads", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "10.1.2.3:4444"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out leadResponse
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestValidateLeadInput(t *testing.T) {
	cases := []struct {
		name, phone       string
		wantName, wantNum string
		wantErr           bool
	}{
		{"  Budi   Santoso ", "0812-3456-7890", "Budi Santoso", "6281234567890", false},
		{"Siti Nur'aini", "+62 812 3456 7890", "Siti Nur'aini", "6281234567890", false},
		{"Budi", "+62 0812 3456 7890", "Budi", "6281234567890", false}, // country code plus trunk zero
		{"Andi", "812345678", "Andi", "62812345678", false},
		{"", "081234567890", "", "", true},
		{"A", "081234567890", "", "", true},
		{"Budi 123", "081234567890", "", "", true},
		{"promo http://spam.example", "081234567890", "", "", true},
		{strings.Repeat("a", leadNameMax+1), "081234567890", "", "", true},
		{"Budi", "", "", "", true},
		{"Budi", "0401 312 345", "", "", true},     // landline, not WhatsApp-able mobile
		{"Budi", "0812345", "", "", true},          // too short
		{"Budi", "0812345678901234", "", "", true}, // too long
	}
	for _, c := range cases {
		gotName, gotNum, msg := validateLeadInput(c.name, c.phone)
		if (msg != "") != c.wantErr {
			t.Errorf("validateLeadInput(%q, %q): error %q, want error=%v", c.name, c.phone, msg, c.wantErr)
			continue
		}
		if !c.wantErr && (gotName != c.wantName || gotNum != c.wantNum) {
			t.Errorf("validateLeadInput(%q, %q) = %q, %q; want %q, %q",
				c.name, c.phone, gotName, gotNum, c.wantName, c.wantNum)
		}
	}
}

// With the greeting off (the shipped state) a sign-up still lands in CRM,
// marked as from the website, and nothing is queued.
func TestPublicCreateLeadSavesWebsiteLead(t *testing.T) {
	db := setupLeadDB(t)
	code, out := postLead(t, `{"name":"Budi Santoso","whatsapp":"0812-3456-7890","courseId":7}`)
	if code != http.StatusCreated || !out.OK {
		t.Fatalf("got %d %+v, want 201 ok", code, out)
	}
	if out.MessageQueued {
		t.Error("messageQueued true while lead_welcome is disabled")
	}
	var lead models.StudentCrm
	if err := db.First(&lead).Error; err != nil {
		t.Fatal(err)
	}
	if lead.Phone != "6281234567890" || lead.Status != "lead" || lead.Source != models.LeadSourceWebsite {
		t.Errorf("lead = %+v; want normalised phone, status lead, source website", lead)
	}
	if lead.CourseID != 7 || lead.CourseName != "Mengemudi — Manual 10 Pertemuan" {
		t.Errorf("course = %d %q; want 7 and the catalogue's label", lead.CourseID, lead.CourseName)
	}
	if !strings.Contains(lead.Notes, "formulir website") {
		t.Errorf("notes %q do not say where the lead came from", lead.Notes)
	}
	var n int64
	db.Model(&models.WhatsAppMessageLog{}).Count(&n)
	if n != 0 {
		t.Errorf("%d message(s) queued with the greeting disabled", n)
	}
}

func TestPublicCreateLeadGreetsWhenEnabled(t *testing.T) {
	db := setupLeadDB(t)
	enableLeadWelcome(t, db)
	connectWhatsApp(t, db)
	code, out := postLead(t, `{"name":"Budi Santoso","whatsapp":"081234567890","courseId":7}`)
	if code != http.StatusCreated || !out.MessageQueued {
		t.Fatalf("got %d %+v, want 201 with messageQueued", code, out)
	}
	var lead models.StudentCrm
	db.First(&lead)
	var msg models.WhatsAppMessageLog
	if err := db.First(&msg).Error; err != nil {
		t.Fatal("no message queued: ", err)
	}
	if msg.Context != NotifyLeadWelcome || msg.ChatID != "6281234567890@c.us" {
		t.Errorf("message context %q chat %q; want lead_welcome to 6281234567890@c.us", msg.Context, msg.ChatID)
	}
	if msg.ContextRefID == nil || *msg.ContextRefID != lead.ID {
		t.Errorf("message refers to %v, want lead %d", msg.ContextRefID, lead.ID)
	}
	if !strings.Contains(msg.Content, "Halo Budi Santoso") || !strings.Contains(msg.Content, "Mengemudi — Manual 10 Pertemuan") {
		t.Errorf("greeting not filled in:\n%s", msg.Content)
	}
	if strings.Contains(msg.Content, "{") {
		t.Errorf("greeting has an unfilled placeholder:\n%s", msg.Content)
	}
}

// With WhatsApp logged out the greeting still waits in the queue, but the
// form must not promise it.
func TestPublicCreateLeadDoesNotPromiseWhenWhatsAppIsDown(t *testing.T) {
	db := setupLeadDB(t)
	enableLeadWelcome(t, db)
	fakeWAHA(t, okSend)
	t.Cleanup(func() { SetWAClient(nil) })
	db.Create(&models.WhatsAppSession{SessionName: "default", Status: "SCAN_QR_CODE"})

	code, out := postLead(t, `{"name":"Budi","whatsapp":"081234567890"}`)
	if code != http.StatusCreated || out.MessageQueued {
		t.Fatalf("got %d %+v, want 201 with messageQueued false", code, out)
	}
	var n int64
	db.Model(&models.WhatsAppMessageLog{}).Where("context = ?", NotifyLeadWelcome).Count(&n)
	if n != 1 {
		t.Errorf("%d greeting(s) queued; want it waiting in the queue for when WhatsApp is back", n)
	}
}

// A WORKING row left by a previously configured session must not count: only
// the session the gateway is using now says whether the greeting will go out.
func TestPublicCreateLeadIgnoresStaleSessionRow(t *testing.T) {
	db := setupLeadDB(t)
	enableLeadWelcome(t, db)
	fakeWAHA(t, okSend) // configured session "default"
	t.Cleanup(func() { SetWAClient(nil) })
	db.Create(&models.WhatsAppSession{SessionName: "old-session", Status: "WORKING"})
	db.Create(&models.WhatsAppSession{SessionName: "default", Status: "SCAN_QR_CODE"})

	if code, out := postLead(t, `{"name":"Budi","whatsapp":"081234567890"}`); code != http.StatusCreated || out.MessageQueued {
		t.Fatalf("got %d %+v; a stale session's WORKING must not promise the greeting", code, out)
	}
}

// "Not sure yet" must not leave "Kursus yang Anda minati: " hanging.
func TestPublicCreateLeadWithoutCourse(t *testing.T) {
	db := setupLeadDB(t)
	enableLeadWelcome(t, db)
	if code, out := postLead(t, `{"name":"Budi","whatsapp":"081234567890","courseId":0}`); code != http.StatusCreated {
		t.Fatalf("got %d %+v", code, out)
	}
	var msg models.WhatsAppMessageLog
	db.First(&msg)
	if !strings.Contains(msg.Content, leadNoCourseText) {
		t.Errorf("no-course greeting missing the stand-in text:\n%s", msg.Content)
	}
}

// Signing up again adds to the open card and does not greet a second time.
func TestPublicCreateLeadRepeatAddsToOpenLead(t *testing.T) {
	db := setupLeadDB(t)
	enableLeadWelcome(t, db)
	// Staff's card from an earlier sign-up, stored in the local form.
	db.Select("name", "phone", "course_id", "course_name", "status", "progress_score", "notes", "source").
		Create(&models.StudentCrm{Name: "Budi", Phone: "081234567890", Status: "lead",
			Notes: "Sudah ditelepon, minta jadwal sore.", Source: models.LeadSourceWebsite})

	code, out := postLead(t, `{"name":"Someone Else","whatsapp":"+6281234567890","courseId":7}`)
	if code != http.StatusCreated || out.MessageQueued {
		t.Fatalf("got %d %+v, want 201 without a second greeting", code, out)
	}
	var leads []models.StudentCrm
	db.Find(&leads)
	if len(leads) != 1 {
		t.Fatalf("%d leads, want the one existing card", len(leads))
	}
	l := leads[0]
	if l.Name != "Budi" {
		t.Errorf("name overwritten to %q; staff's data must be kept", l.Name)
	}
	if !strings.HasPrefix(l.Notes, "Sudah ditelepon") || !strings.Contains(l.Notes, "Mendaftar lagi") {
		t.Errorf("notes = %q; want staff's note kept and the repeat appended", l.Notes)
	}
	if l.CourseID != 7 {
		t.Errorf("course %d; an empty course should be filled from the sign-up", l.CourseID)
	}
	var n int64
	db.Model(&models.WhatsAppMessageLog{}).Count(&n)
	if n != 0 {
		t.Errorf("%d greeting(s) sent on a repeat sign-up", n)
	}
}

// Staff's course choice survives a repeat sign-up naming a different one.
func TestPublicCreateLeadRepeatKeepsStaffCourse(t *testing.T) {
	db := setupLeadDB(t)
	db.Create(&models.Course{ID: 8, Category: "Komputer", Specifics: "Office"})
	db.Select("name", "phone", "course_id", "course_name", "status", "progress_score", "notes", "source").
		Create(&models.StudentCrm{Name: "Budi", Phone: "6281234567890", CourseID: 8,
			CourseName: "Komputer — Office", Status: "lead", Source: models.LeadSourceManual})

	if code, _ := postLead(t, `{"name":"Budi","whatsapp":"081234567890","courseId":7}`); code != http.StatusCreated {
		t.Fatalf("got %d", code)
	}
	var l models.StudentCrm
	db.First(&l)
	if l.CourseID != 8 || l.CourseName != "Komputer — Office" {
		t.Errorf("course = %d %q; staff's course must not be overwritten", l.CourseID, l.CourseName)
	}
	if !strings.Contains(l.Notes, "Mengemudi — Manual 10 Pertemuan") {
		t.Errorf("notes %q should record the course the prospect asked for", l.Notes)
	}
}

// A number that left an active/completed card behind is a new enquiry.
func TestPublicCreateLeadIgnoresClosedCards(t *testing.T) {
	db := setupLeadDB(t)
	db.Select("name", "phone", "course_id", "course_name", "status", "progress_score", "notes", "source").
		Create(&models.StudentCrm{Name: "Budi", Phone: "6281234567890", Status: "completed", Source: models.LeadSourceManual})
	if code, _ := postLead(t, `{"name":"Budi","whatsapp":"081234567890"}`); code != http.StatusCreated {
		t.Fatalf("got %d", code)
	}
	var n int64
	db.Model(&models.StudentCrm{}).Where("status = ?", "lead").Count(&n)
	if n != 1 {
		t.Errorf("%d open leads, want a new one beside the completed card", n)
	}
}

func TestPublicCreateLeadHoneypot(t *testing.T) {
	db := setupLeadDB(t)
	code, out := postLead(t, `{"name":"Budi","whatsapp":"081234567890","website":"http://spam"}`)
	if code != http.StatusCreated || !out.OK {
		t.Fatalf("got %d %+v; a bot must see the same success", code, out)
	}
	var n int64
	db.Model(&models.StudentCrm{}).Count(&n)
	if n != 0 {
		t.Errorf("honeypot submission saved %d lead(s)", n)
	}
}

func TestPublicCreateLeadRejects(t *testing.T) {
	db := setupLeadDB(t)
	for _, body := range []string{
		`{"name":"Budi","whatsapp":"081234567890","courseId":999}`, // unknown course
		`{"name":"Budi","whatsapp":"081234567890","courseId":-1}`,
		`{"name":"","whatsapp":"081234567890"}`,
		`{"name":"Budi","whatsapp":"12"}`,
		`not json`,
	} {
		if code, out := postLead(t, body); code != http.StatusBadRequest || out.Error == "" {
			t.Errorf("%s: got %d %+v, want 400 with a message", body, code, out)
		}
	}
	var n int64
	db.Model(&models.StudentCrm{}).Count(&n)
	if n != 0 {
		t.Errorf("rejected submissions saved %d lead(s)", n)
	}
}

// Successes spend the per-IP budget; rejections do not.
func TestPublicCreateLeadRateLimit(t *testing.T) {
	setupLeadDB(t)
	for i := 0; i < 3; i++ {
		postLead(t, `{"name":"","whatsapp":"x"}`) // typos must not lock anyone out
	}
	for i := 0; i < maxLeadSignupsPerHour; i++ {
		// Distinct numbers, so each is a new lead.
		body := `{"name":"Budi","whatsapp":"08123456780` + string(rune('0'+i)) + `"}`
		if code, out := postLead(t, body); code != http.StatusCreated {
			t.Fatalf("sign-up %d: got %d %+v", i+1, code, out)
		}
	}
	if code, _ := postLead(t, `{"name":"Budi","whatsapp":"081299999999"}`); code != http.StatusTooManyRequests {
		t.Errorf("sign-up over the budget: got %d, want 429", code)
	}
}

// Someone who replied STOP is not greeted, and the form is not told it was.
func TestPublicCreateLeadHonoursOptOut(t *testing.T) {
	db := setupLeadDB(t)
	enableLeadWelcome(t, db)
	db.Create(&models.WhatsAppOptOut{PhoneNumber: "6281234567890", Source: "keyword"})
	code, out := postLead(t, `{"name":"Budi","whatsapp":"081234567890"}`)
	if code != http.StatusCreated || out.MessageQueued {
		t.Fatalf("got %d %+v, want 201 with messageQueued false", code, out)
	}
	var msg models.WhatsAppMessageLog
	if err := db.First(&msg).Error; err != nil || msg.Status != statusBlocked {
		t.Errorf("want one blocked log row, got %+v (%v)", msg, err)
	}
}

// postLeadsAtOnce fires bodies concurrently and returns the status codes.
func postLeadsAtOnce(t *testing.T, bodies []string) []int {
	t.Helper()
	codes := make([]int, len(bodies))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, body := range bodies {
		wg.Add(1)
		go func(i int, body string) {
			defer wg.Done()
			<-start
			codes[i], _ = postLead(t, body)
		}(i, body)
	}
	close(start)
	wg.Wait()
	return codes
}

// The same number sent many times at once is still one card and one
// greeting: the lookup and the write happen as one step.
func TestPublicCreateLeadParallelSameNumberGreetsOnce(t *testing.T) {
	db := setupLeadDB(t)
	enableLeadWelcome(t, db)
	bodies := make([]string, 8)
	for i := range bodies {
		bodies[i] = `{"name":"Budi","whatsapp":"081234567890"}`
	}
	for i, code := range postLeadsAtOnce(t, bodies) {
		if code != http.StatusCreated {
			t.Errorf("request %d: got %d, want 201", i, code)
		}
	}
	var leads, greetings int64
	db.Model(&models.StudentCrm{}).Count(&leads)
	db.Model(&models.WhatsAppMessageLog{}).Where("context = ?", NotifyLeadWelcome).Count(&greetings)
	if leads != 1 || greetings != 1 {
		t.Errorf("got %d lead(s) and %d greeting(s), want 1 and 1", leads, greetings)
	}
	var lead models.StudentCrm
	db.First(&lead)
	if n := strings.Count(lead.Notes, "Mendaftar lagi"); n != len(bodies)-1 {
		t.Errorf("notes record %d repeat sign-ups, want %d:\n%s", n, len(bodies)-1, lead.Notes)
	}
}

// Requests sent together cannot spend more than the IP's budget between
// them: the budget is checked and spent in the same step as the write.
func TestPublicCreateLeadParallelRespectsBudget(t *testing.T) {
	db := setupLeadDB(t)
	bodies := make([]string, maxLeadSignupsPerHour+6)
	for i := range bodies {
		bodies[i] = fmt.Sprintf(`{"name":"Budi","whatsapp":"0812345678%02d"}`, i)
	}
	created := 0
	for _, code := range postLeadsAtOnce(t, bodies) {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusTooManyRequests:
		default:
			t.Errorf("unexpected status %d", code)
		}
	}
	var leads int64
	db.Model(&models.StudentCrm{}).Count(&leads)
	if created != maxLeadSignupsPerHour || leads != int64(maxLeadSignupsPerHour) {
		t.Errorf("%d accepted and %d saved, want %d of each", created, leads, maxLeadSignupsPerHour)
	}
}

// A lookup that fails is not "no open lead": it must not create a card (and
// greet) that may duplicate one already there.
func TestSaveLeadSignupLookupErrorWritesNothing(t *testing.T) {
	db := setupLeadDB(t)
	if err := db.Migrator().RenameColumn(&models.StudentCrm{}, "status", "state"); err != nil {
		t.Skip("cannot break the lookup on this sqlite build: ", err)
	}
	_, created, status := saveLeadSignup("10.9.9.9", "Budi", "6281234567890", 0, "", time.Now())
	if status != http.StatusInternalServerError || created {
		t.Errorf("got status %d created %v, want 500 and nothing created", status, created)
	}
	var leads int64
	db.Table("students_crm").Count(&leads)
	if leads != 0 {
		t.Errorf("a failed lookup wrote %d lead(s)", leads)
	}
}
