package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"
)

// The material an instructor plans for a lesson must come from the
// student's own course's active curriculum, 0 clears it, and the note fits
// its varchar(500) column.
func TestPass26LessonMaterialMustBeTheStudentsOwn(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	mine := stuSeedCourse(t, db, "Mengemudi", models.QuotaUnitHours)
	theirs := stuSeedCourse(t, db, "Menjahit", models.QuotaUnitMeetings)
	db.Model(&models.Student{}).Where("id = ?", s.ID).Update("course_id", mine.ID)
	own := stuSeedCurriculum(t, db, mine.ID, "Dasar", "Parkir")
	other := stuSeedCurriculum(t, db, theirs.ID, "Pola")
	retired := stuSeedCurriculum(t, db, mine.ID, "Lama")
	db.Model(&models.CourseMaterial{}).Where("id = ?", retired[0].ID).Update("is_active", false)
	p := stuSeedPlan(t, db, s.ID, ins.ID, 1, "09:00", "10:00", "planned")

	put := func(body string) (int, string) {
		w := callHandler(t, UpdateLearningPlan, http.MethodPut, "/plans/:id", fmt.Sprintf("/plans/%d", p.ID), body, stuAs(ins.ID))
		msg := ""
		if w.Code != http.StatusOK {
			msg = stuErrorText(t, w)
		}
		return w.Code, msg
	}

	for name, id := range map[string]uint{
		"another course's material": other[0].ID,
		"a retired material":        retired[0].ID,
		"a material that is gone":   99999,
	} {
		if code, msg := put(fmt.Sprintf(`{"material_id":%d}`, id)); code != http.StatusBadRequest || !strings.Contains(msg, "bukan bagian dari kursus") {
			t.Errorf("%s: %d %q", name, code, msg)
		}
	}
	if got := stuPlan(t, db, p.ID); got.MaterialID != nil {
		t.Fatalf("a refused material was stored: %d", *got.MaterialID)
	}

	if code, msg := put(fmt.Sprintf(`{"material_id":%d}`, own[1].ID)); code != http.StatusOK {
		t.Fatalf("the student's own material: %d %q", code, msg)
	}
	if got := stuPlan(t, db, p.ID); got.MaterialID == nil || *got.MaterialID != own[1].ID {
		t.Fatalf("own material not stored: %+v", got.MaterialID)
	}
	if code, msg := put(`{"material_id":0}`); code != http.StatusOK {
		t.Fatalf("clearing: %d %q", code, msg)
	}
	if got := stuPlan(t, db, p.ID); got.MaterialID != nil {
		t.Fatalf("material not cleared: %d", *got.MaterialID)
	}

	if code, msg := put(`{"material_note":"` + strings.Repeat("é", 501) + `"}`); code != http.StatusBadRequest || !strings.Contains(msg, "paling banyak 500 karakter") {
		t.Errorf("a 501-character note: %d %q", code, msg)
	}
	if code, msg := put(`{"material_note":"  ` + strings.Repeat("é", 500) + `  "}`); code != http.StatusOK {
		t.Errorf("a 500-character note with spaces around it: %d %q", code, msg)
	}
	if got := stuPlan(t, db, p.ID); got.MaterialNote != strings.Repeat("é", 500) {
		t.Errorf("note stored untrimmed or not at all (%d characters)", len([]rune(got.MaterialNote)))
	}
}
