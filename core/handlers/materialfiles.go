package handlers

// Pre-read file storage: upload, stream, delete.
//
// Files live on disk under UPLOAD_DIR, never in the database, and are ALWAYS
// served through a gated handler — never a static route. Two audiences read
// them (staff over JWT, students over the unlock cookie) and each gets its own
// authorisation check before reaching streamMaterialFile below.

import (
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	// maxUploadBytes caps a single pre-read file. Handouts are a page or two of
	// PDF; anything larger is a mistake, and the cap is enforced before the body
	// is read rather than checked afterwards.
	maxUploadBytes = 10 << 20 // 10 MB
	// sniffLen is what http.DetectContentType actually inspects.
	sniffLen = 512
)

// allowedUploadTypes maps a sniffed MIME type to the extension it is stored
// with. An allowlist, and the extension comes from THIS map rather than from the
// upload, so a file called "notes.pdf.exe" cannot land on disk executable.
var allowedUploadTypes = map[string]string{
	"application/pdf": ".pdf",
	"image/png":       ".png",
	"image/jpeg":      ".jpg",
	"image/webp":      ".webp",
}

// AllowedUploadExt returns the storage extension for a sniffed MIME type.
//
// http.DetectContentType appends parameters to some types (e.g.
// "text/plain; charset=utf-8"), so callers must pass the bare type.
func AllowedUploadExt(mimeType string) (string, bool) {
	ext, ok := allowedUploadTypes[mimeType]
	return ext, ok
}

// uploadDir is where pre-read files are written. Defaults to ./uploads for a
// host run; compose sets /data/uploads backed by the core-uploads volume, so a
// rebuild does not destroy uploaded handouts.
func uploadDir() string {
	if dir := os.Getenv("UPLOAD_DIR"); dir != "" {
		return dir
	}
	return "uploads"
}

// storeUpload sniffs, validates and writes one uploaded file, returning the
// generated on-disk name and the detected MIME type.
//
// Writes to a temporary file and renames it into place, so an aborted upload
// cannot leave a truncated file that looks complete to a later reader.
func storeUpload(fh *multipart.FileHeader) (string, string, error) {
	src, err := fh.Open()
	if err != nil {
		return "", "", err
	}
	defer src.Close()

	head := make([]byte, sniffLen)
	n, err := io.ReadFull(src, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", "", err
	}
	head = head[:n]

	// Sniff the CONTENT, not the filename: an extension is a claim, not a check.
	mimeType := trimMIMEParams(http.DetectContentType(head))
	ext, ok := AllowedUploadExt(mimeType)
	if !ok {
		return "", "", errUnsupportedUpload
	}

	if err := os.MkdirAll(uploadDir(), 0o755); err != nil {
		return "", "", err
	}
	storedName, err := utils.NewStoredFileName(ext)
	if err != nil {
		return "", "", err
	}

	tmp, err := os.CreateTemp(uploadDir(), "upload-*")
	if err != nil {
		return "", "", err
	}
	tmpName := tmp.Name()
	// Best-effort cleanup on every failure path below; a successful rename
	// makes this a no-op.
	defer os.Remove(tmpName)

	if _, err := tmp.Write(head); err != nil {
		tmp.Close()
		return "", "", err
	}
	if _, err := io.Copy(tmp, src); err != nil {
		tmp.Close()
		return "", "", err
	}
	if err := tmp.Close(); err != nil {
		return "", "", err
	}
	if err := os.Rename(tmpName, filepath.Join(uploadDir(), storedName)); err != nil {
		return "", "", err
	}
	return storedName, mimeType, nil
}

// trimMIMEParams strips the "; charset=..." tail DetectContentType adds, so the
// allowlist can be keyed on the bare type.
func trimMIMEParams(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == ';' {
			return s[:i]
		}
	}
	return s
}

var errUnsupportedUpload = &uploadError{"Jenis berkas ini tidak bisa diunggah. Gunakan PDF, PNG, JPG, atau WebP."}

type uploadError struct{ msg string }

func (e *uploadError) Error() string { return e.msg }

// streamMaterialFile sends a stored file to an ALREADY-AUTHORISED caller.
//
// This function performs no authorisation of its own — every caller must have
// established that this reader may see this file before calling it.
func streamMaterialFile(c *gin.Context, file models.MaterialFile) {
	path := filepath.Join(uploadDir(), file.StoredName)
	f, err := os.Open(path)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Berkas tidak ditemukan"})
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Berkas tidak bisa dibuka saat ini. Coba lagi sebentar lagi."})
		return
	}

	// inline, not attachment: a student on a phone should get the PDF in their
	// browser, not a download they then have to find in a file manager.
	c.Header("Content-Disposition", "inline; filename=\""+sanitizeHeaderFilename(file.OriginalName)+"\"")
	// private: these are gated, so no shared cache may keep a copy.
	c.Header("Cache-Control", "private, max-age=86400")
	c.DataFromReader(http.StatusOK, info.Size(), file.MimeType, f, nil)
}

// sanitizeHeaderFilename strips quotes, backslashes and control characters so a
// stored original name cannot break out of the Content-Disposition quoting.
func sanitizeHeaderFilename(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		if r < 0x20 || r == '"' || r == '\\' || r == 0x7f {
			continue
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return "materi"
	}
	return string(out)
}

// maxOriginalNameRunes is MaterialFile.OriginalName's varchar(255).
const maxOriginalNameRunes = 255

// displayFilename is the name shown to students for an uploaded file: the last
// path element whichever separator the browser used, capped to fit the column.
// filepath.Base splits only on the server's own separator, so on the Linux
// container an old browser's "C:\Users\a\materi.pdf" was kept whole, and a
// name over 255 characters failed the insert after the file had been written.
func displayFilename(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if r := []rune(name); len(r) > maxOriginalNameRunes {
		ext := []rune(filepath.Ext(name))
		if len(ext) > 16 {
			ext = nil
		}
		name = string(r[:maxOriginalNameRunes-len(ext)]) + string(ext)
	}
	return name
}

// findMaterialFile loads a file row by its path parameter.
func findMaterialFile(rawID string) (models.MaterialFile, bool) {
	var file models.MaterialFile
	id, ok := parseID(rawID) // never the raw string: see idParam
	if !ok {
		return file, false
	}
	if err := database.DB.First(&file, id).Error; err != nil {
		return file, false
	}
	return file, true
}

// ==================== MANAGER ====================

// AdminUploadMaterialFile attaches a pre-read file to a curriculum item.
func AdminUploadMaterialFile(c *gin.Context) {
	var material models.CourseMaterial
	if err := firstByIDParam(c, &material).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Materi tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}

	// Cap the body BEFORE anything reads it, so an oversized upload is refused
	// at the socket rather than after being buffered to disk.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBytes)

	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih berkas untuk diunggah. Ukurannya paling besar 10 MB."})
		return
	}

	storedName, mimeType, err := storeUpload(fh)
	if err != nil {
		if err == errUnsupportedUpload {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Berkas belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	file := models.MaterialFile{
		MaterialID:   material.ID,
		StoredName:   storedName,
		OriginalName: displayFilename(fh.Filename),
		MimeType:     mimeType,
		SizeBytes:    fh.Size,
	}
	if err := database.DB.Create(&file).Error; err != nil {
		// The row is the index of record; an orphaned blob would be invisible.
		os.Remove(filepath.Join(uploadDir(), storedName))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Berkas belum tersimpan. Coba lagi sebentar lagi."})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "Berkas sudah diunggah.", "data": file})
}

// AdminDeleteMaterialFile removes a pre-read file and its blob.
func AdminDeleteMaterialFile(c *gin.Context) {
	file, ok := findMaterialFile(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Berkas tidak ditemukan"})
		return
	}
	if err := database.DB.Delete(&models.MaterialFile{}, file.ID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Berkas belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	// Row first, blob second: a leftover blob is invisible clutter, whereas a
	// row pointing at a deleted file is a broken link on the student's page.
	os.Remove(filepath.Join(uploadDir(), file.StoredName))
	c.JSON(http.StatusOK, gin.H{"message": "Berkas sudah dihapus."})
}

// ==================== ANY AUTHENTICATED STAFF ====================

// StaffGetMaterialFile streams a pre-read file to any signed-in staff member.
//
// On the plain protected group rather than /api/admin or /api/instructor:
// ManagerMiddleware and InstructorMiddleware each admit exactly one role, so
// neither could serve both audiences.
func StaffGetMaterialFile(c *gin.Context) {
	file, ok := findMaterialFile(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Berkas tidak ditemukan"})
		return
	}
	streamMaterialFile(c, file)
}

// ==================== CURRICULUM CRUD ====================

type materialInput struct {
	CourseID    uint   `json:"course_id"`
	SortOrder   int    `json:"sort_order"`
	Title       string `json:"title" binding:"required"`
	Description string `json:"description"`
	IsActive    *bool  `json:"is_active"`
}

// ListMaterials returns a course's curriculum in order, with its files.
// Readable by any authenticated staff member — instructors plan from it.
func ListMaterials(c *gin.Context) {
	courseID := c.Query("course_id")
	query := database.DB.Preload("Files").Order("sort_order ASC")
	if courseID != "" {
		query = query.Where("course_id = ?", courseID)
	}
	materials := make([]models.CourseMaterial, 0)
	if err := query.Find(&materials).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Materi tidak bisa dimuat. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": materials})
}

// AdminCreateMaterial adds a curriculum item.
func AdminCreateMaterial(c *gin.Context) {
	var in materialInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Isi judul materi."})
		return
	}
	if in.CourseID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih kursus untuk materi ini."})
		return
	}
	// A curriculum item for a course that does not exist never appears
	// anywhere, while its uploaded files still take up disk.
	var course models.Course
	if err := database.DB.Select("id").Where("id = ?", in.CourseID).Limit(1).Find(&course).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Materi belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	if course.ID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kursus tidak ditemukan. Muat ulang halaman, lalu pilih kursus lagi."})
		return
	}

	// Default to the end of the course's list, so adding a material never
	// silently collides with an existing meeting number.
	if in.SortOrder <= 0 {
		var maxOrder *int
		database.DB.Model(&models.CourseMaterial{}).
			Where("course_id = ?", in.CourseID).
			Select("MAX(sort_order)").Scan(&maxOrder)
		if maxOrder != nil {
			in.SortOrder = *maxOrder + 1
		} else {
			in.SortOrder = 1
		}
	}

	active := in.IsActive == nil || *in.IsActive
	material := models.CourseMaterial{
		CourseID:    in.CourseID,
		SortOrder:   in.SortOrder,
		Title:       in.Title,
		Description: in.Description,
		IsActive:    active,
	}
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&material).Error; err != nil {
			return err
		}
		if active {
			return nil
		}
		// CourseMaterial.IsActive carries `default:true`, and GORM inserts
		// that default in place of a false, so an item created inactive
		// used to come out active. Cleared in the same transaction.
		material.IsActive = false
		return tx.Model(&material).Update("is_active", false).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Materi belum tersimpan. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"message": "Materi sudah ditambahkan.", "data": material})
}

// AdminUpdateMaterial edits a curriculum item.
func AdminUpdateMaterial(c *gin.Context) {
	var material models.CourseMaterial
	if err := firstByIDParam(c, &material).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Materi tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	// Title and description are written only when sent. The active switch
	// used to send them as the list had loaded them, so it put back the old
	// wording over an edit another manager had saved in between.
	var in struct {
		SortOrder   int     `json:"sort_order"`
		Title       *string `json:"title"`
		Description *string `json:"description"`
		IsActive    *bool   `json:"is_active"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Data materi tidak terbaca. Muat ulang halaman, lalu coba lagi."})
		return
	}

	updates := map[string]interface{}{}
	if in.Title != nil {
		if strings.TrimSpace(*in.Title) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Isi judul materi."})
			return
		}
		updates["title"] = *in.Title
	}
	if in.Description != nil {
		updates["description"] = *in.Description
	}
	if in.SortOrder > 0 {
		updates["sort_order"] = in.SortOrder
	}
	if in.IsActive != nil {
		updates["is_active"] = *in.IsActive
	}
	if len(updates) > 0 {
		if err := database.DB.Model(&material).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Perubahan materi belum tersimpan. Coba lagi sebentar lagi."})
			return
		}
	}
	database.DB.Preload("Files").First(&material, material.ID)
	c.JSON(http.StatusOK, gin.H{"message": "Materi sudah diperbarui.", "data": material})
}

// AdminDeleteMaterial soft-deletes a curriculum item.
//
// Soft, not hard: student_sessions.material_id points at these rows, and hard
// deletion would blank the material on every past session that taught it.
func AdminDeleteMaterial(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Materi tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
		return
	}
	if err := database.DB.Delete(&models.CourseMaterial{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Materi belum terhapus. Coba lagi sebentar lagi."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Materi sudah dihapus."})
}
