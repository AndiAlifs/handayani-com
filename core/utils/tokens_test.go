package utils

import (
	"strings"
	"testing"
)

func TestNewQRCodeShape(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 500; i++ {
		code, err := NewQRCode()
		if err != nil {
			t.Fatalf("NewQRCode: %v", err)
		}
		if len(code) != 8 {
			t.Fatalf("want 8 chars, got %d (%q)", len(code), code)
		}
		for _, r := range code {
			if !strings.ContainsRune(QRCodeAlphabet, r) {
				t.Fatalf("char %q not in alphabet %q", r, QRCodeAlphabet)
			}
		}
		seen[code] = true
	}
	// Not a strict guarantee, but 500 draws from ~10^12 colliding would mean
	// the generator is not random.
	if len(seen) < 495 {
		t.Fatalf("suspiciously few unique codes: %d/500", len(seen))
	}
}

// Ambiguous glyphs must be absent: instructors read these off a phone screen
// and type them by hand.
func TestQRCodeAlphabetExcludesAmbiguousGlyphs(t *testing.T) {
	for _, r := range "ILOU01" {
		if strings.ContainsRune(QRCodeAlphabet, r) {
			t.Errorf("alphabet must not contain %q", r)
		}
	}
}

func TestNewPublicTokenShape(t *testing.T) {
	tok, err := NewPublicToken()
	if err != nil {
		t.Fatalf("NewPublicToken: %v", err)
	}
	if len(tok) != 22 {
		t.Fatalf("want 22 chars, got %d (%q)", len(tok), tok)
	}
}

func TestNormalizeQRCode(t *testing.T) {
	cases := map[string]string{
		"k7m4rqp2":   "K7M4RQP2",
		" K7M4RQP2 ": "K7M4RQP2",
		"K7M4-RQP2":  "K7M4RQP2",
	}
	for in, want := range cases {
		if got := NormalizeQRCode(in); got != want {
			t.Errorf("NormalizeQRCode(%q) = %q, want %q", in, got, want)
		}
	}
}
