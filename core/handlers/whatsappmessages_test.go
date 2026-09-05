package handlers

import (
	"strings"
	"testing"
)

func TestNormalizePhoneQuery(t *testing.T) {
	cases := []struct{ in, want string }{
		{"0853-9794-8301", "628539794830" + "1"},
		{"0853 9794 8301", "6285397948301"},
		{"+62 853 9794 8301", "6285397948301"},
		{"6285397948301", "6285397948301"},
		// A bare fragment is left alone so searching the middle of a number works.
		{"97948", "97948"},
		{"", ""},
		{"abc", ""},
	}
	for _, tc := range cases {
		if got := normalizePhoneQuery(tc.in); got != tc.want {
			t.Errorf("normalizePhoneQuery(%q) = %q want %q", tc.in, got, tc.want)
		}
	}
}

// A leading-zero local number must find the row stored in 62 form.
func TestNormalizePhoneQueryMatchesStoredForm(t *testing.T) {
	stored := "6285397948301"
	frag := normalizePhoneQuery("085397948301")
	if len(frag) == 0 || stored[:len(frag)] != frag {
		t.Fatalf("%q is not a prefix of %q", frag, stored)
	}
}

func params(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestParseMessageFilterDefaults(t *testing.T) {
	f := parseMessageFilter(params(nil))
	if f.Limit != messagePageDefault {
		t.Errorf("limit = %d", f.Limit)
	}
	if f.Phone != "" || f.Direction != "" || f.Status != "" || f.Context != "" || f.Before != 0 {
		t.Errorf("unexpected non-zero filter: %+v", f)
	}
}

func TestParseMessageFilterHonoursKnownValues(t *testing.T) {
	f := parseMessageFilter(params(map[string]string{
		"phone": "0853-9794", "direction": "INBOUND", "status": "Failed",
		"context": "chatbot", "q": "  halo  ", "before": "120",
	}))
	if f.Phone != "628539794" {
		t.Errorf("phone = %q", f.Phone)
	}
	if f.Direction != "inbound" || f.Status != "failed" {
		t.Errorf("case folding failed: %+v", f)
	}
	if f.Context != "chatbot" || f.Query != "halo" || f.Before != 120 {
		t.Errorf("filter = %+v", f)
	}
}

// An unknown direction or status must mean "no filter", not "match nothing" —
// otherwise a typo silently empties the table.
func TestParseMessageFilterIgnoresUnknownEnums(t *testing.T) {
	f := parseMessageFilter(params(map[string]string{"direction": "sideways", "status": "exploded"}))
	if f.Direction != "" || f.Status != "" {
		t.Fatalf("unknown values were honoured: %+v", f)
	}
}

func TestParseMessageFilterClampsLimit(t *testing.T) {
	if f := parseMessageFilter(params(map[string]string{"limit": "9999"})); f.Limit != messagePageMax {
		t.Errorf("limit = %d want %d", f.Limit, messagePageMax)
	}
	if f := parseMessageFilter(params(map[string]string{"limit": "0"})); f.Limit != messagePageDefault {
		t.Errorf("zero limit = %d", f.Limit)
	}
	if f := parseMessageFilter(params(map[string]string{"limit": "junk"})); f.Limit != messagePageDefault {
		t.Errorf("junk limit = %d", f.Limit)
	}
	if f := parseMessageFilter(params(map[string]string{"limit": "10"})); f.Limit != 10 {
		t.Errorf("limit = %d", f.Limit)
	}
}

func TestParseMessageFilterRejectsOverlongContext(t *testing.T) {
	// Derived from the limit rather than hardcoded: the column was widened
	// from 16 to 32 to fit "feedback_received", which silently turned this
	// test's old fixture into a perfectly valid value.
	overlong := strings.Repeat("x", messageContextLimit+1)
	f := parseMessageFilter(params(map[string]string{"context": overlong}))
	if f.Context != "" {
		t.Fatalf("a %d-char context exceeds the %d-char column and must be dropped, got %q",
			len(overlong), messageContextLimit, f.Context)
	}
	// Exactly at the limit is storable, so it must survive.
	atLimit := strings.Repeat("x", messageContextLimit)
	if got := parseMessageFilter(params(map[string]string{"context": atLimit})).Context; got != atLimit {
		t.Fatalf("a context exactly at the limit should be kept, got %q", got)
	}
}

// One search box feeds two columns: digits match phone_number, the raw text
// matches contact_name. Normalising alone made a name search filter nothing,
// because a name strips to no digits and the clause was then skipped entirely.
func TestParseMessageFilterKeepsBothPhoneForms(t *testing.T) {
	byName := parseMessageFilter(func(k string) string {
		if k == "phone" {
			return "Aulia"
		}
		return ""
	})
	if byName.Phone != "" {
		t.Errorf("a name has no digits, Phone = %q", byName.Phone)
	}
	if byName.Contact != "Aulia" {
		t.Errorf("the raw term must survive for the name match, Contact = %q", byName.Contact)
	}

	byNumber := parseMessageFilter(func(k string) string {
		if k == "phone" {
			return "0812-3456"
		}
		return ""
	})
	if byNumber.Phone != "628123456" {
		t.Errorf("digits should normalise to the 62 form, got %q", byNumber.Phone)
	}
	if byNumber.Contact != "0812-3456" {
		t.Errorf("the raw term should be preserved, got %q", byNumber.Contact)
	}
}

func TestParseMessageFilterContactType(t *testing.T) {
	f := parseMessageFilter(func(k string) string {
		if k == "contactType" {
			return "  Instructor  "
		}
		return ""
	})
	if f.ContactType != "instructor" {
		t.Errorf("contactType should be trimmed and lowered, got %q", f.ContactType)
	}
	// Over-long values are dropped rather than sent at a size:12 column.
	long := parseMessageFilter(func(k string) string {
		if k == "contactType" {
			return "aaaaaaaaaaaaaaaaaaaa"
		}
		return ""
	})
	if long.ContactType != "" {
		t.Errorf("an over-long contactType should be ignored, got %q", long.ContactType)
	}
}
