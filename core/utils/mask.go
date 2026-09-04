package utils

import "strings"

// MaskName reveals the first three characters of the first name part and only
// the initial of each part after it: "Budi Santoso" becomes "Bud* S******".
// Enough for a student to recognise their own record on the gate screen, not
// enough for a stranger holding a leaked link to learn whose page it is —
// surnames are the identifying half, so they keep just one character.
func MaskName(name string) string {
	parts := strings.Fields(name)
	out := make([]string, 0, len(parts))
	for i, p := range parts {
		runes := []rune(p)
		keep := 1
		if i == 0 {
			keep = 3
		}
		if len(runes) < keep {
			keep = len(runes)
		}
		// Always at least one asterisk, so a short name is never shown in full.
		hidden := len(runes) - keep
		if hidden < 1 {
			hidden = 1
		}
		out = append(out, string(runes[:keep])+strings.Repeat("*", hidden))
	}
	return strings.Join(out, " ")
}
