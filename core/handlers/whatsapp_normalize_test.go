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
