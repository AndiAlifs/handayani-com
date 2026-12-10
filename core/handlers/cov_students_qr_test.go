package handlers

// Student page link issuance in studentqr.go: the URL, token generation,
// the WhatsApp link and welcome, and the admin link/resend/rotate endpoints.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"handayani-core/models"

	"gorm.io/gorm"
)

func TestStuStudentPageURLAndTokens(t *testing.T) {
	t.Setenv("PUBLIC_BASE_URL", "https://kursus.example/")
	if got := StudentPageURL("abc"); got != "https://kursus.example/s/abc" {
		t.Fatalf("page URL = %q", got)
	}

	tok, code := "keep-token", "KEEPCODE"
	s := models.Student{PublicToken: &tok, QRCode: &code}
	if err := AssignStudentTokens(&s); err != nil || *s.PublicToken != "keep-token" || *s.QRCode != "KEEPCODE" {
		t.Fatalf("existing values must survive: %v %v %v", err, *s.PublicToken, *s.QRCode)
	}
	blank := ""
	s = models.Student{PublicToken: &blank}
	if err := AssignStudentTokens(&s); err != nil || len(*s.PublicToken) != 22 || len(*s.QRCode) != 8 {
		t.Fatalf("blank values must be filled: %v %+v", err, s)
	}

	t.Run("no entropy for the page token", func(t *testing.T) {
		stuBreakRand(t, 0)
		if err := AssignStudentTokens(&models.Student{}); err == nil {
			t.Fatal("token generation reported success without randomness")
		}
	})
	t.Run("no entropy for the QR code", func(t *testing.T) {
		stuBreakRand(t, 0)
		if err := AssignStudentTokens(&models.Student{PublicToken: &tok}); err == nil {
			t.Fatal("code generation reported success without randomness")
		}
	})
}

func TestStuSendStudentLinkAndWelcome(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	stuEnableNotify(t, db, NotifyStudentLink, NotifyWelcome)
	s := seedStudent(t, db, "Ani", ins.ID, 10)

	// No page yet, or no number: nothing to send, and no error either.
	if err := SendStudentLink(s); err != nil {
		t.Fatal(err)
	}
	if err := SendStudentWelcome(s); err != nil {
		t.Fatal(err)
	}
	stuGiveTokens(t, db, &s)
	noPhone := s
	noPhone.WhatsApp = ""
	_ = SendStudentLink(noPhone)
	_ = SendStudentWelcome(noPhone)
	if n := len(stuMessages(t, db, NotifyStudentLink)) + len(stuMessages(t, db, NotifyWelcome)); n != 0 {
		t.Fatalf("%d messages queued for a student who cannot receive one", n)
	}

	if err := SendStudentLink(s); err != nil {
		t.Fatal(err)
	}
	if err := SendStudentWelcome(s); err != nil {
		t.Fatal(err)
	}
	link, welcome := stuMessages(t, db, NotifyStudentLink), stuMessages(t, db, NotifyWelcome)
	if len(link) != 1 || len(welcome) != 1 || link[0].MessageType != "image" || link[0].ContextRefID == nil || *link[0].ContextRefID != s.ID {
		t.Fatalf("link %+v welcome %+v", link, welcome)
	}
}

func TestStuAdminGetStudentLink(t *testing.T) {
	t.Setenv("PUBLIC_BASE_URL", "https://kursus.example")
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	legacy := seedStudent(t, db, "Ani", ins.ID, 10) // created before page links existed
	get := func(id string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminGetStudentLink, http.MethodGet, "/students/:id/link", "/students/"+id+"/link", "")
	}
	for _, id := range []string{"x", "999"} {
		if w := get(id); w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", id, w.Code)
		}
	}
	w := get(fmt.Sprint(legacy.ID))
	got := decodeJSON(t, w)
	stored := stuReload(t, db, legacy.ID)
	if w.Code != http.StatusOK || stored.PublicToken == nil || stored.QRCode == nil ||
		got["url"] != "https://kursus.example/s/"+*stored.PublicToken || got["qr_code"] != *stored.QRCode {
		t.Fatalf("backfilled link: %d %v %+v", w.Code, got, stored)
	}
	// Asked again, the same values come back.
	if again := decodeJSON(t, get(fmt.Sprint(legacy.ID))); again["url"] != got["url"] || again["qr_code"] != got["qr_code"] {
		t.Fatalf("link changed on a second read: %v vs %v", again, got)
	}

	t.Run("no entropy", func(t *testing.T) {
		s := seedStudent(t, db, "Budi", ins.ID, 10)
		stuBreakRand(t, 0)
		if w := get(fmt.Sprint(s.ID)); w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Tautan murid belum bisa dibuat. Coba lagi sebentar lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("save fails", func(t *testing.T) {
		s := seedStudent(t, db, "Citra", ins.ID, 10)
		stuFailWhen(t, db, "update", stuOnTable("students"))
		if w := get(fmt.Sprint(s.ID)); w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Tautan murid belum tersimpan. Coba lagi sebentar lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
}

func TestStuAdminResendStudentLink(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	stuEnableNotify(t, db, NotifyStudentLink)
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	post := func(id string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminResendStudentLink, http.MethodPost, "/students/:id/resend-link", "/students/"+id+"/resend-link", "")
	}
	if w := post("999"); w.Code != http.StatusNotFound {
		t.Fatalf("missing student: %d", w.Code)
	}
	if w := post(fmt.Sprint(s.ID)); w.Code != http.StatusOK {
		t.Fatalf("resend: %d %s", w.Code, w.Body.String())
	}
	if msgs := stuMessages(t, db, NotifyStudentLink); len(msgs) != 1 || msgs[0].ChatID != s.WhatsApp+"@c.us" {
		t.Fatalf("queued link: %+v", msgs)
	}
}

func TestStuAdminRotateStudentToken(t *testing.T) {
	t.Setenv("PUBLIC_BASE_URL", "https://kursus.example")
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	stuEnableNotify(t, db, NotifyStudentLink)
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	stuGiveTokens(t, db, &s)
	oldToken, code := *s.PublicToken, *s.QRCode
	post := func(id uint) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminRotateStudentToken, http.MethodPost, "/students/:id/rotate", fmt.Sprintf("/students/%d/rotate", id), "")
	}
	if w := post(999); w.Code != http.StatusNotFound {
		t.Fatalf("missing student: %d", w.Code)
	}
	w := post(s.ID)
	got := decodeJSON(t, w)
	stored := stuReload(t, db, s.ID)
	if w.Code != http.StatusOK || *stored.PublicToken == oldToken || *stored.QRCode != code ||
		got["url"] != "https://kursus.example/s/"+*stored.PublicToken || got["qr_code"] != code {
		t.Fatalf("rotate: %d %v %+v", w.Code, got, stored)
	}
	if _, ok := findStudentByToken(oldToken); ok {
		t.Fatal("the leaked token still opens the page")
	}
	if msgs := stuMessages(t, db, NotifyStudentLink); len(msgs) != 1 {
		t.Fatalf("new link not sent: %+v", msgs)
	}

	t.Run("no entropy for the token", func(t *testing.T) {
		stuBreakRand(t, 0)
		if w := post(s.ID); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
	})
	t.Run("no entropy for a missing QR code", func(t *testing.T) {
		db.Model(&models.Student{}).Where("id = ?", s.ID).Update("qr_code", nil)
		stuBreakRand(t, 22) // enough for the new page token, not for the code
		if w := post(s.ID); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("save fails", func(t *testing.T) {
		before := *stuReload(t, db, s.ID).PublicToken
		stuFailWhen(t, db, "update", stuOnTable("students"))
		if w := post(s.ID); w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Tautan baru belum tersimpan. Coba lagi sebentar lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		if after := stuReload(t, db, s.ID); *after.PublicToken != before {
			t.Fatal("a failed rotation changed the token")
		}
	})
}

// A lesson closing while a manager rotates the link keeps its deduction. The
// rotate used to write the whole student row back, balance included.
func TestStuAdminRotateStudentTokenKeepsAConcurrentDeduction(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	stuGiveTokens(t, db, &s)
	oldToken := *s.PublicToken
	stuBeforeFirstUpdate(t, db, "students", func(tx *gorm.DB) {
		tx.Exec("UPDATE students SET remaining_quota_hours = 8 WHERE id = ?", s.ID)
	})
	w := stuAdmin(t, AdminRotateStudentToken, http.MethodPost, "/students/:id/rotate", fmt.Sprintf("/students/%d/rotate", s.ID), "")
	if w.Code != http.StatusOK {
		t.Fatalf("rotate: %d %s", w.Code, w.Body.String())
	}
	got := stuReload(t, db, s.ID)
	if got.RemainingQuotaHours != 8 || got.PublicToken == nil || *got.PublicToken == oldToken {
		t.Fatalf("after the rotate: remaining %v, token rotated %v", got.RemainingQuotaHours, got.PublicToken != nil && *got.PublicToken != oldToken)
	}
}
