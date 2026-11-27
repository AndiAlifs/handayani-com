package handlers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestParseID(t *testing.T) {
	for in, want := range map[string]uint{"1": 1, "42": 42} {
		if got, ok := parseID(in); !ok || got != want {
			t.Errorf("parseID(%q) = %d, %v; want %d, true", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "0", "-1", "None", "1 OR 1=1", "1;DROP TABLE users", "1.5", " 1"} {
		if got, ok := parseID(in); ok {
			t.Errorf("parseID(%q) = %d, true; want false", in, got)
		}
	}
}

// An id that is not a number answers 404 before any query: GORM would run a
// non-numeric string passed as First(&x, id) as raw SQL.
func TestIDParamRefusesSQL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.PUT("/learning-plans/:id", AdminUpdateLearningPlan)
	for _, id := range []string{"None", "1 OR 1=1", "0"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/learning-plans/"+url.PathEscape(id), nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("id %q: got %d, want 404", id, w.Code)
		}
	}
}

func TestFirstAndDeleteByIDParam(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prev := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = prev })
	if err := db.AutoMigrate(&models.WhatsAppOptOut{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&models.WhatsAppOptOut{PhoneNumber: "6281234567890", Source: "keyword"})
	db.Create(&models.WhatsAppOptOut{PhoneNumber: "6281234567891", Source: "keyword"})

	ctx := func(id string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Params = gin.Params{{Key: "id", Value: id}}
		return c
	}

	var got models.WhatsAppOptOut
	if err := firstByIDParam(ctx("2"), &got).Error; err != nil || got.PhoneNumber != "6281234567891" {
		t.Errorf("firstByIDParam(2) = %+v, %v", got, err)
	}
	if err := firstByIDParam(ctx("1 OR 1=1"), &models.WhatsAppOptOut{}).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("firstByIDParam with SQL: err %v, want ErrRecordNotFound", err)
	}
	// "1=1" would have deleted every opt-out.
	if err := deleteByIDParam(ctx("1=1"), &models.WhatsAppOptOut{}).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("deleteByIDParam with SQL: err %v, want ErrRecordNotFound", err)
	}
	var n int64
	db.Model(&models.WhatsAppOptOut{}).Count(&n)
	if n != 2 {
		t.Fatalf("an id of SQL deleted rows: %d left, want 2", n)
	}
	if err := deleteByIDParam(ctx("1"), &models.WhatsAppOptOut{}).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&models.WhatsAppOptOut{}).Count(&n)
	if n != 1 {
		t.Errorf("deleteByIDParam(1) left %d rows, want 1", n)
	}
}
