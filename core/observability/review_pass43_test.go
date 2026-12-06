package observability

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// otelgin records the raw request path as url.path. For the student page that
// path carries the student's token, which is their link: anyone who can read
// traces in Tempo could open every student's page. The access log already
// hides it (pass 18); the server span did not.
func TestPass43ServerSpanHidesTheStudentToken(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	shutdown := SetupTracingWithExporter(exp)
	defer func() { _ = shutdown(context.Background()) }()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(OtelGinMiddleware("core"))
	const token = "Zq8SECRETtok3n"
	var seen string
	r.GET("/api/public/students/:token/qr.png", func(c *gin.Context) {
		seen = c.Param("token")
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/public/students/"+token+"/qr.png", nil))
	if w.Code != http.StatusOK || seen != token {
		t.Fatalf("the handler saw %q with status %d; redaction must not touch the request", seen, w.Code)
	}

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("%d spans, want 1", len(spans))
	}
	sawPath := false
	for _, kv := range spans[0].Attributes {
		if strings.Contains(kv.Value.Emit(), token) {
			t.Errorf("span attribute %s carries the student token: %s", kv.Key, kv.Value.Emit())
		}
		// http.target (semconv 1.20, the default) or url.path (stable, opted
		// in with OTEL_SEMCONV_STABILITY_OPT_IN).
		if kv.Key == "http.target" || kv.Key == "url.path" {
			sawPath = true
			if got := kv.Value.AsString(); got != "/api/public/students/:token/qr.png" {
				t.Errorf("%s = %q", kv.Key, got)
			}
		}
	}
	if !sawPath {
		t.Error("the request path was dropped rather than redacted")
	}
	if strings.Contains(spans[0].Name, token) {
		t.Errorf("span name carries the token: %s", spans[0].Name)
	}
}
