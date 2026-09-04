package utils

import "testing"

func TestMaskName(t *testing.T) {
	cases := map[string]string{
		"Budi Santoso":    "Bud* S******",
		"Budi":            "Bud*",
		"Al":              "Al*",
		"A":               "A*",
		"":                "",
		"Siti Nur Aisyah": "Sit* N** A*****",
	}
	for in, want := range cases {
		if got := MaskName(in); got != want {
			t.Errorf("MaskName(%q) = %q, want %q", in, got, want)
		}
	}
}
