package handlers

// Reverse proxy to the internal Python AI service (session analysis + RAG
// knowledge-sync). This service is the single public front door; it forwards
// these endpoints to AI_SERVICE_URL and returns 502 if that service is down
// (mirroring the old FastAPI gateway's behaviour).

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"sync"
	"time"

	"handayani-core/database"
	"handayani-core/observability"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

type proxyRouteCtxKey struct{}

func aiServiceURL() string {
	if v := os.Getenv("AI_SERVICE_URL"); v != "" {
		return v
	}
	return "http://localhost:8081"
}

func newAIProxy() *httputil.ReverseProxy {
	target, err := url.Parse(aiServiceURL())
	if err != nil {
		// Fall back to the default; url.Parse rarely fails for these values.
		target, _ = url.Parse("http://localhost:8081")
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = otelhttp.NewTransport(http.DefaultTransport)
	// The target has no path, so the default Director preserves req.URL.Path
	// verbatim (e.g. /api/sessions/5/analyze, /api/rag/knowledge-sync) — exactly
	// what the Python routes expect. Authorization is not hop-by-hop, so it is
	// forwarded automatically.
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		route, _ := r.Context().Value(proxyRouteCtxKey{}).(string)
		observability.AIProxyError(route)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"Layanan AI belum bisa dihubungi. Coba lagi sebentar lagi."}`))
	}
	return proxy
}

// aiProxy is built on first use, not at package init: package-level vars are
// evaluated before main() runs godotenv.Load(), so an AI_SERVICE_URL set only
// in .env was silently ignored and every request went to the default.
var (
	aiProxy   *httputil.ReverseProxy
	aiProxyMu sync.Mutex
)

func currentAIProxy() *httputil.ReverseProxy {
	aiProxyMu.Lock()
	defer aiProxyMu.Unlock()
	if aiProxy == nil {
		aiProxy = newAIProxy()
	}
	return aiProxy
}

// ProxyToAI forwards the current request to the Python AI service unchanged.
func ProxyToAI(c *gin.Context) {
	route := c.FullPath()
	if route == "" {
		route = "unknown"
	}
	req := c.Request.WithContext(context.WithValue(c.Request.Context(), proxyRouteCtxKey{}, route))
	currentAIProxy().ServeHTTP(c.Writer, req)
}

// Health is a public liveness probe for the Go gateway: the process is up and
// serving. Deliberately not dependent on the database — a database outage
// must not make Kubernetes restart every gateway pod.
func Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// Ready is the readiness probe: 200 while the database answers, 503 when it
// does not, so a pod that cannot serve is taken out of the Service rather than
// handed requests that would all fail.
func Ready(c *gin.Context) {
	sqlDB, err := database.DB.DB()
	if err == nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		err = sqlDB.PingContext(ctx)
	}
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable", "error": "database unreachable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}
