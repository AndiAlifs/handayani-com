package models

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The content tables' names are not GORM's pluralisation of the struct name:
// database/migrations/0001_baseline.sql owns their DDL, and the Python service and raw joins
// query them by these exact names. GORM's default would be "student_crms",
// "session_feedbacks", and so on, and every read would miss the real table.
func TestPplTableNamesMatchTheSharedSchema(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		model interface{}
		table string
	}{
		{&Course{}, "courses"},
		{&Mechanism{}, "mechanisms"},
		{&StudentCrm{}, "students_crm"},
		{&Session{}, "sessions"},
		{&SessionFeedback{}, "session_feedback"},
	}
	for _, tc := range cases {
		if err := db.AutoMigrate(tc.model); err != nil {
			t.Fatalf("migrating %T: %v", tc.model, err)
		}
		if !db.Migrator().HasTable(tc.table) {
			t.Errorf("%T was not created as table %q", tc.model, tc.table)
		}
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(tc.model); err != nil {
			t.Fatal(err)
		}
		if stmt.Schema.Table != tc.table {
			t.Errorf("%T maps to %q, want %q", tc.model, stmt.Schema.Table, tc.table)
		}
	}

	// And a row written through the model lands in the named table.
	if err := db.Create(&StudentCrm{Name: "Calon Murid", Phone: "6281200000000"}).Error; err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Raw("SELECT COUNT(*) FROM students_crm WHERE name = ?", "Calon Murid").Scan(&n)
	if n != 1 {
		t.Errorf("students_crm holds %d matching rows, want 1", n)
	}
}
