package handlers

import (
	"reflect"
	"testing"
)

// whatsAppLookupVariants must return the two canonical stored forms of a phone
// number so a login lookup matches both admin-created students (stored "62...",
// via normalizeWhatsApp) and seeded students (stored "08..."). Order is fixed:
// the international 62-form first, then the local 0-form.
func TestWhatsAppLookupVariants(t *testing.T) {
	want := []string{"6281234567890", "081234567890"}
	cases := []struct {
		name string
		in   string
	}{
		{"local zero form", "081234567890"},
		{"international 62 form", "6281234567890"},
		{"plus and punctuation", "+62 812-3456-7890"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := whatsAppLookupVariants(c.in)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("whatsAppLookupVariants(%q) = %v, want %v", c.in, got, want)
			}
		})
	}
}
