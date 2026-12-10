package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/auth"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func pplLoginUser(t *testing.T, db *gorm.DB, username, password, role string) models.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	u := models.User{Username: username, FullName: "Nama " + username, PasswordHash: string(hash), Role: role}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func pplLogin(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	return callHandler(t, Login, http.MethodPost, "/login", "/login", body, asUser{})
}

// pplTokenLife verifies a token and returns how long it has left.
func pplTokenLife(t *testing.T, tok string) (time.Duration, *auth.Claims) {
	t.Helper()
	claims := &auth.Claims{}
	if _, err := jwt.ParseWithClaims(tok, claims, func(*jwt.Token) (interface{}, error) {
		return []byte("ppl-login-secret"), nil
	}); err != nil {
		t.Fatalf("token does not verify: %v", err)
	}
	return time.Until(claims.ExpiresAt.Time), claims
}

func TestPplLogin(t *testing.T) {
	db := newTestDB(t)
	t.Setenv("JWT_SECRET", "ppl-login-secret")
	office := pplOffice(t, db, "Kantor", 1, 1, 100, "08:00")
	u := pplLoginUser(t, db, "ani", "rahasia1", "employee")
	db.Model(&u).Update("office_id", office.ID)

	pplExpect(t, pplLogin(t, `{"username":"ani"}`), http.StatusBadRequest, "")
	pplExpect(t, pplLogin(t, `{"username":"siapa","password":"rahasia1"}`), http.StatusUnauthorized, "Nama pengguna atau kata sandi tidak cocok.")
	pplExpect(t, pplLogin(t, `{"username":"ani","password":"salah"}`), http.StatusUnauthorized, "Nama pengguna atau kata sandi tidak cocok.")

	// Without remember-me the session lasts the configured duration (default 24h).
	w := pplLogin(t, `{"username":"ani","password":"rahasia1"}`)
	pplExpect(t, w, http.StatusOK, "")
	body := decodeJSON(t, w)
	life, claims := pplTokenLife(t, body["token"].(string))
	if claims.UserID != u.ID || claims.Role != "employee" || life > 24*time.Hour || life < 23*time.Hour {
		t.Errorf("token: user %d role %s life %v", claims.UserID, claims.Role, life)
	}
	if body["username"] != "ani" || body["full_name"] != "Nama ani" || body["office_id"] != float64(office.ID) ||
		body["is_super_admin"] != false || body["role"] != "employee" {
		t.Errorf("response: %v", body)
	}

	db.Create(&models.SystemSettings{SettingKey: models.SettingSessionDurationHours, SettingValue: "2"})
	life, _ = pplTokenLife(t, decodeJSON(t, pplLogin(t, `{"username":"ani","password":"rahasia1"}`))["token"].(string))
	if life > 2*time.Hour || life < 2*time.Hour-time.Minute {
		t.Errorf("configured 2h session lasts %v", life)
	}

	// Remember-me is a week regardless of the setting.
	life, _ = pplTokenLife(t, decodeJSON(t, pplLogin(t, `{"username":"ani","password":"rahasia1","remember_me":true}`))["token"].(string))
	if life > 168*time.Hour || life < 167*time.Hour {
		t.Errorf("remember-me session lasts %v", life)
	}
}

// Failed staff logins are capped per IP; successes are free, and the cap
// applies to unknown usernames and wrong passwords alike.
func TestPplLoginThrottlesFailuresPerIP(t *testing.T) {
	db := newTestDB(t)
	t.Setenv("JWT_SECRET", "ppl-login-secret")
	prev := staffLoginLimiter
	staffLoginLimiter = newAttemptLimiter(time.Hour, 3)
	t.Cleanup(func() { staffLoginLimiter = prev })
	pplLoginUser(t, db, "ani", "rahasia1", "employee")

	pplExpect(t, pplLogin(t, `{"username":"ani","password":"rahasia1"}`), http.StatusOK, "")
	pplExpect(t, pplLogin(t, `{"username":"ani","password":"salah"}`), http.StatusUnauthorized, "Nama pengguna atau kata sandi tidak cocok.")
	pplExpect(t, pplLogin(t, `{"username":"siapa","password":"x"}`), http.StatusUnauthorized, "Nama pengguna atau kata sandi tidak cocok.")
	pplExpect(t, pplLogin(t, `{"username":"ani","password":"salah"}`), http.StatusUnauthorized, "Nama pengguna atau kata sandi tidak cocok.")
	// Over the cap: even the right password is held off until the window ends.
	pplExpect(t, pplLogin(t, `{"username":"ani","password":"rahasia1"}`), http.StatusTooManyRequests, "Terlalu banyak")
}

// The gated create-user endpoint always makes an employee: a client-supplied
// role must never mint a manager.
func TestPplCreateUser(t *testing.T) {
	db := newTestDB(t)
	call := func(body string) *httptest.ResponseRecorder {
		return callHandler(t, CreateUser, http.MethodPost, "/users", "/users", body, asUser{ID: 1, Role: "manager"})
	}
	pplExpect(t, call(`{"username":"x"}`), http.StatusBadRequest, "")
	// Held to the same minimum as CreateEmployee.
	pplExpect(t, call(`{"username":"pendek","password":"a"}`), http.StatusBadRequest, "")
	pplExpect(t, call(fmt.Sprintf(`{"username":"x","password":%q}`, strings.Repeat("p", 73))),
		http.StatusInternalServerError, "Akun belum tersimpan.")

	w := call(`{"username":"budi","full_name":"Budi","password":"rahasia1","role":"manager"}`)
	pplExpect(t, w, http.StatusCreated, "")
	var u models.User
	db.Where("username = ?", "budi").First(&u)
	if u.Role != "employee" || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("rahasia1")) != nil {
		t.Errorf("stored %+v", u)
	}
	if strings.Contains(w.Body.String(), u.PasswordHash) {
		t.Error("password hash returned to the client")
	}
	pplExpect(t, call(`{"username":"budi","password":"lagi1234"}`), http.StatusBadRequest, "Nama pengguna ini mungkin sudah dipakai.")
}

func TestPplCreateLeaveRequest(t *testing.T) {
	db := newTestDB(t)
	u := pplUser(t, db, "e", "employee", nil)
	call := func(body string) *httptest.ResponseRecorder {
		return callHandler(t, CreateLeaveRequest, http.MethodPost, "/leave", "/leave", body, pplAs(u))
	}
	pplExpect(t, call(`{"start_date":"2026-12-01"}`), http.StatusBadRequest, "")
	pplExpect(t, call(`{"start_date":"01-12-2026","end_date":"2026-12-02","reason":"r"}`), http.StatusBadRequest, "Tanggal mulai cuti tidak terbaca")
	pplExpect(t, call(`{"start_date":"2026-12-01","end_date":"besok","reason":"r"}`), http.StatusBadRequest, "Tanggal selesai cuti tidak terbaca")
	pplExpect(t, call(`{"start_date":"2026-12-05","end_date":"2026-12-01","reason":"r"}`), http.StatusBadRequest, "tidak boleh sebelum tanggal mulai")

	w := call(`{"start_date":"2026-12-01","end_date":"2026-12-03","reason":"pulang kampung"}`)
	pplExpect(t, w, http.StatusCreated, "")
	var l models.LeaveRequest
	db.Where("user_id = ?", u.ID).First(&l)
	if l.Status != "pending" || l.Reason != "pulang kampung" || l.StartDate.Format("2006-01-02") != "2026-12-01" {
		t.Errorf("stored %+v", l)
	}

	// Overlapping a pending request is refused; touching its last day counts.
	pplExpect(t, call(`{"start_date":"2026-12-03","end_date":"2026-12-04","reason":"r"}`), http.StatusConflict, "sudah punya pengajuan cuti")
	// A rejected request does not block the dates.
	db.Model(&l).Update("status", "rejected")
	pplExpect(t, call(`{"start_date":"2026-12-02","end_date":"2026-12-02","reason":"r"}`), http.StatusCreated, "")

	pplFailTable(t, db, "create", "leave_requests")
	pplExpect(t, call(`{"start_date":"2027-01-01","end_date":"2027-01-01","reason":"r"}`), http.StatusInternalServerError, "Pengajuan cuti belum terkirim")
}

func TestPplTodayLeaveAndHistory(t *testing.T) {
	db := newTestDB(t)
	u := pplUser(t, db, "e", "employee", nil)
	today := pplToday(0, 0)
	get := func(h func(*gin.Context)) map[string]interface{} {
		w := callHandler(t, h, http.MethodGet, "/x", "/x", "", pplAs(u))
		pplExpect(t, w, http.StatusOK, "")
		return decodeJSON(t, w)
	}

	db.Create(&models.LeaveRequest{UserID: u.ID, StartDate: today, EndDate: today, Reason: "menunggu", Status: "pending"})
	if body := get(GetTodayLeave); body["data"] != nil || body["message"] != "Anda tidak sedang cuti hari ini." {
		t.Errorf("a pending leave shows as on leave: %v", body)
	}
	db.Create(&models.LeaveRequest{UserID: u.ID, StartDate: today.AddDate(0, 0, -1), EndDate: today.AddDate(0, 0, 1),
		Reason: "disetujui", Status: "approved"})
	if data, _ := get(GetTodayLeave)["data"].(map[string]interface{}); data == nil || data["reason"] != "disetujui" {
		t.Errorf("approved leave covering today not returned: %v", data)
	}

	other := pplUser(t, db, "x", "employee", nil)
	db.Create(&models.LeaveRequest{UserID: other.ID, StartDate: today, EndDate: today, Status: "approved"})
	if rows := get(GetMyLeaveHistory)["data"].([]interface{}); len(rows) != 2 {
		t.Errorf("history has %d rows, want the user's own 2", len(rows))
	}

	pplFailTable(t, db, "query", "leave_requests")
	pplExpect(t, callHandler(t, GetMyLeaveHistory, http.MethodGet, "/x", "/x", "", pplAs(u)),
		http.StatusInternalServerError, "Riwayat cuti tidak bisa dimuat")
}

func TestPplGetOfficeLocation(t *testing.T) {
	db := newTestDB(t)
	w := callHandler(t, GetOfficeLocation, http.MethodGet, "/o", "/o", "", asUser{ID: 1, Role: "employee"})
	if body := decodeJSON(t, w); body["data"] != nil || body["message"] != "Lokasi kantor belum diatur." {
		t.Errorf("no office: %v", body)
	}
	pplOffice(t, db, "Pertama", 1, 2, 100, "08:00")
	pplOffice(t, db, "Kedua", 3, 4, 100, "08:00")
	w = callHandler(t, GetOfficeLocation, http.MethodGet, "/o", "/o", "", asUser{ID: 1, Role: "employee"})
	if data := decodeJSON(t, w)["data"].(map[string]interface{}); data["name"] != "Pertama" {
		t.Errorf("office: %v", data)
	}
}

func TestPplSessionDurationSetting(t *testing.T) {
	db := newTestDB(t)
	super := pplSuper(t, db, "root")
	mgr := pplUser(t, db, "mgr", "manager", nil)

	w := callHandler(t, GetSessionDuration, http.MethodGet, "/s", "/s", "", pplAs(mgr))
	if body := decodeJSON(t, w); body["setting_value"] != "24" {
		t.Errorf("default: %v", body)
	}
	if h := GetSessionDurationHours(); h != 24 {
		t.Errorf("GetSessionDurationHours() = %d with nothing stored", h)
	}

	put := func(body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, UpdateSessionDuration, http.MethodPut, "/s", "/s", body, as)
	}
	pplExpect(t, put(`{"duration_hours":0}`, pplAs(super)), http.StatusBadRequest, "1 sampai 168 jam")
	pplExpect(t, put(`{"duration_hours":169}`, pplAs(super)), http.StatusBadRequest, "")
	pplExpect(t, put(`{"duration_hours":12}`, pplAs(mgr)), http.StatusForbidden, "Hanya super admin")
	// A deleted account is a 401, as for every handler that reads the signed-in user (pass 38).
	pplExpect(t, put(`{"duration_hours":12}`, pplGhost), http.StatusUnauthorized, "Akun Anda tidak ditemukan")

	pplExpect(t, put(`{"duration_hours":12}`, pplAs(super)), http.StatusOK, "")
	if h := GetSessionDurationHours(); h != 12 {
		t.Errorf("after creating: %d", h)
	}
	pplExpect(t, put(`{"duration_hours":48}`, pplAs(super)), http.StatusOK, "")
	var n int64
	db.Model(&models.SystemSettings{}).Where("setting_key = ?", models.SettingSessionDurationHours).Count(&n)
	if h := GetSessionDurationHours(); h != 48 || n != 1 {
		t.Errorf("after updating: %d hours, %d rows", h, n)
	}
	w = callHandler(t, GetSessionDuration, http.MethodGet, "/s", "/s", "", pplAs(mgr))
	if body := decodeJSON(t, w); body["setting_value"] != "48" {
		t.Errorf("stored: %v", body)
	}

	for _, bad := range []string{"abc", "0", "-3"} {
		db.Model(&models.SystemSettings{}).Where("setting_key = ?", models.SettingSessionDurationHours).Update("setting_value", bad)
		if h := GetSessionDurationHours(); h != 24 {
			t.Errorf("stored %q reads as %d, want the 24h default", bad, h)
		}
	}
}

func TestPplQuotaPresetsAndSystemSettings(t *testing.T) {
	db := newTestDB(t)
	super := pplSuper(t, db, "root")
	mgr := pplUser(t, db, "mgr", "manager", nil)

	all := func() map[string]interface{} {
		w := callHandler(t, GetSystemSettings, http.MethodGet, "/s", "/s", "", pplAs(mgr))
		return decodeJSON(t, w)["settings"].(map[string]interface{})
	}
	if s := all(); s[models.SettingSessionDurationHours] != "24" || s[models.SettingQuotaPresetOptions] != "8,10" {
		t.Errorf("defaults: %v", s)
	}
	w := callHandler(t, GetQuotaPresetsSetting, http.MethodGet, "/q", "/q", "", pplAs(mgr))
	if body := decodeJSON(t, w); body["setting_value"] != "8,10" {
		t.Errorf("default presets: %v", body)
	}

	put := func(body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, UpdateQuotaPresets, http.MethodPut, "/q", "/q", body, as)
	}
	pplExpect(t, put(`{}`, pplAs(super)), http.StatusBadRequest, "Isi preset kuota")
	pplExpect(t, put(`{"presets":"4,6"}`, pplAs(mgr)), http.StatusForbidden, "Hanya super admin")
	pplExpect(t, put(`{"presets":"4,6"}`, pplAs(super)), http.StatusOK, "")
	for _, bad := range []string{"8;10", "abc", "8,,10", "0,8", "-4", "NaN"} {
		pplExpect(t, put(`{"presets":"`+bad+`"}`, pplAs(super)), http.StatusBadRequest, "jumlah jam lebih dari 0")
	}
	// Stored in a canonical form.
	pplExpect(t, put(`{"presets":" 12, 16 ,20.0"}`, pplAs(super)), http.StatusOK, "")

	w = callHandler(t, GetQuotaPresetsSetting, http.MethodGet, "/q", "/q", "", pplAs(mgr))
	if body := decodeJSON(t, w); body["setting_value"] != "12,16,20" {
		t.Errorf("stored presets: %v", body)
	}
	db.Create(&models.SystemSettings{SettingKey: models.SettingSessionDurationHours, SettingValue: "6"})
	db.Create(&models.SystemSettings{SettingKey: "lainnya", SettingValue: "x"})
	if s := all(); s[models.SettingSessionDurationHours] != "6" || s[models.SettingQuotaPresetOptions] != "12,16,20" || s["lainnya"] != "x" {
		t.Errorf("stored settings: %v", s)
	}
}

// A setting write that fails is reported as a failure, on both the first save
// (insert) and later ones (update), and the stored value is left as it was.
// These used to answer "berhasil diperbarui" whatever the database said.
func TestPplSettingsWritesReportFailures(t *testing.T) {
	writes := []struct {
		name, key, body, msg string
		h                    func(*gin.Context)
	}{
		{"session duration", models.SettingSessionDurationHours, `{"duration_hours":12}`, "Durasi sesi login belum tersimpan", UpdateSessionDuration},
		{"quota presets", models.SettingQuotaPresetOptions, `{"presets":"4,6"}`, "Preset kuota belum tersimpan", UpdateQuotaPresets},
	}
	for _, wr := range writes {
		t.Run(wr.name+" insert", func(t *testing.T) {
			db := newTestDB(t)
			super := pplSuper(t, db, "root")
			pplFailTable(t, db, "create", "system_settings")
			w := callHandler(t, wr.h, http.MethodPut, "/s", "/s", wr.body, pplAs(super))
			pplExpect(t, w, http.StatusInternalServerError, wr.msg)
			var n int64
			db.Model(&models.SystemSettings{}).Where("setting_key = ?", wr.key).Count(&n)
			if n != 0 {
				t.Error("a setting row was written despite the failure")
			}
		})
		t.Run(wr.name+" update", func(t *testing.T) {
			db := newTestDB(t)
			super := pplSuper(t, db, "root")
			db.Create(&models.SystemSettings{SettingKey: wr.key, SettingValue: "lama"})
			pplFailTable(t, db, "update", "system_settings")
			w := callHandler(t, wr.h, http.MethodPut, "/s", "/s", wr.body, pplAs(super))
			pplExpect(t, w, http.StatusInternalServerError, wr.msg)
			var s models.SystemSettings
			db.Where("setting_key = ?", wr.key).First(&s)
			if s.SettingValue != "lama" {
				t.Errorf("stored value changed to %q", s.SettingValue)
			}
		})
	}
}

func TestPplMinimumWorkHours(t *testing.T) {
	db := newTestDB(t)
	mgr := pplUser(t, db, "mgr", "manager", nil)
	get := func(as asUser) *httptest.ResponseRecorder {
		return callHandler(t, GetMinimumWorkHours, http.MethodGet, "/m", "/m", "", as)
	}
	put := func(body string, as asUser) *httptest.ResponseRecorder {
		return callHandler(t, UpdateMinimumWorkHours, http.MethodPut, "/m", "/m", body, as)
	}
	pplExpect(t, get(pplGhost), http.StatusUnauthorized, "Akun Anda tidak ditemukan")
	if body := decodeJSON(t, get(pplAs(mgr))); body["minimum_work_hours"] != float64(8) {
		t.Errorf("default: %v", body)
	}
	db.Model(&mgr).UpdateColumn("minimum_work_hours", 0)
	if body := decodeJSON(t, get(pplAs(mgr))); body["minimum_work_hours"] != float64(8) {
		t.Errorf("unset falls back to 8: %v", body)
	}

	pplExpect(t, put(`{"minimum_work_hours":30}`, pplAs(mgr)), http.StatusBadRequest, "1 sampai 24 jam")
	pplExpect(t, put(`{"minimum_work_hours":7.5}`, pplGhost), http.StatusUnauthorized, "")
	pplExpect(t, put(`{"minimum_work_hours":7.5}`, pplAs(mgr)), http.StatusOK, "")
	if body := decodeJSON(t, get(pplAs(mgr))); body["minimum_work_hours"] != 7.5 {
		t.Errorf("stored: %v", body)
	}

	// A role change landing between the handler's read and write survives:
	// the old full-row Save wrote "manager" back.
	stuBeforeFirstUpdate(t, db, "users", func(tx *gorm.DB) {
		tx.Exec("UPDATE users SET role = 'employee' WHERE id = ?", mgr.ID)
	})
	pplExpect(t, put(`{"minimum_work_hours":9}`, pplAs(mgr)), http.StatusOK, "")
	var after models.User
	db.First(&after, mgr.ID)
	if after.Role != "employee" || after.MinimumWorkHours != 9 {
		t.Errorf("after a concurrent role change: role %s, hours %v", after.Role, after.MinimumWorkHours)
	}

	pplFailTable(t, db, "update", "users")
	pplExpect(t, put(`{"minimum_work_hours":6}`, pplAs(mgr)), http.StatusInternalServerError, "belum tersimpan")
}
