package handlers

// Small shared validators for the payroll handlers. Payroll models store
// enum-like fields as varchar, so membership is validated here in the app layer.

import (
	"time"

	"handayani-core/database"
	"handayani-core/models"
)

func isOneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// payrollUserExists reports whether id names a user. The payroll tables carry
// a bare user_id with no foreign key, so a row written for an id that is not a
// user is paid to nobody and shows on nobody's record.
func payrollUserExists(id uint) (bool, error) {
	if id == 0 {
		return false, nil
	}
	var n int64
	err := database.DB.Model(&models.User{}).Where("id = ?", id).Count(&n).Error
	return n > 0, err
}

// validEffectiveRange reports whether an effective-dated row's end, when it
// has one, is not before its start. A row ending before it starts is in force
// on no day at all, which no reader of the table expects.
func validEffectiveRange(from, to *time.Time) bool {
	return from == nil || to == nil || !to.Before(*from)
}

var (
	validPph21Category = []string{"pegawai_tetap", "bukan_pegawai", "pegawai_tidak_tetap"}
	validEmploymentTyp = []string{"permanent", "contract", "freelance"}
	validPayBasis      = []string{"monthly_fixed", "per_session", "per_hour"}
	validComponentType = []string{"earning", "deduction"}
	validDefaultCalc   = []string{"fixed", "manual"}
)
