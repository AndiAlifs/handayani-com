package handlers

import (
	"net/http"
	"testing"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// The Notifikasi list ignored its read error and answered the catalogue with
// every kind switched off and the shipped wording: a manager reading it
// would believe their reminders were off and their own templates gone.
func TestPass47NotificationListReportsAFailedRead(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&models.NotificationSchedule{NotificationType: NotifyDailySchedule, Enabled: true,
		TemplateText: "Jadwal hari ini: {daftar}"}).Error; err != nil {
		t.Fatal(err)
	}
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool { return tx.Statement.Table == "notification_schedules" })
	pplExpect(t, callHandler(t, ListNotifications, http.MethodGet, "/x", "/x", "", asUser{ID: 1, Role: "manager"}),
		http.StatusInternalServerError, notificationsReadFailedText)
}

// The settings reads answered a failed read with the shipped defaults, as if
// they were what is stored: the login-duration box showed 24 hours while
// logins lasted 72, and the quota presets offered "8,10".
func TestPass47SettingsReadFailureIsNotTheDefault(t *testing.T) {
	db := newTestDB(t)
	for k, v := range map[string]string{
		models.SettingSessionDurationHours: "72",
		models.SettingQuotaPresetOptions:   "12,16",
	} {
		if err := db.Create(&models.SystemSettings{SettingKey: k, SettingValue: v}).Error; err != nil {
			t.Fatal(err)
		}
	}
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool { return tx.Statement.Table == "system_settings" })

	mgr := asUser{ID: 1, Role: "manager"}
	for name, h := range map[string]func(c *gin.Context){
		"session duration": GetSessionDuration,
		"quota presets":    GetQuotaPresetsSetting,
		"system settings":  GetSystemSettings,
	} {
		w := callHandler(t, h, http.MethodGet, "/x", "/x", "", mgr)
		if w.Code != http.StatusInternalServerError {
			t.Errorf("%s: status %d, want 500: %s", name, w.Code, w.Body.String())
		}
	}
}

// A failed read of the signed-in user was answered "only a super admin may
// change this", sending a super admin to look for a permission problem.
func TestPass47SettingsUpdateUserReadFailureIsNotForbidden(t *testing.T) {
	db := newTestDB(t)
	o := pplSeedOrg(t, db)
	stuFailWhen(t, db, "query", func(tx *gorm.DB) bool { return tx.Statement.Table == "users" })

	for name, tc := range map[string]struct {
		h    func(c *gin.Context)
		body string
	}{
		"session duration": {UpdateSessionDuration, `{"duration_hours":48}`},
		"quota presets":    {UpdateQuotaPresets, `{"presets":"8,10"}`},
	} {
		w := callHandler(t, tc.h, http.MethodPut, "/x", "/x", tc.body, pplAs(o.super))
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d, want 503: %s", name, w.Code, w.Body.String())
		}
	}
}
