package handlers

// Decision logic for curriculum, meeting numbering, feedback and the welcome
// template.
//
// Pure by design, like sessionrules.go and quotarules.go: a rule free of the
// database is tested by plain table cases, without building one.

import (
	"errors"
	"strings"
	"unicode/utf8"

	"handayani-core/models"
)

// maxRating is the top of the student's 1-5 scale.
const maxRating = 5

// NextMeetingNumber returns the 1-based ordinal for a student's next session,
// given how many they have already completed.
//
// The result is persisted on the session rather than recomputed on read: a
// derived count silently renumbers a student's entire history the moment a
// manager corrects or force-closes one old session, including the "Pertemuan
// ke-3" they already screenshotted.
func NextMeetingNumber(priorClosedCount int) int {
	if priorClosedCount < 0 {
		return 1
	}
	return priorClosedCount + 1
}

// SelectMaterialForMeeting picks the curriculum item for meeting number n.
//
// Returns nil when the course has no curriculum at all (the personalized
// courses — driving, the children's class — which is the whole mechanism for
// them, there is no separate flag) or when the curriculum is shorter than the
// meeting count. Callers fall back to the instructor's free-text material note.
//
// Inactive items are skipped rather than shifting the numbering, so retiring one
// material does not renumber every lesson after it.
func SelectMaterialForMeeting(materials []models.CourseMaterial, meetingNumber int) *models.CourseMaterial {
	if meetingNumber < 1 {
		return nil
	}
	for i := range materials {
		if !materials[i].IsActive {
			continue
		}
		if materials[i].SortOrder == meetingNumber {
			return &materials[i]
		}
	}
	return nil
}

// RemainingMaterials returns the still-unreached curriculum items, in order —
// the "preread sisa" list the student can optionally read ahead through.
//
// Strictly greater than: the current meeting's material is shown separately as
// what is coming next, so repeating it in the read-ahead list would be noise.
func RemainingMaterials(materials []models.CourseMaterial, meetingNumber int) []models.CourseMaterial {
	out := make([]models.CourseMaterial, 0, len(materials))
	for _, m := range materials {
		if m.IsActive && m.SortOrder > meetingNumber {
			out = append(out, m)
		}
	}
	return out
}

// ErrInvalidRating rejects a rating outside the 1-5 scale the student is shown.
var ErrInvalidRating = errors.New("Pilih penilaian dari 1 sampai 5.")

// ValidateRating checks a student's session rating.
func ValidateRating(rating int) error {
	if rating < 1 || rating > maxRating {
		return ErrInvalidRating
	}
	return nil
}

// MaxFeedbackCommentRunes bounds a student's comment. It is written by an
// anonymous-but-unlocked page, stored as text and relayed to the instructor
// over WhatsApp, so an unbounded one could fill the table or produce a message
// WAHA rejects and the queue retries.
const MaxFeedbackCommentRunes = 1000

// ErrFeedbackCommentTooLong rejects a comment past MaxFeedbackCommentRunes.
var ErrFeedbackCommentTooLong = errors.New("Komentar paling banyak 1.000 karakter. Persingkat komentarnya, lalu kirim lagi.")

// ValidateFeedbackComment checks the length of a student's comment.
func ValidateFeedbackComment(comment string) error {
	if utf8.RuneCountInString(comment) > MaxFeedbackCommentRunes {
		return ErrFeedbackCommentTooLong
	}
	return nil
}

// CanStudentOpenSession reports why a student may not open their own session,
// or nil when they may.
//
// This is the student-initiated path only. It deliberately does NOT enforce one
// open session per instructor — that is the uniq_open_session_per_instructor
// index's job, and the handler translates its duplicate-key error into a
// message about the instructor being busy. Checking it here too would only
// duplicate a guarantee the database already makes.
func CanStudentOpenSession(isActive bool, remainingQuotaHours float64, hasOpenForStudent bool) error {
	switch {
	case !isActive:
		return errors.New("Akun Anda sudah tidak aktif. Hubungi kantor YPA Handayani untuk mengaktifkannya lagi.")
	case remainingQuotaHours <= 0:
		return errors.New("Kuota Anda sudah habis. Hubungi kantor YPA Handayani untuk menambah kuota.")
	case hasOpenForStudent:
		return errors.New("Sesi Anda sudah berjalan. Anda tidak perlu memulainya lagi.")
	}
	return nil
}

// WelcomeVars are the substitutions available in the welcome template.
type WelcomeVars struct {
	Nama       string
	Kursus     string
	Instruktur string
	Link       string
}

// RenderWelcomeTemplate substitutes {nama}, {kursus}, {instruktur} and {link}
// into a manager-authored template.
//
// Unknown tokens are left untouched on purpose: a typo in the template must
// degrade to one odd-looking word, not silence the welcome message entirely.
func RenderWelcomeTemplate(tmpl string, v WelcomeVars) string {
	return strings.NewReplacer(
		"{nama}", v.Nama,
		"{kursus}", v.Kursus,
		"{instruktur}", v.Instruktur,
		"{link}", v.Link,
	).Replace(tmpl)
}
