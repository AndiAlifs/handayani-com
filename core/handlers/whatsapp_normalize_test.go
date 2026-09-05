package handlers

import "testing"

func TestNormalizeWhatsApp(t *testing.T) {
	cases := []struct{ in, want string }{
		{"081234567890", "6281234567890"},     // local 0-prefix
		{"6281234567890", "6281234567890"},    // already country-coded
		{"+6281234567890", "6281234567890"},   // plus form
		{"0062812345678", "62812345678"},      // international 00 prefix
		{"81234567890", "6281234567890"},      // bare, no prefix
		{"(0812) 3456-7890", "6281234567890"}, // punctuated
		{" 0812 3456 7890 ", "6281234567890"}, // spaced
	}
	for _, c := range cases {
		if got := normalizeWhatsApp(c.in); got != c.want {
			t.Errorf("normalizeWhatsApp(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDigitsOnlyStripsChatIDSuffix(t *testing.T) {
	for in, want := range map[string]string{
		"6281234567890@c.us": "6281234567890",
		"6281234567890":      "6281234567890",
		"0812-3456-7890":     "081234567890", // punctuation stripped
		"(0812) 3456 7890":   "081234567890",
	} {
		if got := digitsOnly(in); got != want {
			t.Errorf("digitsOnly(%q) = %q, want %q", in, got, want)
		}
	}
	// The @lid form carries no dialable number, so there is nothing to resolve
	// against and the caller must fall back to "unknown" rather than matching
	// an arbitrary row.
	if got := digitsOnly("204668277932079@lid"); got != "204668277932079" {
		t.Errorf("an @lid id should still yield its digits, got %q", got)
	}
	if got := digitsOnly("@c.us"); got != "" {
		t.Errorf("a suffix with no number should yield empty, got %q", got)
	}
}
