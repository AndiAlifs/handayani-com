package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"handayani-core/models"
)

// Both session-open paths now decide on the student as re-read under the row
// lock. The race the lock closes (a substitute and the student both opening a
// session at once) needs two Postgres connections; on the sqlite test
// database the visible part is that a change committed after the handler's
// first read is honoured. stuMeanwhile commits one right after that read.

func TestPass13StudentOpenedSessionHonoursAnArchiveMadeMeanwhile(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	stuMeanwhile(t, db, stuOnTable("students"), func() {
		stuDB().Exec("UPDATE students SET is_active = ? WHERE id = ?", false, s.ID)
	})

	w := stuStartOwn(t, s, stuValidCookie(s))
	if w.Code != http.StatusConflict || !strings.Contains(stuErrorText(t, w), "tidak aktif") {
		t.Fatalf("archived meanwhile: %d %s", w.Code, w.Body.String())
	}
	var n int64
	db.Model(&models.StudentSession{}).Where("student_id = ?", s.ID).Count(&n)
	if n != 0 {
		t.Fatalf("a session was opened for an archived student (%d rows)", n)
	}
}

func TestPass13StudentOpenedSessionGoesToTheCurrentInstructor(t *testing.T) {
	stuPublicEnv(t)
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	other := seedInstructor(t, db, "other")
	s := stuPublicStudent(t, db, "Ani", ins.ID, 10)
	stuMeanwhile(t, db, stuOnTable("students"), func() {
		stuDB().Exec("UPDATE students SET instructor_id = ? WHERE id = ?", other.ID, s.ID)
	})

	if w := stuStartOwn(t, s, stuValidCookie(s)); w.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	var got models.StudentSession
	db.Where("student_id = ?", s.ID).First(&got)
	if got.InstructorID != other.ID || got.AssignedInstructorID == nil || *got.AssignedInstructorID != other.ID {
		t.Fatalf("the session went to the old instructor: %+v", got)
	}
}

// A student moved to another instructor after the scan resolved them: the
// start must now ask for the substitute confirmation, as it would have if the
// move had landed a moment earlier.
func TestPass13InstructorStartAsksForConfirmationAfterAMoveMeanwhile(t *testing.T) {
	db := newTestDB(t)
	ins := seedInstructor(t, db, "ins")
	other := seedInstructor(t, db, "other")
	s := seedStudent(t, db, "Ani", ins.ID, 10)
	stuMeanwhile(t, db, stuOnTable("students"), func() {
		stuDB().Exec("UPDATE students SET instructor_id = ? WHERE id = ?", other.ID, s.ID)
	})

	w := callHandler(t, StartStudentSession, http.MethodPost, "/sessions/start", "/sessions/start",
		fmt.Sprintf(`{"student_id":%d}`, s.ID), stuAs(ins.ID))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "requires_confirmation") {
		t.Fatalf("moved meanwhile: %d %s", w.Code, w.Body.String())
	}
	var n int64
	db.Model(&models.StudentSession{}).Where("student_id = ?", s.ID).Count(&n)
	if n != 0 {
		t.Fatalf("a session was opened without the substitute confirmation (%d rows)", n)
	}
}
