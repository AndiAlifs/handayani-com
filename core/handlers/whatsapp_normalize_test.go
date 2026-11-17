package handlers

import "testing"

func TestNormalizeWhatsApp(t *testing.T) {
	cases := []struct{ in, want string }{
		{"081234567890", "6281234567890"},       // local 0-prefix
		{"6281234567890", "6281234567890"},      // already country-coded
		{"+6281234567890", "6281234567890"},     // plus form
		{"0062812345678", "62812345678"},        // international 00 prefix
		{"81234567890", "6281234567890"},        // bare, no prefix
		{"(0812) 3456-7890", "6281234567890"},   // punctuated
		{" 0812 3456 7890 ", "6281234567890"},   // spaced
		{"+62 0812 3456 7890", "6281234567890"}, // country code plus trunk zero
		{"62081234567890", "6281234567890"},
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
	// The @lid form is a linked-device identifier, not a phone number. Its
	// digits must NOT be handed to a contact lookup, or a stored number that
	// happens to equal them would put a real person's name on a stranger's
	// message.
	if got := digitsOnly("204668277932079@lid"); got != "" {
		t.Errorf("an @lid id is not a phone number, got %q", got)
	}
	if got := digitsOnly("@c.us"); got != "" {
		t.Errorf("a suffix with no number should yield empty, got %q", got)
	}
}
