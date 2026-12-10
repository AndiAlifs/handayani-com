package handlers

// The migrated knowledge-base CRUD: crm.go, sessions.go, mechanisms.go,
// courses.go and coursecategories.go. Bare JSON bodies, camelCase.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func stuCall(t *testing.T, h gin.HandlerFunc, method, route, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return callHandler(t, h, method, route, path, body, stuManager)
}

func stuArray(t *testing.T, w *httptest.ResponseRecorder) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("not a JSON array (%d): %s", w.Code, w.Body.String())
	}
	return out
}

// ==================== crm.go ====================

func TestStuStudentsCrmCRUD(t *testing.T) {
	stuRegisterToChar(t)
	db := newTestDB(t)
	db.Exec(`INSERT INTO students_crm (name, phone, status, source, created_at) VALUES ('Lama', '0811', 'lead', 'website', '2026-11-20 10:30:00')`)

	if w := stuCall(t, CreateStudentCrm, http.MethodPost, "/crm", "/crm", `{"name":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	w := stuCall(t, CreateStudentCrm, http.MethodPost, "/crm", "/crm",
		`{"id":77,"name":"Baru","phone":"0812","courseId":3,"courseName":"Mengemudi","source":"website","createdAt":"2020-01-01"}`)
	created := decodeJSON(t, w)
	if w.Code != http.StatusCreated || created["status"] != "lead" || created["source"] != models.LeadSourceManual ||
		created["id"] == 77.0 || created["createdAt"] != nil {
		t.Fatalf("create: %d %v", w.Code, created)
	}
	newID := uint(created["id"].(float64))

	w = stuCall(t, ListStudentsCrm, http.MethodGet, "/crm", "/crm", "")
	rows := stuArray(t, w)
	if w.Code != http.StatusOK || len(rows) != 2 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	var lama map[string]interface{}
	for _, r := range rows {
		if r["name"] == "Lama" {
			lama = r
		}
	}
	if lama == nil || lama["createdAt"] != "2026-11-20" || lama["source"] != "website" {
		t.Fatalf("created_at must be projected as a date: %v", lama)
	}

	put := func(id, body string) *httptest.ResponseRecorder {
		return stuCall(t, UpdateStudentCrm, http.MethodPut, "/crm/:id", "/crm/"+id, body)
	}
	if w := put("x", `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := put("1", `{"name":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := put("999", `{"name":"X"}`); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	if w := put("1", `{"name":"Lama Sekali","phone":"0811","status":"active","progressScore":40,"notes":"aktif","source":"manual"}`); w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	var stored models.StudentCrm
	db.First(&stored, 1)
	if stored.Name != "Lama Sekali" || stored.Status != "active" || stored.ProgressScore != 40 || stored.Source != "website" ||
		stored.CreatedAt == nil || !strings.HasPrefix(*stored.CreatedAt, "2026-11-20") {
		t.Fatalf("after update (source and created_at must survive): %+v", stored)
	}

	del := func(id string) *httptest.ResponseRecorder {
		return stuCall(t, DeleteStudentCrm, http.MethodDelete, "/crm/:id", "/crm/"+id, "")
	}
	if w := del("x"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := del(fmt.Sprint(newID)); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
	var left int64
	db.Model(&models.StudentCrm{}).Count(&left)
	if left != 1 {
		t.Fatalf("%d rows after delete", left)
	}

	for name, tc := range map[string]struct {
		op string
		do func() *httptest.ResponseRecorder
	}{
		"list": {"query", func() *httptest.ResponseRecorder {
			return stuCall(t, ListStudentsCrm, http.MethodGet, "/crm", "/crm", "")
		}},
		"create": {"create", func() *httptest.ResponseRecorder {
			return stuCall(t, CreateStudentCrm, http.MethodPost, "/crm", "/crm", `{"name":"Y"}`)
		}},
		"update": {"update", func() *httptest.ResponseRecorder { return put("1", `{"name":"Z"}`) }},
		"delete": {"delete", func() *httptest.ResponseRecorder { return del("1") }},
	} {
		t.Run(name, func(t *testing.T) {
			stuFailWhen(t, db, tc.op, stuOnTable("students_crm"))
			if w := tc.do(); w.Code != http.StatusInternalServerError {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
}

// ==================== sessions.go ====================

func TestStuParseJSONStringsAndAnalysis(t *testing.T) {
	str := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		in   *string
		want string
	}{
		"nil":      {nil, "[]"},
		"empty":    {str(""), "[]"},
		"null":     {str("null"), "[]"},
		"not JSON": {str("{oops"), "[]"},
		"values":   {str(`["rem","kopling"]`), "[rem kopling]"},
	} {
		if got := parseJSONStrings(tc.in); got == nil || fmt.Sprint(got) != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}

	if r := toSessionResponse(models.Session{AIStrengths: str("[]"), AIWeaknesses: str("[]")}); r.AiAnalysis != nil {
		t.Fatalf("an empty analysis must read as none: %+v", r.AiAnalysis)
	}
	if r := toSessionResponse(models.Session{AIUpsell: str("Paket lanjutan")}); r.AiAnalysis == nil ||
		*r.AiAnalysis.UpsellRecommendation != "Paket lanjutan" || r.AiAnalysis.Strengths == nil {
		t.Fatalf("an upsell-only analysis must survive: %+v", r.AiAnalysis)
	}
	if r := toSessionResponse(models.Session{AINextFocus: str("tanjakan")}); r.AiAnalysis == nil || r.AiAnalysis.RecommendedNextFocus != "tanjakan" {
		t.Fatalf("focus only: %+v", r.AiAnalysis)
	}
	if r := toSessionResponse(models.Session{AIWeaknesses: str(`["parkir"]`)}); r.AiAnalysis == nil || len(r.AiAnalysis.Weaknesses) != 1 {
		t.Fatalf("weaknesses only: %+v", r.AiAnalysis)
	}
}

func TestStuSessionsCRUD(t *testing.T) {
	stuRegisterToChar(t)
	db := newTestDB(t)
	db.Exec(`INSERT INTO sessions (student_id, student_name, start_time, end_time, status, session_number, total_sessions, raw_notes,
		ai_strengths, ai_weaknesses, ai_recommended_next_focus, ai_upsell_recommendation)
		VALUES (1, 'Ani', '2026-12-01 09:00:00', '2026-12-01 10:00:00', 'completed', 2, 10, 'catatan', '["rem"]', '[]', 'tanjakan', NULL)`)

	w := stuCall(t, ListSessions, http.MethodGet, "/sessions", "/sessions", "")
	rows := stuArray(t, w)
	if w.Code != http.StatusOK || len(rows) != 1 || rows[0]["startTime"] != "2026-12-01T09:00:00" || rows[0]["endTime"] != "2026-12-01T10:00:00" {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if a := rows[0]["aiAnalysis"].(map[string]interface{}); a["recommendedNextFocus"] != "tanjakan" || a["upsellRecommendation"] != nil {
		t.Fatalf("analysis on read: %v", a)
	}

	if w := stuCall(t, CreateSession, http.MethodPost, "/sessions", "/sessions", `{"studentId":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	w = stuCall(t, CreateSession, http.MethodPost, "/sessions", "/sessions",
		`{"studentId":2,"studentName":"Budi","startTime":"2026-12-02T09:00:00","endTime":"2026-12-02T10:00:00","aiAnalysis":{"strengths":["x"],"weaknesses":[],"recommendedNextFocus":"y"}}`)
	created := decodeJSON(t, w)
	if w.Code != http.StatusCreated || created["status"] != "scheduled" || created["sessionNumber"] != 1.0 || created["totalSessions"] != 10.0 ||
		created["aiAnalysis"] == nil {
		t.Fatalf("create: %d %v", w.Code, created)
	}
	var row models.Session
	db.First(&row, uint(created["id"].(float64)))
	if row.AIStrengths != nil || row.AINextFocus != nil || row.Status != "scheduled" {
		t.Fatalf("create must leave the AI columns to /analyze: %+v", row)
	}

	put := func(id, body string) *httptest.ResponseRecorder {
		return stuCall(t, UpdateSession, http.MethodPut, "/sessions/:id", "/sessions/"+id, body)
	}
	if w := put("x", `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := put("1", `{"studentId":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := put("999", `{}`); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	// An edit without rawNotes keeps the notes /analyze relies on.
	if w := put("1", `{"studentId":1,"studentName":"Ani","status":"cancelled","startTime":"2026-12-01 09:00:00","endTime":"2026-12-01 10:00:00"}`); w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	var first models.Session
	db.First(&first, 1)
	if first.Status != "cancelled" || first.RawNotes == nil || *first.RawNotes != "catatan" || first.AINextFocus == nil || *first.AINextFocus != "tanjakan" {
		t.Fatalf("after update: %+v", first)
	}
	// A body without its times is refused rather than blanking them.
	if w := put("1", `{"rawNotes":"baru"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("notes-only update: %d", w.Code)
	}
	if w := put("1", `{"rawNotes":"baru","startTime":"2026-12-01T09:00","endTime":"2026-12-01T10:00"}`); w.Code != http.StatusOK {
		t.Fatalf("notes update: %d %s", w.Code, w.Body.String())
	}
	var again models.Session
	db.First(&again, 1)
	if again.RawNotes == nil || *again.RawNotes != "baru" || again.Status != "scheduled" {
		t.Fatalf("after notes update: %+v", again)
	}

	del := func(id string) *httptest.ResponseRecorder {
		return stuCall(t, DeleteSession, http.MethodDelete, "/sessions/:id", "/sessions/"+id, "")
	}
	if w := del("x"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := del(fmt.Sprint(row.ID)); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
	var left int64
	db.Model(&models.Session{}).Count(&left)
	if left != 1 {
		t.Fatalf("%d sessions after delete", left)
	}

	const validSession = `{"startTime":"2026-12-03T09:00:00","endTime":"2026-12-03T10:00:00"}`
	for name, tc := range map[string]struct {
		op string
		do func() *httptest.ResponseRecorder
	}{
		"list": {"query", func() *httptest.ResponseRecorder {
			return stuCall(t, ListSessions, http.MethodGet, "/sessions", "/sessions", "")
		}},
		"create": {"create", func() *httptest.ResponseRecorder {
			return stuCall(t, CreateSession, http.MethodPost, "/sessions", "/sessions", validSession)
		}},
		"update": {"update", func() *httptest.ResponseRecorder { return put("1", validSession) }},
		"delete": {"delete", func() *httptest.ResponseRecorder { return del("1") }},
	} {
		t.Run(name, func(t *testing.T) {
			stuFailWhen(t, db, tc.op, stuOnTable("sessions"))
			if w := tc.do(); w.Code != http.StatusInternalServerError {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
}

// ==================== mechanisms.go ====================

func TestStuMechanismsCRUD(t *testing.T) {
	db := newTestDB(t)
	create := func(body string) *httptest.ResponseRecorder {
		return stuCall(t, CreateMechanism, http.MethodPost, "/mechanisms", "/mechanisms", body)
	}
	if w := create(`{"cost":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := create(`{"id":50,"requirementName":"KTP","issuingBody":"Dukcapil","cost":0}`); w.Code != http.StatusCreated ||
		decodeJSON(t, w)["id"] == 50.0 {
		t.Fatalf("first: %d %s", w.Code, w.Body.String())
	}
	create(`{"requirementName":"Tes kesehatan","issuingBody":"Klinik","cost":75000}`)
	var mechs []models.Mechanism
	db.Order("id").Find(&mechs)
	if len(mechs) != 2 || mechs[0].SortOrder != 1 || mechs[1].SortOrder != 2 {
		t.Fatalf("sort orders must count up: %+v", mechs)
	}
	db.Model(&mechs[1]).Update("sort_order", 0) // now listed first

	w := stuCall(t, ListMechanisms, http.MethodGet, "/mechanisms", "/mechanisms", "")
	rows := stuArray(t, w)
	if w.Code != http.StatusOK || len(rows) != 2 || rows[0]["requirementName"] != "Tes kesehatan" || rows[0]["sortOrder"] != nil {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}

	put := func(id, body string) *httptest.ResponseRecorder {
		return stuCall(t, UpdateMechanism, http.MethodPut, "/mechanisms/:id", "/mechanisms/"+id, body)
	}
	if w := put("x", `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := put("1", `{"cost":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := put("999", `{}`); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	if w := put(fmt.Sprint(mechs[0].ID), `{"requirementName":"e-KTP","issuingBody":"Disdukcapil","cost":5000,"notes":"asli"}`); w.Code != http.StatusOK {
		t.Fatalf("update: %d", w.Code)
	}
	// Nothing the knowledge base would print as a negative or nameless entry.
	for body, want := range map[string]string{
		`{"requirementName":" ","cost":1}`:   "Nama persyaratan wajib diisi",
		`{"requirementName":"X","cost":-5}`: "Biaya tidak boleh negatif",
	} {
		if w := create(body); w.Code != http.StatusBadRequest || stuErrorText(t, w) != want {
			t.Fatalf("create %s: %d %s", body, w.Code, w.Body.String())
		}
		if w := put(fmt.Sprint(mechs[0].ID), body); w.Code != http.StatusBadRequest || stuErrorText(t, w) != want {
			t.Fatalf("update %s: %d %s", body, w.Code, w.Body.String())
		}
	}
	var got models.Mechanism
	db.First(&got, mechs[0].ID)
	if got.RequirementName != "e-KTP" || got.Cost != 5000 || got.Notes != "asli" || got.SortOrder != 1 {
		t.Fatalf("after update (sort order kept): %+v", got)
	}

	del := func(id string) *httptest.ResponseRecorder {
		return stuCall(t, DeleteMechanism, http.MethodDelete, "/mechanisms/:id", "/mechanisms/"+id, "")
	}
	if w := del("x"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := del(fmt.Sprint(mechs[1].ID)); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}

	for name, tc := range map[string]struct {
		op string
		do func() *httptest.ResponseRecorder
	}{
		"list":   {"query", func() *httptest.ResponseRecorder { return stuCall(t, ListMechanisms, http.MethodGet, "/m", "/m", "") }},
		"create": {"create", func() *httptest.ResponseRecorder { return create(`{"requirementName":"X"}`) }},
		"update": {"update", func() *httptest.ResponseRecorder { return put(fmt.Sprint(mechs[0].ID), `{"requirementName":"X"}`) }},
		"delete": {"delete", func() *httptest.ResponseRecorder { return del(fmt.Sprint(mechs[0].ID)) }},
	} {
		t.Run(name, func(t *testing.T) {
			stuFailWhen(t, db, tc.op, stuOnTable("mechanisms"))
			if w := tc.do(); w.Code != http.StatusInternalServerError {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
}

// ==================== courses.go ====================

func TestStuCoursesCRUD(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UPLOAD_DIR", dir)
	db := newTestDB(t)
	db.Create(&models.CourseCategory{Name: "Mengemudi", QuotaUnit: models.QuotaUnitHours, HoursPerMeeting: 1.5, IsActive: true})
	db.Create(&models.CourseCategory{Name: "Menjahit", QuotaUnit: models.QuotaUnitMeetings, HoursPerMeeting: 1, IsActive: true})

	create := func(body string) *httptest.ResponseRecorder {
		return stuCall(t, CreateCourse, http.MethodPost, "/courses", "/courses", body)
	}
	if w := create(`{"price":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	w := create(`{"id":40,"category":"  Mengemudi ","specifics":"Manual","durationValue":10,"imageName":"../../secret.png"}`)
	course := decodeJSON(t, w)
	if w.Code != http.StatusCreated || course["category"] != "Mengemudi" || course["duration"] != "10 Pertemuan (15 Jam)" ||
		course["imageName"] != "" || course["id"] == 40.0 {
		t.Fatalf("create: %d %v", w.Code, course)
	}
	id := fmt.Sprint(uint(course["id"].(float64)))
	// The landing page and the knowledge base print these as-is.
	for body, want := range map[string]string{
		`{"category":"  ","price":1}`:                   "Kategori wajib diisi",
		`{"category":"Menjahit","price":-500000}`:        "Harga dan biaya pendaftaran tidak boleh negatif",
		`{"category":"Menjahit","registrationFee":-1}`:    "Harga dan biaya pendaftaran tidak boleh negatif",
	} {
		if w := create(body); w.Code != http.StatusBadRequest || stuErrorText(t, w) != want {
			t.Fatalf("create %s: %d %s", body, w.Code, w.Body.String())
		}
		if w := stuCall(t, UpdateCourse, http.MethodPut, "/courses/:id", "/courses/"+id, body); w.Code != http.StatusBadRequest || stuErrorText(t, w) != want {
			t.Fatalf("update %s: %d %s", body, w.Code, w.Body.String())
		}
	}
	// A legacy row with no number keeps the text it was given.
	if w := create(`{"category":"Menjahit","duration":"3 Bulan"}`); w.Code != http.StatusCreated || decodeJSON(t, w)["duration"] != "3 Bulan" {
		t.Fatalf("legacy create: %d %s", w.Code, w.Body.String())
	}
	w = stuCall(t, ListCourses, http.MethodGet, "/courses", "/courses", "")
	if rows := stuArray(t, w); w.Code != http.StatusOK || len(rows) != 2 || rows[0]["category"] != "Mengemudi" {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}

	put := func(id, body string) *httptest.ResponseRecorder {
		return stuCall(t, UpdateCourse, http.MethodPut, "/courses/:id", "/courses/"+id, body)
	}
	if w := put("x", `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := put(id, `{"price":"x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := put("999", `{"category":"Mengemudi"}`); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}

	t.Run("image upload and serving", func(t *testing.T) {
		upload := func(id, field, filename string, content []byte) *httptest.ResponseRecorder {
			body, ct := stuMultipart(t, field, filename, content)
			return stuDo(t, UploadCourseImage, stuReq{method: http.MethodPost, route: "/courses/:id/image",
				path: "/courses/" + id + "/image", body: body, contentType: ct, as: stuManager})
		}
		image := func(id string) *httptest.ResponseRecorder {
			return stuCall(t, GetCourseImage, http.MethodGet, "/courses/:id/image", "/courses/"+id+"/image", "")
		}
		if w := upload("x", "file", "a.png", stuPNG); w.Code != http.StatusBadRequest {
			t.Fatalf("bad id: %d", w.Code)
		}
		if w := upload("999", "file", "a.png", stuPNG); w.Code != http.StatusNotFound {
			t.Fatalf("missing course: %d", w.Code)
		}
		if w := upload(id, "", "", nil); w.Code != http.StatusBadRequest {
			t.Fatalf("no file: %d", w.Code)
		}
		if w := upload(id, "file", "a.png", []byte("not an image at all")); w.Code != http.StatusBadRequest {
			t.Fatalf("unsupported: %d", w.Code)
		}
		// A PDF is a fine handout but not a catalogue photo: refused, and the
		// stored copy removed.
		if w := upload(id, "file", "a.png", stuPDF); w.Code != http.StatusBadRequest || stuErrorText(t, w) != "Gunakan gambar berformat PNG, JPG, atau WebP." {
			t.Fatalf("pdf: %d %s", w.Code, w.Body.String())
		}
		if names := stuDirNames(t, dir); len(names) != 0 {
			t.Fatalf("the refused upload stayed on disk: %v", names)
		}
		if w := image(id); w.Code != http.StatusNotFound {
			t.Fatalf("no image yet: %d", w.Code)
		}
		if w := image("x"); w.Code != http.StatusBadRequest {
			t.Fatalf("bad id: %d", w.Code)
		}

		w := upload(id, "file", "foto.png", stuPNG)
		first := decodeJSON(t, w)["imageName"].(string)
		if w.Code != http.StatusOK || !strings.HasSuffix(first, ".png") {
			t.Fatalf("upload: %d %s", w.Code, w.Body.String())
		}
		w = image(id)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != string(stuPNG) ||
			w.Header().Get("Cache-Control") != "public, max-age=86400" {
			t.Fatalf("serve: %d %v", w.Code, w.Header())
		}
		// A replacement removes the previous file once the row points at the new one.
		second := decodeJSON(t, upload(id, "file", "foto2.png", stuPNG))["imageName"].(string)
		if _, err := os.Stat(filepath.Join(dir, first)); !os.IsNotExist(err) || second == first {
			t.Fatalf("previous image kept: %v", err)
		}
		// A form save cannot reassign or clear the image.
		if w := put(id, `{"category":"Mengemudi","imageName":""}`); w.Code != http.StatusOK || decodeJSON(t, w)["imageName"] != second {
			t.Fatalf("form save touched the image: %d %s", w.Code, w.Body.String())
		}
		// The served type follows the stored extension.
		for ext, mime := range map[string]string{".webp": "image/webp", ".jpg": "image/jpeg"} {
			name := "pic" + ext
			os.WriteFile(filepath.Join(dir, name), []byte("img"), 0o644)
			db.Model(&models.Course{}).Where("id = ?", id).Update("image_name", name)
			if w := image(id); w.Code != http.StatusOK || w.Header().Get("Content-Type") != mime {
				t.Errorf("%s served as %q (%d)", ext, w.Header().Get("Content-Type"), w.Code)
			}
		}
		db.Model(&models.Course{}).Where("id = ?", id).Update("image_name", "vanished.png")
		if w := image(id); w.Code != http.StatusNotFound {
			t.Fatalf("row pointing at a missing file: %d", w.Code)
		}
		t.Run("row update fails", func(t *testing.T) {
			before := len(stuDirNames(t, dir))
			stuFailWhen(t, db, "update", stuOnTable("courses"))
			if w := upload(id, "file", "c.png", stuPNG); w.Code != http.StatusInternalServerError {
				t.Fatalf("got %d", w.Code)
			}
			if after := len(stuDirNames(t, dir)); after != before {
				t.Fatalf("the new file was kept after the failed update (%d -> %d)", before, after)
			}
		})
		db.Model(&models.Course{}).Where("id = ?", id).Update("image_name", second)
	})

	// Moving a course across units is refused while students are enrolled.
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	db.Model(&s).Update("course_id", uint(course["id"].(float64)))
	if w := put(id, `{"category":"Menjahit"}`); w.Code != http.StatusConflict {
		t.Fatalf("unit change with students: %d %s", w.Code, w.Body.String())
	}
	t.Run("enrolment check fails on update", func(t *testing.T) {
		stuFailWhen(t, db, "query", stuOnTable("students"))
		if w := put(id, `{"category":"Menjahit"}`); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
	})
	t.Run("save fails", func(t *testing.T) {
		stuFailWhen(t, db, "update", stuOnTable("courses"))
		if w := put(id, `{"category":"Mengemudi","specifics":"Matic"}`); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
	})

	del := func(id string) *httptest.ResponseRecorder {
		return stuCall(t, DeleteCourse, http.MethodDelete, "/courses/:id", "/courses/"+id, "")
	}
	if w := del("x"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := del(id); w.Code != http.StatusConflict {
		t.Fatalf("delete with students: %d", w.Code)
	}
	t.Run("enrolment check fails on delete", func(t *testing.T) {
		stuFailWhen(t, db, "query", stuOnTable("students"))
		if w := del(id); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
	})
	db.Model(&models.Student{}).Where("id = ?", s.ID).Update("is_active", false)
	db.Create(&models.InstructorCourse{InstructorID: ins.ID, CourseID: uint(course["id"].(float64))})
	t.Run("mapping delete fails", func(t *testing.T) {
		stuFailWhen(t, db, "delete", stuOnTable("instructor_courses"))
		if w := del(id); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
		var n int64
		db.Model(&models.Course{}).Where("id = ?", id).Count(&n)
		if n != 1 {
			t.Fatal("the course went although its mappings could not")
		}
	})
	var img models.Course
	db.First(&img, id)
	if w := del(id); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, img.ImageName)); !os.IsNotExist(err) {
		t.Fatalf("the course image outlived the course: %v", err)
	}
	var maps int64
	db.Model(&models.InstructorCourse{}).Count(&maps)
	if maps != 0 {
		t.Fatalf("%d instructor mappings left", maps)
	}

	stuFailWhen(t, db, "query", stuOnTable("courses"))
	if w := stuCall(t, ListCourses, http.MethodGet, "/courses", "/courses", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed list: %d", w.Code)
	}
}

func TestStuCreateCourseFailure(t *testing.T) {
	db := newTestDB(t)
	stuFailWhen(t, db, "create", stuOnTable("courses"))
	if w := stuCall(t, CreateCourse, http.MethodPost, "/courses", "/courses", `{"category":"Mengemudi"}`); w.Code != http.StatusInternalServerError {
		t.Fatalf("got %d", w.Code)
	}
}

func TestStuRenderLegacyCourseDurationsFailures(t *testing.T) {
	seed := func(t *testing.T) *gorm.DB {
		db := newTestDB(t)
		db.Create(&models.CourseCategory{Name: "Mengemudi", QuotaUnit: models.QuotaUnitHours, HoursPerMeeting: 1, IsActive: true})
		db.Create(&models.Course{Category: "Mengemudi", Duration: "10 Jam", DurationValue: 10})
		db.Create(&models.Course{Category: "Mengemudi", Duration: "8 Bulan", DurationValue: 8})
		db.Create(&models.Course{Category: "Mengemudi", Duration: "6 Pertemuan (6 Jam)", DurationValue: 6})
		return db
	}
	durations := func(db *gorm.DB) string {
		var cs []models.Course
		db.Order("id").Find(&cs)
		out := []string{}
		for _, c := range cs {
			out = append(out, c.Duration)
		}
		return strings.Join(out, " | ")
	}
	t.Run("courses unreadable", func(t *testing.T) {
		db := seed(t)
		stuFailWhen(t, db, "query", stuNth(1, stuOnTable("courses")))
		RenderLegacyCourseDurations()
		if got := durations(db); got != "10 Jam | 8 Bulan | 6 Pertemuan (6 Jam)" {
			t.Fatalf("durations = %s", got)
		}
	})
	t.Run("categories unreadable", func(t *testing.T) {
		db := seed(t)
		stuFailWhen(t, db, "query", stuOnTable("course_categories"))
		RenderLegacyCourseDurations()
		if got := durations(db); got != "10 Jam | 8 Bulan | 6 Pertemuan (6 Jam)" {
			t.Fatalf("a guess was written without the categories: %s", got)
		}
	})
	t.Run("one update fails", func(t *testing.T) {
		db := seed(t)
		stuFailWhen(t, db, "update", stuNth(1, stuOnTable("courses")))
		RenderLegacyCourseDurations()
		if got := durations(db); got != "10 Jam | 8 Pertemuan (8 Jam) | 6 Pertemuan (6 Jam)" {
			t.Fatalf("the rest must still be rendered: %s", got)
		}
	})
}

// ==================== coursecategories.go ====================

func TestStuValidateCourseCategoryLimits(t *testing.T) {
	ok := models.CourseCategory{Name: "Baru", QuotaUnit: models.QuotaUnitMeetings}
	long := strings.Repeat("a", categoryNameLimit+1)
	for name, tc := range map[string]struct {
		mut  func(*models.CourseCategory)
		want string
	}{
		"blank name":         {func(c *models.CourseCategory) { c.Name = "  " }, "Isi nama kategori."},
		"long name":          {func(c *models.CourseCategory) { c.Name = long }, "Nama kategori paling banyak 64 karakter."},
		"long English name":  {func(c *models.CourseCategory) { c.NameEn = long }, "Nama kategori (Inggris) paling banyak 64 karakter."},
		"long tagline":       {func(c *models.CourseCategory) { c.Tagline = strings.Repeat("t", categoryTaglineLimit+1) }, "Tagline paling banyak 160 karakter."},
		"long English line":  {func(c *models.CourseCategory) { c.TaglineEn = strings.Repeat("t", categoryTaglineLimit+1) }, "Tagline paling banyak 160 karakter."},
		"name at the limit":  {func(c *models.CourseCategory) { c.Name = strings.Repeat("é", categoryNameLimit) }, ""},
		"hours over ceiling": {func(c *models.CourseCategory) { c.QuotaUnit, c.HoursPerMeeting = models.QuotaUnitHours, 60 }, "Jam per pertemuan harus lebih dari 0 dan paling banyak 12."},
	} {
		c := ok
		tc.mut(&c)
		if got := validateCourseCategory(c); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestStuCourseCategoryHandlers(t *testing.T) {
	db := newTestDB(t)
	create := func(body string) *httptest.ResponseRecorder {
		return stuCall(t, CreateCourseCategory, http.MethodPost, "/c", "/c", body)
	}
	if w := create(`{"name":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := create(`{"name":"X","icon":"helicopter"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid: %d", w.Code)
	}
	w := create(`{"name":" Otomotif ","icon":"car","isActive":true}`)
	cat := decodeJSON(t, w)
	if w.Code != http.StatusCreated || cat["name"] != "Otomotif" || cat["quotaUnit"] != models.QuotaUnitHours || cat["hoursPerMeeting"] != 1.0 {
		t.Fatalf("create with defaults: %d %v", w.Code, cat)
	}
	id := fmt.Sprint(uint(cat["id"].(float64)))
	create(`{"name":"Las","quotaUnit":"pertemuan","isActive":true}`)

	put := func(id, body string) *httptest.ResponseRecorder {
		return stuCall(t, UpdateCourseCategory, http.MethodPut, "/c/:id", "/c/"+id, body)
	}
	if w := put("x", `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := put("999", `{"name":"Y"}`); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	if w := put(id, `{"name":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	if w := put(id, `{"name":""}`); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid: %d", w.Code)
	}
	if w := put(id, `{"name":"Las"}`); w.Code != http.StatusConflict {
		t.Fatalf("rename onto another category: %d", w.Code)
	}
	// Blank unit and hours keep what is stored; a row whose hours somehow
	// read 0 falls back to one an hour.
	db.Exec("UPDATE course_categories SET hours_per_meeting = 0 WHERE id = ?", id)
	if w := put(id, `{"name":"Otomotif","icon":"car","isActive":true}`); w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	var got models.CourseCategory
	db.First(&got, id)
	if got.QuotaUnit != models.QuotaUnitHours || got.HoursPerMeeting != 1 {
		t.Fatalf("after update: %+v", got)
	}

	if units := quotaUnitByCategory(); units["Otomotif"] != models.QuotaUnitHours || units["Las"] != models.QuotaUnitMeetings {
		t.Fatalf("units by category: %v", units)
	}

	db.Create(&models.Course{Category: "Otomotif", DurationValue: 4, Duration: "4 Pertemuan (4 Jam)"})
	failures := []struct {
		name, op, table, body string
		nth                   int
	}{
		{"enrolment check", "query", "students", `{"name":"Otomotif","quotaUnit":"pertemuan"}`, 0},
		{"row write", "update", "course_categories", `{"name":"Otomotif"}`, 0},
		{"rename cascade", "update", "courses", `{"name":"Otomotif Baru"}`, 1},
		{"duration read", "query", "courses", `{"name":"Otomotif","hoursPerMeeting":2}`, 0},
		{"duration write", "update", "courses", `{"name":"Otomotif","hoursPerMeeting":2}`, 0},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			match := stuOnTable(tc.table)
			if tc.nth > 0 {
				match = stuNth(tc.nth, match)
			}
			stuFailWhen(t, db, tc.op, match)
			if w := put(id, tc.body); w.Code != http.StatusInternalServerError {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
			var now models.CourseCategory
			db.First(&now, id)
			if now.Name != "Otomotif" || now.HoursPerMeeting != 1 {
				t.Fatalf("a failed save half-applied: %+v", now)
			}
		})
	}

	del := func(id string) *httptest.ResponseRecorder {
		return stuCall(t, DeleteCourseCategory, http.MethodDelete, "/c/:id", "/c/"+id, "")
	}
	if w := del("x"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := del("999"); w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	t.Run("course count fails", func(t *testing.T) {
		stuFailWhen(t, db, "query", stuOnTable("courses"))
		if w := del(id); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
	})
	var las models.CourseCategory
	db.Where("name = ?", "Las").First(&las)
	t.Run("delete fails", func(t *testing.T) {
		stuFailWhen(t, db, "delete", stuOnTable("course_categories"))
		if w := del(fmt.Sprint(las.ID)); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
	})
	if w := del(fmt.Sprint(las.ID)); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}

	t.Run("reads fail", func(t *testing.T) {
		stuFailWhen(t, db, "query", stuOnTable("course_categories"))
		if w := stuCall(t, ListCourseCategories, http.MethodGet, "/c", "/c", ""); w.Code != http.StatusInternalServerError {
			t.Fatalf("list: %d", w.Code)
		}
		if units := quotaUnitByCategory(); len(units) != 0 {
			t.Fatalf("units from a failed read: %v", units)
		}
	})
	t.Run("insert fails", func(t *testing.T) {
		stuFailWhen(t, db, "create", stuOnTable("course_categories"))
		if w := create(`{"name":"Baru Lagi"}`); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
	})
}

// An image uploaded while the course form was open survives the form's save.
// The save used to write the image name it had read back, pointing the course
// at the file the upload had just deleted.
func TestStuUpdateCourseKeepsAConcurrentImageUpload(t *testing.T) {
	db := newTestDB(t)
	course := stuSeedCourse(t, db, "Komputer", models.QuotaUnitMeetings)
	db.Model(&models.Course{}).Where("id = ?", course.ID).Update("image_name", "old.png")
	stuBeforeFirstUpdate(t, db, "courses", func(tx *gorm.DB) {
		tx.Exec("UPDATE courses SET image_name = 'new.png' WHERE id = ?", course.ID)
	})
	w := stuCall(t, UpdateCourse, http.MethodPut, "/courses/:id", fmt.Sprintf("/courses/%d", course.ID),
		`{"category":"Komputer","specifics":"Paket baru","price":500000}`)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	var got models.Course
	db.First(&got, course.ID)
	if got.ImageName != "new.png" || got.Specifics != "Paket baru" || got.Price != 500000 {
		t.Fatalf("after the save: %+v", got)
	}
}

// A storage failure is the server's fault: 500 with a generic message, not a
// 400 carrying the filesystem error and its server path.
func TestStuUploadCourseImageStorageFailure(t *testing.T) {
	db := newTestDB(t)
	course := stuSeedCourse(t, db, "Komputer", models.QuotaUnitMeetings)
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UPLOAD_DIR", filepath.Join(blocker, "uploads"))
	body, ct := stuMultipart(t, "file", "foto.png", stuPNG)
	w := stuDo(t, UploadCourseImage, stuReq{method: http.MethodPost, route: "/courses/:id/image",
		path: fmt.Sprintf("/courses/%d/image", course.ID), body: body, contentType: ct, as: stuManager})
	if w.Code != http.StatusInternalServerError || stuErrorText(t, w) != "Gambar belum tersimpan. Coba lagi sebentar lagi." {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}
