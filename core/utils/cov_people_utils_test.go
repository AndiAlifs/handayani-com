package utils

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// pplFailingReader stands in for crypto/rand.Reader: it serves `ok` zero
// bytes, then fails every read after that.
type pplFailingReader struct{ ok int }

func (r *pplFailingReader) Read(p []byte) (int, error) {
	if r.ok <= 0 {
		return 0, errors.New("entropy source unavailable")
	}
	n := len(p)
	if n > r.ok {
		n = r.ok
	}
	for i := 0; i < n; i++ {
		p[i] = 0
	}
	r.ok -= n
	return n, nil
}

// pplWithRandReader swaps crypto/rand.Reader for the duration of a test.
func pplWithRandReader(t *testing.T, r *pplFailingReader) {
	t.Helper()
	prev := rand.Reader
	rand.Reader = r
	t.Cleanup(func() { rand.Reader = prev })
}

// Known distances: the same point is 0 m apart, and one degree of latitude is
// about 111.2 km on the 6371 km sphere the formula uses.
func TestPplCalculateDistance(t *testing.T) {
	if d := CalculateDistance(-3.98929160, 122.50396530, -3.98929160, 122.50396530); d != 0 {
		t.Errorf("same point = %v m, want 0", d)
	}
	d := CalculateDistance(0, 0, 1, 0)
	want := 6371000 * math.Pi / 180
	if math.Abs(d-want) > 0.001 {
		t.Errorf("one degree of latitude = %v m, want %v", d, want)
	}
	// Symmetric: the office-to-employee distance equals the reverse.
	a := CalculateDistance(-3.989, 122.503, -3.974, 122.514)
	b := CalculateDistance(-3.974, 122.514, -3.989, 122.503)
	if math.Abs(a-b) > 1e-9 || a < 1000 || a > 3000 {
		t.Errorf("Kendari offices are %v / %v m apart, want ~2 km both ways", a, b)
	}
}

// A failing entropy source must surface as an error, never as a weak or empty
// token or file name.
func TestPplTokenGeneratorsReportEntropyFailure(t *testing.T) {
	pplWithRandReader(t, &pplFailingReader{ok: 0})
	if code, err := NewQRCode(); err == nil || code != "" {
		t.Errorf("NewQRCode = %q, %v; want an error and no code", code, err)
	}
	if tok, err := NewPublicToken(); err == nil || tok != "" {
		t.Errorf("NewPublicToken = %q, %v; want an error and no token", tok, err)
	}
	if name, err := NewStoredFileName(".pdf"); err == nil || name != "" {
		t.Errorf("NewStoredFileName = %q, %v; want an error and no name", name, err)
	}
}

// The stored name is 32 random hex characters plus the caller's extension:
// nothing from the uploader's filename reaches the path.
func TestPplNewStoredFileNameShape(t *testing.T) {
	name, err := NewStoredFileName(".pdf")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}\.pdf$`).MatchString(name) {
		t.Errorf("stored name %q is not 32 hex chars + .pdf", name)
	}
	other, _ := NewStoredFileName(".pdf")
	if other == name {
		t.Error("two stored names collided")
	}
}

// A full bucket map (more than 10000 IPs) triggers the sweep of expired
// windows. The sweep itself only frees memory, which a test cannot see; what
// it must not do is disturb budgets: a live window keeps its count while the
// map is that large, and after the minute every client starts afresh.
func TestPplRateLimitSweepsExpiredBuckets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	clock := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	prev := rateLimitNow
	rateLimitNow = func() time.Time { return clock }
	t.Cleanup(func() { rateLimitNow = prev })

	h := RateLimit(1)
	hit := func(ip string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
		c.Request.RemoteAddr = ip + ":1"
		h(c)
		if c.IsAborted() {
			return w.Code
		}
		return http.StatusOK
	}

	// The first client spends its budget.
	if code := hit("10.9.9.9"); code != http.StatusOK {
		t.Fatalf("first request: %d", code)
	}
	if code := hit("10.9.9.9"); code != http.StatusTooManyRequests {
		t.Fatalf("over budget: %d, want 429", code)
	}

	// Fill the map past the sweep threshold, still inside the same minute:
	// nothing is old enough to sweep yet.
	for i := 0; i < 10000; i++ {
		hit(fmt.Sprintf("10.%d.%d.%d", i/65536, (i/256)%256, i%256))
	}
	if code := hit("10.9.9.9"); code != http.StatusTooManyRequests {
		t.Fatalf("budget was reset inside its window: %d", code)
	}

	// A minute later every window has expired; the next request sweeps them,
	// and the original client gets a fresh budget.
	clock = clock.Add(time.Minute)
	if code := hit("172.16.0.1"); code != http.StatusOK {
		t.Fatalf("new client after the minute: %d", code)
	}
	if code := hit("10.9.9.9"); code != http.StatusOK {
		t.Fatalf("expired client was not given a new window: %d", code)
	}
}
