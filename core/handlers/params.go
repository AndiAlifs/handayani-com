package handlers

import (
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"handayani-core/database"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"gorm.io/gorm"
)

// requestUnreadableText answers a request body that could not be decoded.
// The screens only send well-formed JSON, so a person seeing this is most
// likely on a stale copy of the page.
const requestUnreadableText = "Data yang dikirim tidak terbaca. Muat ulang halaman, lalu coba lagi."

// formIncompleteText answers a body that decoded but failed a binding rule on
// a field bindFieldLabels has no name for.
const formIncompleteText = "Ada isian yang belum lengkap atau belum sesuai. Periksa formulir, lalu coba lagi."

// bindFieldLabel names a struct field the way the screens do. pick marks a
// field filled by choosing from a list (an id, a role), which reads better as
// "Pilih ..." than "... wajib diisi".
type bindFieldLabel struct {
	label string
	pick  bool
}

// bindFieldLabels covers the struct fields that carry `binding:` rules, keyed
// by Go field name (what validator.FieldError.Field reports). A field missing
// here still gets an Indonesian answer, just the generic formIncompleteText.
var bindFieldLabels = map[string]bindFieldLabel{
	"AllowedRadiusMeters": {label: "Radius absen"},
	"ClockInTime":         {label: "Jam masuk"},
	"DaysOfWeek":          {label: "Hari", pick: true},
	"DurationHours":       {label: "Durasi sesi login"},
	"EndDate":             {label: "Tanggal selesai"},
	"EndTime":             {label: "Jam selesai"},
	"FromDate":            {label: "Tanggal mulai"},
	"Gender":              {label: "Jenis kelamin", pick: true},
	"InstructorID":        {label: "Instruktur", pick: true},
	"Latitude":            {label: "Titik lokasi kantor"},
	"Longitude":           {label: "Titik lokasi kantor"},
	"ManagerID":           {label: "Manajer", pick: true},
	"MinimumWorkHours":    {label: "Jam kerja minimum"},
	"Name":                {label: "Nama"},
	"OfficeID":            {label: "Kantor", pick: true},
	"Password":            {label: "Kata sandi"},
	"Presets":             {label: "Preset kuota"},
	"Reason":              {label: "Alasan"},
	"RemainingQuotaHours": {label: "Sisa kuota"},
	"Role":                {label: "Peran", pick: true},
	"ScheduledDate":       {label: "Tanggal"},
	"StartDate":           {label: "Tanggal mulai"},
	"StartTime":           {label: "Jam mulai"},
	"Status":              {label: "Keputusan", pick: true},
	"StudentID":           {label: "Murid", pick: true},
	"Title":               {label: "Judul"},
	"ToDate":              {label: "Tanggal akhir"},
	"TotalQuotaHours":     {label: "Kuota"},
	"Username":            {label: "Nama pengguna"},
	"WhatsApp":            {label: "Nomor WhatsApp"},
}

// bindErrorText turns an error from c.ShouldBindJSON (or a json.Unmarshal of
// a request body) into a message a person can act on. Gin's own text is
// English and names Go structs ("Key: 'Course.Name' Error:Field validation
// ..."), so it is never sent as is.
//
// A failed `binding:` rule names the first field at fault; anything else — a
// body that is not JSON, a string where a number belongs, an empty body — is
// requestUnreadableText, since the screens never send those.
func bindErrorText(err error) string {
	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) || len(verrs) == 0 {
		return requestUnreadableText
	}
	fe := verrs[0]
	f, ok := bindFieldLabels[fe.Field()]
	if !ok {
		return formIncompleteText
	}
	lower := strings.ToLower(f.label)
	switch fe.Tag() {
	case "required":
		if f.pick {
			return "Pilih " + lower + " terlebih dahulu."
		}
		return f.label + " wajib diisi."
	case "min", "gte":
		switch fe.Kind() {
		case reflect.String:
			return f.label + " minimal " + fe.Param() + " karakter."
		case reflect.Slice, reflect.Array:
			return "Pilih minimal " + fe.Param() + " " + lower + "."
		}
		return f.label + " tidak boleh kurang dari " + fe.Param() + "."
	case "max", "lte":
		if fe.Kind() == reflect.String {
			return f.label + " paling banyak " + fe.Param() + " karakter."
		}
		return f.label + " tidak boleh lebih dari " + fe.Param() + "."
	case "gt":
		return f.label + " harus lebih dari " + fe.Param() + "."
	case "oneof":
		return f.label + " belum sesuai. Pilih salah satu pilihan yang tersedia."
	}
	return f.label + " belum sesuai. Periksa isiannya, lalu coba lagi."
}

// idParam reads the ":id" route parameter as a positive number, answering 404
// and returning false when it is not one.
//
// Every id from a URL goes through this (or parseID) before it reaches a
// query. GORM treats a non-numeric string passed as an inline condition —
// First(&x, id), Delete(&x, id) — as raw SQL, so "/learning-plans/1 OR 1=1"
// used to run "WHERE 1 OR 1=1"; on the student portal's file download that
// was reachable by anyone holding an unlocked student link.
func idParam(c *gin.Context) (uint, bool) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Data tidak ditemukan"})
	}
	return id, ok
}

// parseID is idParam without the response: a positive decimal id, or false.
func parseID(s string) (uint, bool) {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n == 0 {
		return 0, false
	}
	return uint(n), true
}

// firstByIDParam loads the row whose primary key is the ":id" parameter into
// dest. A non-numeric id reads as gorm.ErrRecordNotFound, so callers keep
// their own 404.
func firstByIDParam(c *gin.Context, dest interface{}) *gorm.DB {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return notFoundDB()
	}
	return database.DB.First(dest, id)
}

// deleteByIDParam deletes the row of model whose primary key is ":id". A
// non-numeric id deletes nothing and reads as gorm.ErrRecordNotFound.
func deleteByIDParam(c *gin.Context, model interface{}) *gorm.DB {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return notFoundDB()
	}
	return database.DB.Delete(model, id)
}

// notFoundDB is a result carrying gorm.ErrRecordNotFound and nothing else.
func notFoundDB() *gorm.DB {
	db := database.DB.Session(&gorm.Session{NewDB: true})
	_ = db.AddError(gorm.ErrRecordNotFound)
	return db
}
