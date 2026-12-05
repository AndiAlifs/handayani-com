package handlers

import (
	"strings"
	"testing"
	"unicode/utf8"

	"handayani-core/models"
)

func TestNextMeetingNumberIsOneBased(t *testing.T) {
	if got := NextMeetingNumber(0); got != 1 {
		t.Fatalf("a student's first session should be meeting 1, got %d", got)
	}
	if got := NextMeetingNumber(7); got != 8 {
		t.Fatalf("after 7 completed sessions the next is 8, got %d", got)
	}
	// A corrupt count must not produce meeting 0 or a negative number on the
	// student's page.
	if got := NextMeetingNumber(-3); got != 1 {
		t.Fatalf("a negative prior count should floor to 1, got %d", got)
	}
}

func curriculum() []models.CourseMaterial {
	return []models.CourseMaterial{
		{SortOrder: 1, Title: "Pengenalan kendaraan", IsActive: true},
		{SortOrder: 2, Title: "Pengereman", IsActive: false}, // retired
		{SortOrder: 3, Title: "Parkir paralel", IsActive: true},
	}
}

func TestSelectMaterialForMeeting(t *testing.T) {
	m := SelectMaterialForMeeting(curriculum(), 1)
	if m == nil || m.Title != "Pengenalan kendaraan" {
		t.Fatalf("meeting 1 should map to sort_order 1, got %+v", m)
	}

	// A retired item is skipped WITHOUT shifting the rest: meeting 3 is still
	// sort_order 3, so retiring one material does not renumber every lesson
	// after it.
	if got := SelectMaterialForMeeting(curriculum(), 2); got != nil {
		t.Fatalf("an inactive material must not be served, got %+v", got)
	}
	m = SelectMaterialForMeeting(curriculum(), 3)
	if m == nil || m.Title != "Parkir paralel" {
		t.Fatalf("meeting 3 should still map to sort_order 3, got %+v", m)
	}

	// Past the end of the curriculum, and the personalized-course case.
	if got := SelectMaterialForMeeting(curriculum(), 9); got != nil {
		t.Fatalf("beyond the curriculum should yield nothing, got %+v", got)
	}
	if got := SelectMaterialForMeeting(nil, 1); got != nil {
		t.Fatalf("a course with no curriculum should yield nothing, got %+v", got)
	}
	if got := SelectMaterialForMeeting(curriculum(), 0); got != nil {
		t.Fatalf("meeting 0 is not a real meeting, got %+v", got)
	}
}

func TestRemainingMaterialsIsStrictlyAhead(t *testing.T) {
	got := RemainingMaterials(curriculum(), 1)
	// Only sort_order 3: 1 is the current meeting (shown separately) and 2 is
	// retired.
	if len(got) != 1 || got[0].Title != "Parkir paralel" {
		t.Fatalf("read-ahead from meeting 1 should be [Parkir paralel], got %+v", got)
	}
	if got := RemainingMaterials(curriculum(), 3); len(got) != 0 {
		t.Fatalf("nothing remains after the last material, got %+v", got)
	}
	// Never nil — the JSON payload should carry [] rather than null.
	if got := RemainingMaterials(nil, 1); got == nil {
		t.Fatal("should return an empty slice, not nil")
	}
}

func TestValidateRating(t *testing.T) {
	for _, r := range []int{1, 3, 5} {
		if err := ValidateRating(r); err != nil {
			t.Fatalf("rating %d should be valid, got %v", r, err)
		}
	}
	for _, r := range []int{0, -1, 6, 100} {
		if err := ValidateRating(r); err == nil {
			t.Fatalf("rating %d should be rejected", r)
		}
	}
}

// The cap counts characters, not bytes: an Indonesian comment with accents or
// emoji must get the same 1000 as a plain-ASCII one.
func TestValidateFeedbackComment(t *testing.T) {
	for _, ok := range []string{"", "Bagus sekali", strings.Repeat("é", MaxFeedbackCommentRunes)} {
		if err := ValidateFeedbackComment(ok); err != nil {
			t.Fatalf("%d-rune comment should be valid, got %v", utf8.RuneCountInString(ok), err)
		}
	}
	if err := ValidateFeedbackComment(strings.Repeat("a", MaxFeedbackCommentRunes+1)); err != ErrFeedbackCommentTooLong {
		t.Fatalf("over the cap: %v", err)
	}
}

func TestCanStudentOpenSession(t *testing.T) {
	if err := CanStudentOpenSession(true, 4, false); err != nil {
		t.Fatalf("an active student with quota and no open session may start: %v", err)
	}
	if err := CanStudentOpenSession(false, 4, false); err == nil {
		t.Fatal("an archived student must not open a session")
	}
	if err := CanStudentOpenSession(true, 0, false); err == nil {
		t.Fatal("a student with no quota left must not open a session")
	}
	if err := CanStudentOpenSession(true, 4, true); err == nil {
		t.Fatal("a student already in a session must not open a second one")
	}
}

func TestRenderWelcomeTemplate(t *testing.T) {
	tmpl := "Selamat datang {nama} pada kursus {kursus}. Saya {instruktur}. Halaman: {link}"
	got := RenderWelcomeTemplate(tmpl, WelcomeVars{
		Nama:       "Andi Setiawan",
		Kursus:     "Manual - Avanza/Xenia",
		Instruktur: "Ratna Sari",
		Link:       "https://example.com/s/tok123",
	})
	want := "Selamat datang Andi Setiawan pada kursus Manual - Avanza/Xenia. " +
		"Saya Ratna Sari. Halaman: https://example.com/s/tok123"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestRenderWelcomeTemplateHandlesMissingCourse(t *testing.T) {
	// A student with no course_id: the token resolves to empty rather than
	// leaving a literal "{kursus}" in a message a real person will read.
	got := RenderWelcomeTemplate("Halo {nama}, kursus {kursus}.", WelcomeVars{Nama: "Budi"})
	if strings.Contains(got, "{kursus}") {
		t.Fatalf("an unset course should substitute to empty, got %q", got)
	}
	if !strings.Contains(got, "Budi") {
		t.Fatalf("the name should still substitute, got %q", got)
	}
}

func TestRenderWelcomeTemplateLeavesUnknownTokens(t *testing.T) {
	// A typo must cost one odd-looking word, not the whole message.
	got := RenderWelcomeTemplate("Halo {nama}, {typo} selamat belajar", WelcomeVars{Nama: "Budi"})
	if !strings.Contains(got, "{typo}") {
		t.Fatalf("an unknown token should be left as-is, got %q", got)
	}
	if !strings.Contains(got, "Halo Budi") {
		t.Fatalf("known tokens should still substitute, got %q", got)
	}
}

func TestAllowedUploadExtIsAnAllowlist(t *testing.T) {
	for mime, want := range map[string]string{
		"application/pdf": ".pdf",
		"image/png":       ".png",
		"image/jpeg":      ".jpg",
		"image/webp":      ".webp",
	} {
		got, ok := AllowedUploadExt(mime)
		if !ok || got != want {
			t.Fatalf("%s should map to %q, got %q ok=%v", mime, want, got, ok)
		}
	}
	// Anything executable or scriptable must be refused, however it was named.
	for _, mime := range []string{
		"application/x-msdownload", "text/html", "application/zip",
		"application/octet-stream", "image/svg+xml", "",
	} {
		if _, ok := AllowedUploadExt(mime); ok {
			t.Fatalf("%q must not be an allowed upload type", mime)
		}
	}
}

func TestTrimMIMEParams(t *testing.T) {
	// DetectContentType appends parameters to some types; the allowlist is
	// keyed on the bare type, so they have to come off first.
	if got := trimMIMEParams("text/plain; charset=utf-8"); got != "text/plain" {
		t.Fatalf("got %q", got)
	}
	if got := trimMIMEParams("application/pdf"); got != "application/pdf" {
		t.Fatalf("got %q", got)
	}
}

func TestSanitizeHeaderFilename(t *testing.T) {
	// A quote or backslash in a stored original name would break out of the
	// Content-Disposition quoting.
	if got := sanitizeHeaderFilename(`ma"teri\.pdf`); got != "materi.pdf" {
		t.Fatalf("got %q", got)
	}
	if got := sanitizeHeaderFilename("rambu\r\n.pdf"); got != "rambu.pdf" {
		t.Fatalf("control characters should be stripped, got %q", got)
	}
	// Never empty: the header needs some filename.
	if got := sanitizeHeaderFilename(`"""`); got != "materi" {
		t.Fatalf("got %q", got)
	}
}

func TestTruncateErrorDetailFitsTheColumn(t *testing.T) {
	// A short message is untouched.
	if got := truncateErrorDetail("boom"); got != "boom" {
		t.Fatalf("got %q", got)
	}
	// WAHA answers a failed send with a multi-kilobyte Puppeteer stack trace.
	// Left whole, Postgres rejects the entire UPDATE and the row stays "pending",
	// so the failure never becomes visible.
	long := strings.Repeat("x", 5000)
	got := truncateErrorDetail(long)
	if len([]rune(got)) > errorDetailLimit {
		t.Fatalf("truncated to %d runes, column holds %d", len([]rune(got)), errorDetailLimit)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("truncation should be marked, got tail %q", got[len(got)-8:])
	}
	// Multi-byte input must not be cut mid-rune.
	multi := strings.Repeat("é", 5000)
	if !utf8.ValidString(truncateErrorDetail(multi)) {
		t.Fatal("truncation produced invalid UTF-8")
	}
}
