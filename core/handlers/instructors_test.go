package handlers

import (
	"testing"

	"handayani-core/models"
)

// The instructor handlers cannot take real-DB tests: they read models.User,
// and AutoMigrate(&User{}) fails on sqlite because users.role is a MySQL enum
// (`near "'employee'": syntax error`). Same constraint CLAUDE.md records for
// Student. So the risk surface is covered through the pure helpers, which is
// where the two consequences that actually matter live — a student's name
// leaking onto the public site, and a grid rendering with holes in it.

// A booked slot's status column holds the STUDENT'S NAME. The default masks
// rather than passes through, so a status word added later cannot leak by
// being unrecognised.
func TestMaskSlotStatusHidesEverythingButTheTwoKnownStates(t *testing.T) {
	if got := maskSlotStatus(slotAvailable); got != slotAvailable {
		t.Errorf("Tersedia was masked to %q", got)
	}
	if got := maskSlotStatus(slotHoliday); got != slotHoliday {
		t.Errorf("Libur was masked to %q", got)
	}
	for _, name := range []string{"Andi S.", "Rina M.", "", "Dipesan", "Booked"} {
		if got := maskSlotStatus(name); got != slotBookedMask {
			t.Errorf("maskSlotStatus(%q) = %q, want %q", name, got, slotBookedMask)
		}
	}
}

// A new instructor starts bookable all week with Sunday off, matching what the
// mock list used to generate — so the merge onto real users did not quietly
// change what an instructor's default availability means.
func TestDefaultScheduleCoversTheWholeGrid(t *testing.T) {
	slots := defaultSchedule()
	if len(slots) != len(scheduleDays)*len(scheduleTimeSlots) {
		t.Fatalf("got %d slots, want %d", len(slots), len(scheduleDays)*len(scheduleTimeSlots))
	}
	for _, s := range slots {
		want := slotAvailable
		if s.Day == "Minggu" {
			want = slotHoliday
		}
		if s.Status != want {
			t.Errorf("%s %s = %q, want %q", s.Day, s.TimeSlot, s.Status, want)
		}
	}
}

// The grid is rendered from the full matrix rather than from the stored rows,
// so an instructor whose rows are incomplete — created before a slot existed,
// or half-written — still gets a complete grid instead of one with gaps.
func TestFullMatrixFillsGapsWithAvailable(t *testing.T) {
	stored := []models.InstructorScheduleSlot{
		{Day: "Senin", TimeSlot: "09.00 - 12.00", Status: "Andi S."},
		{Day: "Minggu", TimeSlot: "13.00 - 15.00", Status: slotHoliday},
		// A blank status is a bad row; it must read as free, not as booked.
		{Day: "Rabu", TimeSlot: "15.00 - 17.00", Status: ""},
	}
	grid := fullMatrix(stored)
	if len(grid) != len(scheduleDays)*len(scheduleTimeSlots) {
		t.Fatalf("got %d cells, want the full matrix", len(grid))
	}

	byKey := map[string]string{}
	for _, cell := range grid {
		byKey[cell.Day+"|"+cell.TimeSlot] = cell.Status
	}
	if byKey["Senin|09.00 - 12.00"] != "Andi S." {
		t.Errorf("stored status lost: %q", byKey["Senin|09.00 - 12.00"])
	}
	if byKey["Minggu|13.00 - 15.00"] != slotHoliday {
		t.Errorf("holiday lost: %q", byKey["Minggu|13.00 - 15.00"])
	}
	if byKey["Rabu|15.00 - 17.00"] != slotAvailable {
		t.Errorf("blank status became %q, want Tersedia", byKey["Rabu|15.00 - 17.00"])
	}
	if byKey["Jumat|13.00 - 15.00"] != slotAvailable {
		t.Errorf("unstored cell became %q, want Tersedia", byKey["Jumat|13.00 - 15.00"])
	}
	// A gap on Sunday takes Sunday's default, the same one a new instructor
	// starts with — not "Tersedia", which would publish an instructor with no
	// stored rows as bookable on their day off.
	if byKey["Minggu|09.00 - 12.00"] != slotHoliday {
		t.Errorf("unstored Sunday cell became %q, want Libur", byKey["Minggu|09.00 - 12.00"])
	}
}

// A stale client must not be able to store cells the grid will never render;
// fullMatrix would drop them on read, leaving rows nobody can see or edit.
func TestFullMatrixIgnoresSlotsOutsideTheGrid(t *testing.T) {
	grid := fullMatrix([]models.InstructorScheduleSlot{
		{Day: "Hari Raya", TimeSlot: "23.00 - 23.30", Status: "Seseorang"},
	})
	for _, cell := range grid {
		if cell.Status != slotAvailable && cell.Status != slotHoliday {
			t.Fatalf("an off-grid slot reached the grid as %q", cell.Status)
		}
	}
}

// Creating an instructor mints a login, so a create without credentials must
// be refused rather than producing an account nobody can sign in to.
func TestValidateInstructorInputRequiresCredentialsOnCreate(t *testing.T) {
	if msg := validateInstructorInput(instructorInput{Name: "Pak Budi"}, true); msg == "" {
		t.Error("create was accepted with no username or password")
	}
	ok := instructorInput{Name: "Pak Budi", Username: "budi", Password: "rahasia"}
	if msg := validateInstructorInput(ok, true); msg != "" {
		t.Errorf("a complete create was rejected: %s", msg)
	}
	if msg := validateInstructorInput(instructorInput{
		Name: "Pak Budi", Username: "pak budi", Password: "rahasia",
	}, true); msg == "" {
		t.Error("a username with a space was accepted")
	}
	if msg := validateInstructorInput(instructorInput{
		Name: "Pak Budi", Username: "budi", Password: "123",
	}, true); msg == "" {
		t.Error("a 3-character password was accepted")
	}
}

// On update the form is never sent the current password, so blank has to mean
// "leave it alone" — the same convention the WAHA and AI settings screens use.
// Treating empty as a change would reset the password every time somebody
// fixed a typo in a name.
func TestValidateInstructorInputAllowsABlankPasswordOnUpdate(t *testing.T) {
	in := instructorInput{Name: "Pak Budi"}
	if msg := validateInstructorInput(in, false); msg != "" {
		t.Errorf("a blank password was rejected on update: %s", msg)
	}
	// A supplied one is still held to the minimum.
	in.Password = "123"
	if msg := validateInstructorInput(in, false); msg == "" {
		t.Error("a short replacement password was accepted")
	}
}

func TestValidateInstructorInputRejectsNonsenseAge(t *testing.T) {
	for _, age := range []int{-1, 200} {
		in := instructorInput{Name: "Pak Budi", Username: "budi", Password: "rahasia", Age: age}
		if msg := validateInstructorInput(in, true); msg == "" {
			t.Errorf("age %d was accepted", age)
		}
	}
}
