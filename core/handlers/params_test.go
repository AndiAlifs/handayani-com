package handlers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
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

// bindErrorText never passes Gin's English through: a failed binding rule
// names the field in Indonesian, anything else reads as an unreadable body.
func TestBindErrorText(t *testing.T) {
	type form struct {
		Username     string `json:"username" binding:"required"`
		Password     string `json:"password" binding:"omitempty,min=6"`
		InstructorID uint   `json:"instructor_id" binding:"omitempty"`
		DaysOfWeek   []int  `json:"days_of_week" binding:"omitempty,min=1"`
		Role         string `json:"role" binding:"omitempty,oneof=employee manager"`
		Other        string `json:"other" binding:"omitempty,email"`
	}
	type picker struct {
		InstructorID uint `json:"instructor_id" binding:"required"`
	}
	bind := func(dst interface{}, body string) error {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = req
		return c.ShouldBindWith(dst, binding.JSON)
	}
	cases := []struct {
		name string
		dst  interface{}
		body string
		want string
	}{
		{"required text", &form{}, `{}`, "Nama pengguna wajib diisi."},
		{"required pick", &picker{}, `{}`, "Pilih instruktur terlebih dahulu."},
		{"string min", &form{}, `{"username":"a","password":"123"}`, "Kata sandi minimal 6 karakter."},
		{"slice min", &form{}, `{"username":"a","days_of_week":[]}`, "Pilih minimal 1 hari."},
		{"oneof", &form{}, `{"username":"a","role":"boss"}`, "Peran belum sesuai. Pilih salah satu pilihan yang tersedia."},
		{"unlabelled field", &form{}, `{"username":"a","other":"x"}`, formIncompleteText},
		{"not json", &form{}, `nope`, requestUnreadableText},
		{"wrong type", &form{}, `{"username":5}`, requestUnreadableText},
		{"empty body", &form{}, ``, requestUnreadableText},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := bind(tc.dst, tc.body)
			if err == nil {
				t.Fatal("bound without an error")
			}
			if got := bindErrorText(err); got != tc.want {
				t.Fatalf("got %q, want %q (from %v)", got, tc.want, err)
			}
		})
	}
}
