package handlers

import (
	"os"
	"testing"
)

// The gate cookie must not carry Secure over plain HTTP: browsers discard such
// a cookie (localhost excepted), and the failure is silent — the student is
// simply asked for their last 4 digits again on every reload.
func TestCookieSecureFollowsBaseURLScheme(t *testing.T) {
	prev, had := os.LookupEnv("PUBLIC_BASE_URL")
	defer func() {
		if had {
			os.Setenv("PUBLIC_BASE_URL", prev)
		} else {
			os.Unsetenv("PUBLIC_BASE_URL")
		}
	}()

	cases := map[string]bool{
		"https://handayani.example": true,
		"http://localhost:4200":     false,
		"http://192.168.0.10:4200":  false,
		"":                          true, // unset must fail closed
		"handayani.example":         true, // no scheme: assume TLS
	}
	for base, want := range cases {
		os.Setenv("PUBLIC_BASE_URL", base)
		if got := cookieSecure(); got != want {
			t.Errorf("PUBLIC_BASE_URL=%q: cookieSecure() = %v, want %v", base, got, want)
		}
	}
}
