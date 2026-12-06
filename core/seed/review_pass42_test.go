package seed

import (
	"errors"
	"testing"

	"handayani-core/models"

	"gorm.io/gorm"
)

// The production seeder looked for the username "admin" only. A super admin
// may rename their own account, and after that every restart either refused
// to boot (SEED_ADMIN_PASSWORD removed, as the doc says it may be) or created
// a second super admin "admin" with the old bootstrap password.
func TestPass42FirstAdminRespectsARenamedSuperAdmin(t *testing.T) {
	db := pplSeedDB(t)
	pplLog(t)
	renamed := pplUser(t, db, "andi", "manager")
	if err := db.Model(&renamed).Update("is_super_admin", true).Error; err != nil {
		t.Fatal(err)
	}

	t.Setenv("SEED_ADMIN_PASSWORD", "")
	if err := SeedFirstAdmin(); err != nil {
		t.Fatalf("boot refused with a super admin in place: %v", err)
	}
	t.Setenv("SEED_ADMIN_PASSWORD", "bootstrap-pass")
	if err := SeedFirstAdmin(); err != nil {
		t.Fatal(err)
	}
	if n := pplCount(t, db, &models.User{}); n != 1 {
		t.Fatalf("%d users after seeding, want only the renamed super admin", n)
	}
}

// A failed read is not "no admin": it is reported, and nothing is created.
func TestPass42FirstAdminReadFailureIsAnError(t *testing.T) {
	db := pplSeedDB(t)
	pplLog(t)
	t.Setenv("SEED_ADMIN_PASSWORD", "bootstrap-pass")
	if err := db.Callback().Query().Before("gorm:query").Register("p42_fail_users", func(tx *gorm.DB) {
		if tx.Statement.Table == "users" {
			_ = tx.AddError(errors.New("read refused"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := SeedFirstAdmin(); err == nil {
		t.Fatal("a failed read of users was taken for an empty table")
	}
	_ = db.Callback().Query().Remove("p42_fail_users")
	if n := pplCount(t, db, &models.User{}); n != 0 {
		t.Fatalf("%d users created after a failed read", n)
	}
}
