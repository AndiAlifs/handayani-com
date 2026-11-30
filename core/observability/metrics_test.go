package observability

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	dto "github.com/prometheus/client_model/go"
)

func gatherMetricValue(t *testing.T, name string, wantLabels map[string]string) (float64, bool) {
	t.Helper()
	fams, err := Registry.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	for _, fam := range fams {
		if fam.GetName() != name {
			continue
		}
		for _, m := range fam.GetMetric() {
			if matchLabels(m.GetLabel(), wantLabels) {
				if m.Counter != nil {
					return m.Counter.GetValue(), true
				}
				if m.Gauge != nil {
					return m.Gauge.GetValue(), true
				}
			}
		}
	}
	return 0, false
}

func matchLabels(pairs []*dto.LabelPair, want map[string]string) bool {
	if len(pairs) < len(want) {
		return false
	}
	got := make(map[string]string, len(pairs))
	for _, p := range pairs {
		got[p.GetName()] = p.GetValue()
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

func TestMiddlewareLabelsRouteTemplate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(GinMiddleware())
	r.GET("/s/:token", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	before, _ := gatherMetricValue(t, "http_requests_total", map[string]string{
		"method": "GET",
		"route":  "/s/:token",
		"status": "200",
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/s/abc123SECRET", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	after, ok := gatherMetricValue(t, "http_requests_total", map[string]string{
		"method": "GET",
		"route":  "/s/:token",
		"status": "200",
	})
	if !ok || after-before != 1 {
		t.Fatalf("delta = %v (found=%v), want 1", after-before, ok)
	}

	fams, err := Registry.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	for _, fam := range fams {
		for _, m := range fam.GetMetric() {
			for _, lp := range m.GetLabel() {
				if strings.Contains(lp.GetValue(), "abc123SECRET") {
					t.Fatalf("secret leaked into metric %s label %s=%q", fam.GetName(), lp.GetName(), lp.GetValue())
				}
			}
		}
	}
}

func TestUnmatchedRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(GinMiddleware())

	before, _ := gatherMetricValue(t, "http_requests_total", map[string]string{
		"method": "GET",
		"route":  "unmatched",
		"status": "404",
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nope", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}

	after, ok := gatherMetricValue(t, "http_requests_total", map[string]string{
		"method": "GET",
		"route":  "unmatched",
		"status": "404",
	})
	if !ok || after-before != 1 {
		t.Fatalf("delta = %v (found=%v), want 1", after-before, ok)
	}
}

func TestMiddlewareDoesNotDoubleCountAliasRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(GinMiddleware())
	r.POST("/api/login", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	aliasToAPI := func(c *gin.Context) {
		c.Request.URL.Path = "/api" + c.Param("rest")
		r.HandleContext(c)
	}
	r.Any("/api/auth/*rest", aliasToAPI)

	beforeLogin, _ := gatherMetricValue(t, "http_requests_total", map[string]string{
		"method": "POST",
		"route":  "/api/login",
		"status": "200",
	})
	beforeAlias, _ := gatherMetricValue(t, "http_requests_total", map[string]string{
		"method": "POST",
		"route":  "/api/auth/*rest",
		"status": "200",
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	afterLogin, _ := gatherMetricValue(t, "http_requests_total", map[string]string{
		"method": "POST",
		"route":  "/api/login",
		"status": "200",
	})
	afterAlias, _ := gatherMetricValue(t, "http_requests_total", map[string]string{
		"method": "POST",
		"route":  "/api/auth/*rest",
		"status": "200",
	})
	if afterLogin-beforeLogin != 1 {
		t.Fatalf("/api/login delta = %v, want 1", afterLogin-beforeLogin)
	}
	if afterAlias-beforeAlias != 0 {
		t.Fatalf("/api/auth/*rest delta = %v, want 0 (double-counted alias)", afterAlias-beforeAlias)
	}
}

func TestMetricsServerServesRegistry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, ln, err := StartMetricsServer(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("StartMetricsServer: %v", err)
	}
	if srv == nil || ln == nil {
		t.Fatalf("expected non-nil server and listener")
	}

	resp, err := http.Get("http://" + ln.Addr().String() + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "go_goroutines") {
		t.Fatalf("expected go_goroutines in /metrics output")
	}
}
