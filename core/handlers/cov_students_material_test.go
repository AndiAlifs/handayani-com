package handlers

// Pre-read storage and the curriculum CRUD in materialfiles.go: sniffing and
// storing uploads, streaming them to staff, deleting them, and the
// curriculum items they hang off.

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"handayani-core/models"

	"gorm.io/gorm"
)

// stuFileHeader parses a one-file multipart body the way gin's FormFile
// would, returning the header and the form (whose RemoveAll deletes any
// temporary file behind it).
func stuFileHeader(t *testing.T, filename string, content []byte, maxMemory int64) (*multipart.FileHeader, *multipart.Form) {
	t.Helper()
	body, ct := stuMultipart(t, "file", filename, content)
	boundary := strings.TrimPrefix(ct, "multipart/form-data; boundary=")
	form, err := multipart.NewReader(body, boundary).ReadForm(maxMemory)
	if err != nil {
		t.Fatal(err)
	}
	return form.File["file"][0], form
}

func stuDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestStuUploadDirDefault(t *testing.T) {
	t.Setenv("UPLOAD_DIR", "")
	if got := uploadDir(); got != "uploads" {
		t.Fatalf("default upload dir = %q", got)
	}
	t.Setenv("UPLOAD_DIR", "/data/uploads")
	if got := uploadDir(); got != "/data/uploads" {
		t.Fatalf("configured upload dir = %q", got)
	}
}

func TestStuStoreUpload(t *testing.T) {
	t.Run("stores sniffed content under a generated name", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("UPLOAD_DIR", dir)
		fh, _ := stuFileHeader(t, "notes.exe", stuPDF, 1<<20)
		name, mime, err := storeUpload(fh)
		if err != nil || mime != "application/pdf" || !strings.HasSuffix(name, ".pdf") || len(name) != 36 {
			t.Fatalf("stored %q %q %v", name, mime, err)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, name)); !bytes.Equal(got, stuPDF) {
			t.Fatalf("stored bytes: %q", got)
		}
		if names := stuDirNames(t, dir); len(names) != 1 {
			t.Fatalf("leftover temp files: %v", names)
		}
	})
	t.Run("content type outside the allowlist", func(t *testing.T) {
		t.Setenv("UPLOAD_DIR", t.TempDir())
		fh, _ := stuFileHeader(t, "notes.pdf", []byte("just text, whatever the name says"), 1<<20)
		if _, _, err := storeUpload(fh); err != errUnsupportedUpload || err.Error() == "" {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("upload no longer readable", func(t *testing.T) {
		t.Setenv("UPLOAD_DIR", t.TempDir())
		fh, form := stuFileHeader(t, "notes.pdf", stuPDF, 0) // spooled to a temp file
		if err := form.RemoveAll(); err != nil {
			t.Fatal(err)
		}
		if _, _, err := storeUpload(fh); err == nil {
			t.Fatal("a vanished upload was stored")
		}
	})
	t.Run("upload dir cannot be created", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "a-file")
		if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("UPLOAD_DIR", filepath.Join(blocker, "sub"))
		fh, _ := stuFileHeader(t, "notes.pdf", stuPDF, 1<<20)
		if _, _, err := storeUpload(fh); err == nil {
			t.Fatal("stored under a path that cannot be a directory")
		}
	})
	t.Run("no entropy for the stored name", func(t *testing.T) {
		t.Setenv("UPLOAD_DIR", t.TempDir())
		fh, _ := stuFileHeader(t, "notes.pdf", stuPDF, 1<<20)
		stuBreakRand(t, 0)
		if _, _, err := storeUpload(fh); err == nil {
			t.Fatal("stored without a generated name")
		}
	})
	t.Run("final rename fails", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("UPLOAD_DIR", dir)
		fh, _ := stuFileHeader(t, "notes.pdf", stuPDF, 1<<20)
		stuBreakRand(t, -1) // all-zero randomness: the stored name is predictable
		taken := filepath.Join(dir, strings.Repeat("0", 32)+".pdf")
		if err := os.MkdirAll(filepath.Join(taken, "inside"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, _, err := storeUpload(fh); err == nil {
			t.Fatal("renamed onto a directory")
		}
		if names := stuDirNames(t, dir); len(names) != 1 {
			t.Fatalf("the temp file was left behind: %v", names)
		}
	})
}

func stuUpload(t *testing.T, materialID string, field, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	body, ct := stuMultipart(t, field, filename, content)
	return stuDo(t, AdminUploadMaterialFile, stuReq{method: http.MethodPost, route: "/materials/:id/files",
		path: "/materials/" + materialID + "/files", body: body, contentType: ct, as: stuManager})
}

func TestStuAdminUploadMaterialFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UPLOAD_DIR", dir)
	db := newTestDB(t)
	m := stuSeedCurriculum(t, db, 1, "Pengenalan")[0]
	id := fmt.Sprint(m.ID)

	if w := stuUpload(t, "999", "file", "a.pdf", stuPDF); w.Code != http.StatusNotFound {
		t.Fatalf("unknown material: %d", w.Code)
	}
	if w := stuUpload(t, id, "", "", nil); w.Code != http.StatusBadRequest {
		t.Fatalf("no file: %d", w.Code)
	}
	if w := stuUpload(t, id, "file", "a.pdf", []byte("plain text")); w.Code != http.StatusBadRequest ||
		stuErrorText(t, w) != errUnsupportedUpload.Error() {
		t.Fatalf("unsupported: %d %s", w.Code, w.Body.String())
	}
	w := stuUpload(t, id, "file", "../../etc/Bab 1.pdf", stuPDF)
	if w.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	var f models.MaterialFile
	db.Where("material_id = ?", m.ID).First(&f)
	if f.OriginalName != "Bab 1.pdf" || f.MimeType != "application/pdf" || f.SizeBytes != int64(len(stuPDF)) || strings.Contains(f.StoredName, "Bab") {
		t.Fatalf("stored row: %+v", f)
	}
	if _, err := os.Stat(filepath.Join(dir, f.StoredName)); err != nil {
		t.Fatalf("blob missing: %v", err)
	}
	if strings.Contains(w.Body.String(), f.StoredName) {
		t.Fatal("the response exposes the on-disk name")
	}

	t.Run("row insert fails", func(t *testing.T) {
		before := len(stuDirNames(t, dir))
		stuFailWhen(t, db, "create", stuOnTable("material_files"))
		if w := stuUpload(t, id, "file", "b.png", stuPNG); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
		if after := len(stuDirNames(t, dir)); after != before {
			t.Fatalf("the orphaned blob was kept (%d -> %d files)", before, after)
		}
	})
	t.Run("storage fails", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "a-file")
		os.WriteFile(blocker, []byte("x"), 0o644)
		t.Setenv("UPLOAD_DIR", filepath.Join(blocker, "sub"))
		if w := stuUpload(t, id, "file", "c.pdf", stuPDF); w.Code != http.StatusInternalServerError ||
			stuErrorText(t, w) != "Berkas belum tersimpan. Coba lagi sebentar lagi." {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
}

func TestStuMaterialFileReadAndDelete(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UPLOAD_DIR", dir)
	db := newTestDB(t)
	m := stuSeedCurriculum(t, db, 1, "Pengenalan")[0]
	f := models.MaterialFile{MaterialID: m.ID, StoredName: "abc.png", OriginalName: "peta.png", MimeType: "image/png", SizeBytes: 3}
	db.Create(&f)
	os.WriteFile(filepath.Join(dir, "abc.png"), []byte("png"), 0o644)
	missing := models.MaterialFile{MaterialID: m.ID, StoredName: "gone.pdf", OriginalName: "x.pdf", MimeType: "application/pdf"}
	db.Create(&missing)
	staff := func(id string) *httptest.ResponseRecorder {
		return callHandler(t, StaffGetMaterialFile, http.MethodGet, "/files/:id", "/files/"+id, "", stuAs(5))
	}
	del := func(id string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminDeleteMaterialFile, http.MethodDelete, "/files/:id", "/files/"+id, "")
	}

	if w := staff("999"); w.Code != http.StatusNotFound {
		t.Fatalf("unknown file: %d", w.Code)
	}
	if w := staff(fmt.Sprint(missing.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("row without a blob: %d", w.Code)
	}
	w := staff(fmt.Sprint(f.ID))
	if w.Code != http.StatusOK || w.Body.String() != "png" || w.Header().Get("Content-Type") != "image/png" ||
		w.Header().Get("Content-Disposition") != `inline; filename="peta.png"` {
		t.Fatalf("stream: %d %v", w.Code, w.Header())
	}

	if w := del("x"); w.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", w.Code)
	}
	t.Run("row delete fails", func(t *testing.T) {
		stuFailWhen(t, db, "delete", stuOnTable("material_files"))
		if w := del(fmt.Sprint(f.ID)); w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d", w.Code)
		}
		if _, err := os.Stat(filepath.Join(dir, "abc.png")); err != nil {
			t.Fatal("the blob went before its row")
		}
	})
	if w := del(fmt.Sprint(f.ID)); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "abc.png")); !os.IsNotExist(err) {
		t.Fatalf("blob still on disk: %v", err)
	}
	if _, ok := findMaterialFile(fmt.Sprint(f.ID)); ok {
		t.Fatal("row still there")
	}
}

func TestStuMaterialCRUD(t *testing.T) {
	db := newTestDB(t)
	create := func(body string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminCreateMaterial, http.MethodPost, "/materials", "/materials", body)
	}
	if w := create(`{"course_id":1}`); w.Code != http.StatusBadRequest || stuErrorText(t, w) != "Isi judul materi." {
		t.Fatalf("no title: %d %s", w.Code, w.Body.String())
	}
	if w := create(`{"title":"A"}`); w.Code != http.StatusBadRequest || stuErrorText(t, w) != "Pilih kursus untuk materi ini." {
		t.Fatalf("no course: %d %s", w.Code, w.Body.String())
	}
	if w := create(`{"course_id":1,"title":"A"}`); w.Code != http.StatusBadRequest || stuErrorText(t, w) != "Kursus tidak ditemukan. Muat ulang halaman, lalu pilih kursus lagi." {
		t.Fatalf("unknown course: %d %s", w.Code, w.Body.String())
	}
	stuSeedCourse(t, db, "Komputer", models.QuotaUnitMeetings)
	stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	order := func(w *httptest.ResponseRecorder) float64 {
		t.Helper()
		if w.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)["data"].(map[string]interface{})["sort_order"].(float64)
	}
	// Appended at the end of the course's list unless a position is given.
	if got := order(create(`{"course_id":1,"title":"Satu"}`)); got != 1 {
		t.Fatalf("first item order %v", got)
	}
	if got := order(create(`{"course_id":1,"title":"Lima","sort_order":5}`)); got != 5 {
		t.Fatalf("explicit order %v", got)
	}
	if got := order(create(`{"course_id":1,"title":"Enam","is_active":false}`)); got != 6 {
		t.Fatalf("appended order %v", got)
	}
	if got := order(create(`{"course_id":2,"title":"Lain"}`)); got != 1 {
		t.Fatalf("another course's first order %v", got)
	}

	list := func(path string) []interface{} {
		w := callHandler(t, ListMaterials, http.MethodGet, "/materials", path, "", stuAs(5))
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d", w.Code)
		}
		return decodeJSON(t, w)["data"].([]interface{})
	}
	course1 := list("/materials?course_id=1")
	if len(course1) != 3 || len(list("/materials")) != 4 {
		t.Fatalf("lists: %d / %d", len(course1), len(list("/materials")))
	}
	last := course1[2].(map[string]interface{})
	if last["title"] != "Enam" || last["is_active"] != false {
		t.Fatalf("ordered list tail: %v", last)
	}

	var satu models.CourseMaterial
	db.Where("title = ?", "Satu").First(&satu)
	update := func(id, body string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminUpdateMaterial, http.MethodPut, "/materials/:id", "/materials/"+id, body)
	}
	if w := update("999", `{"title":"x"}`); w.Code != http.StatusNotFound {
		t.Fatalf("unknown material: %d", w.Code)
	}
	// A title left out is kept; a title sent blank is refused.
	if w := update(fmt.Sprint(satu.ID), `{"title":"  "}`); w.Code != http.StatusBadRequest {
		t.Fatalf("blank title: %d", w.Code)
	}
	w := update(fmt.Sprint(satu.ID), `{"title":"Satu Baru","description":"d","sort_order":3,"is_active":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	db.First(&satu, satu.ID)
	if satu.Title != "Satu Baru" || satu.Description != "d" || satu.SortOrder != 3 || satu.IsActive {
		t.Fatalf("after update: %+v", satu)
	}
	// No position and no flag: both stay as they are.
	update(fmt.Sprint(satu.ID), `{"title":"Satu Lagi"}`)
	db.First(&satu, satu.ID)
	if satu.Title != "Satu Lagi" || satu.SortOrder != 3 || satu.IsActive {
		t.Fatalf("after partial update: %+v", satu)
	}

	del := func(id string) *httptest.ResponseRecorder {
		return stuAdmin(t, AdminDeleteMaterial, http.MethodDelete, "/materials/:id", "/materials/"+id, "")
	}
	if w := del("x"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := del(fmt.Sprint(satu.ID)); w.Code != http.StatusOK {
		t.Fatalf("delete: %d", w.Code)
	}
	var kept models.CourseMaterial
	if err := db.Unscoped().First(&kept, satu.ID).Error; err != nil || !kept.DeletedAt.Valid {
		t.Fatalf("delete must be soft: %v %+v", err, kept.DeletedAt)
	}

	failures := []struct {
		name, op string
		do       func() *httptest.ResponseRecorder
	}{
		{"list", "query", func() *httptest.ResponseRecorder {
			return callHandler(t, ListMaterials, http.MethodGet, "/materials", "/materials", "", stuAs(5))
		}},
		{"create", "create", func() *httptest.ResponseRecorder { return create(`{"course_id":1,"title":"X","sort_order":9}`) }},
		{"create inactive", "update", func() *httptest.ResponseRecorder {
			return create(`{"course_id":1,"title":"Tersembunyi","sort_order":9,"is_active":false}`)
		}},
		{"update", "update", func() *httptest.ResponseRecorder {
			var row models.CourseMaterial
			db.First(&row)
			return update(fmt.Sprint(row.ID), `{"title":"Y"}`)
		}},
		{"delete", "delete", func() *httptest.ResponseRecorder { return del("1") }},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			var match func(*gorm.DB) bool = stuOnTable("course_materials")
			if tc.op == "query" {
				match = stuNth(1, match)
			}
			stuFailWhen(t, db, tc.op, match)
			if w := tc.do(); w.Code != http.StatusInternalServerError {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
	// The inactive item whose flag could not be cleared was not left behind
	// as an active one.
	var hidden int64
	db.Model(&models.CourseMaterial{}).Where("title = ?", "Tersembunyi").Count(&hidden)
	if hidden != 0 {
		t.Fatalf("a failed inactive create left %d rows", hidden)
	}
}

func TestDisplayFilename(t *testing.T) {
	long := strings.Repeat("a", 300) + ".pdf"
	cases := map[string]string{
		"materi.pdf":                 "materi.pdf",
		`C:\Users\ani\materi 1.pdf`:  "materi 1.pdf",
		"/home/ani/catatan.png":      "catatan.png",
		long:                         strings.Repeat("a", 251) + ".pdf",
		strings.Repeat("é", 260):     strings.Repeat("é", 255),
	}
	for in, want := range cases {
		got := displayFilename(in)
		if got != want {
			t.Errorf("displayFilename(%.20q...) = %.20q... (%d runes), want %d runes", in, got, len([]rune(got)), len([]rune(want)))
		}
	}
}
