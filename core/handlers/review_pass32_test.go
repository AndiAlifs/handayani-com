package handlers

import (
	"net/http"
	"testing"
	"time"
)

// A failed read is not a retired link. The page treats a 404 as one: it tells
// the student to ask for a new link and deletes its offline copy, QR included.
func TestPass32AFailedTokenLookupIsNotAMissingPage(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	tok := *s.PublicToken

	// Healthy: a real token loads, an unknown one is the 404.
	if w := stuPublic(t, PublicStudentPage, http.MethodGet, "/s/:token", "/s/"+tok, ""); w.Code != http.StatusOK {
		t.Fatalf("page: %d %s", w.Code, w.Body.String())
	}
	if w := stuPublic(t, PublicStudentPage, http.MethodGet, "/s/:token", "/s/nobody", ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", w.Code)
	}

	stuFailWhen(t, db, "query", stuOnTable("students"))
	cases := []struct {
		name string
		code int
	}{
		{"page", stuPublic(t, PublicStudentPage, http.MethodGet, "/s/:token", "/s/"+tok, "").Code},
		{"unlock", stuPublic(t, PublicStudentUnlock, http.MethodPost, "/s/:token/unlock", "/s/"+tok+"/unlock", `{"last4":"1234"}`).Code},
		{"qr", stuPublic(t, PublicStudentQR, http.MethodGet, "/s/:token/qr.png", "/s/"+tok+"/qr.png", "").Code},
		{"start session", stuPublic(t, PublicStudentStartSession, http.MethodPost, "/s/:token/session/start", "/s/"+tok+"/session/start", "{}", stuValidCookie(s)).Code},
	}
	for _, c := range cases {
		if c.code != http.StatusServiceUnavailable {
			t.Errorf("%s during a failed read: %d, want 503", c.name, c.code)
		}
	}
}

// A failed read during login is not charged to the IP: an outage would
// otherwise lock a whole NAT out after the database came back.
func TestPass32LoginOutageIsNotChargedToTheIP(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	loginLimiter = newAttemptLimiter(loginWindow, 2)

	stuFailWhen(t, db, "query", stuOnTable("students"))
	for i := 0; i < 3; i++ {
		w := stuPublic(t, PublicStudentLogin, http.MethodPost, "/login", "/login", `{"whatsapp":"`+s.WhatsApp+`"}`)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("attempt %d during an outage: %d %s", i, w.Code, w.Body.String())
		}
	}
	for key, rec := range loginLimiter.entries {
		if rec.count > 0 && time.Since(rec.window) < loginWindow {
			t.Fatalf("the outage charged %q %d failed attempt(s)", key, rec.count)
		}
	}
}
