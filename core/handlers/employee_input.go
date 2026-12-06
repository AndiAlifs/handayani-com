package handlers

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxFullNameRunes is users.full_name (varchar(255)). A longer name failed on
// Postgres as a bare "Failed to create employee" (or update); sqlite, which
// the handler tests run on, stores it, so nothing caught it.
const maxFullNameRunes = 255

// cleanEmployeeNames trims the username and full name as the Karyawan screen
// does before sending them, so an API call cannot store " budi" (which then
// cannot sign in as "budi"), and checks the full name against its column.
// It returns the cleaned values, or a message for the manager.
func cleanEmployeeNames(username, fullName string) (string, string, string) {
	username = strings.TrimSpace(username)
	fullName = strings.TrimSpace(fullName)
	if utf8.RuneCountInString(fullName) > maxFullNameRunes {
		return "", "", fmt.Sprintf("Nama lengkap paling banyak %d karakter", maxFullNameRunes)
	}
	return username, fullName, ""
}
