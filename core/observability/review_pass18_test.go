package observability

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// The method is whatever token the client sends, and an unmatched route still
// reaches the middleware: each made-up method used to mint its own series.
func TestPass18MethodLabelIsBounded(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(GinMiddleware())

	labels := map[string]string{"method": "OTHER", "route": "unmatched", "status": "404"}
	before, _ := gatherMetricValue(t, "http_requests_total", labels)
	for _, m := range []string{"FOO1", "FOO2", "FOO3"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(m, "/nope", nil))
	}
	after, ok := gatherMetricValue(t, "http_requests_total", labels)
	if !ok || after-before != 3 {
		t.Fatalf("OTHER delta = %v (found=%v), want 3", after-before, ok)
	}
	if _, ok := gatherMetricValue(t, "http_requests_total", map[string]string{"method": "FOO1"}); ok {
		t.Fatal("a made-up method became its own label value")
	}
	if got := metricMethod(http.MethodPatch); got != http.MethodPatch {
		t.Fatalf("metricMethod(PATCH) = %q", got)
	}
}

// The student page token is the student's link; access-log lines are shipped
// to Loki, so it must not appear in them.
func TestPass18AccessLogHidesTheStudentToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	prev := gin.DefaultWriter
	gin.DefaultWriter = &buf
	t.Cleanup(func() { gin.DefaultWriter = prev })

	r := gin.New()
	r.Use(GinAccessLogger())
	r.GET("/api/public/students/:token/qr.png", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/public/students/s3cr3tT0ken/qr.png", nil))

	line := buf.String()
	if strings.Contains(line, "s3cr3tT0ken") {
		t.Fatalf("the token reached the access log: %s", line)
	}
	if !strings.Contains(line, "/api/public/students/:token/qr.png") {
		t.Fatalf("the redacted path is missing: %s", line)
	}

	for in, want := range map[string]string{
		"/api/public/students/abc":        "/api/public/students/:token",
		"/api/public/students/abc?x=1":    "/api/public/students/:token?x=1",
		"/api/public/students/abc/unlock": "/api/public/students/:token/unlock",
		"/api/public/student-login":       "/api/public/student-login",
		"/api/admin/students/12/link":     "/api/admin/students/12/link",
	} {
		if got := redactLogPath(in); got != want {
			t.Errorf("redactLogPath(%q) = %q, want %q", in, got, want)
		}
	}
}
