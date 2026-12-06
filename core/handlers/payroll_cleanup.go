package handlers

import (
	"handayani-core/models"

	"gorm.io/gorm"
)

// deletePayrollRows removes a user's payroll master data: their profile (bank
// account, NPWP, BPJS numbers), compensation history and component
// assignments. The payroll tables carry no foreign key to users, so deleting
// an account left all of it behind, and GET /api/payroll/employees went on
// listing the profile as active for a person who no longer exists. Both ways
// of deleting an account (DeleteEmployee and deleteInstructorAccount) call it
// inside their transaction, so the account and its payroll go together.
func deletePayrollRows(tx *gorm.DB, userID uint) error {
	for _, model := range []interface{}{
		&models.EmployeeComponent{}, &models.EmployeeCompensation{}, &models.EmployeeProfile{},
	} {
		if err := tx.Where("user_id = ?", userID).Delete(model).Error; err != nil {
			return err
		}
	}
	return nil
}
