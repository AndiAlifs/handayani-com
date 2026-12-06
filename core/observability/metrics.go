package observability

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry holds all Prometheus metrics exposed on the dedicated metrics port.
var Registry = prometheus.NewRegistry()

var (
	httpRequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total HTTP requests served by the Go gateway.",
		},
		[]string{"method", "route", "status"},
	)

	httpRequestDurationSeconds = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency in seconds for the Go gateway.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method", "route"},
	)

	dbStatsOnce sync.Once
)

func init() {
	Registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		httpRequestsTotal,
		httpRequestDurationSeconds,
	)
}

// RegisterDBStats registers Go sql.DB pool metrics once against Registry.
func RegisterDBStats(db *sql.DB) {
	if db == nil {
		return
	}
	dbStatsOnce.Do(func() {
		Registry.MustRegister(collectors.NewDBStatsCollector(db, "handayani"))
	})
}

// MetricsListenAddr returns ":<METRICS_PORT>" (default ":9091"), or "" when
// METRICS_PORT is explicitly "0" (disabled).
func MetricsListenAddr() string {
	port := strings.TrimSpace(os.Getenv("METRICS_PORT"))
	if port == "0" {
		return ""
	}
	if port == "" {
		port = "9091"
	}
	if strings.Contains(port, ":") {
		return port
	}
	return ":" + port
}

// StartMetricsServer serves Registry at /metrics on addr until ctx is cancelled.
func StartMetricsServer(ctx context.Context, addr string) (*http.Server, net.Listener, error) {
	if strings.TrimSpace(addr) == "" {
		return nil, nil, nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(Registry, promhttp.HandlerOpts{}))

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Printf("Metrics server listening on %s", ln.Addr().String())
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Metrics server stopped unexpectedly: %v", err)
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	return srv, ln, nil
}

type metricsEnteredCtxKey struct{}

// metricMethod keeps the method label to the methods HTTP defines. The
// method is whatever token the client sent, and an unmatched route still
// reaches this middleware, so "FOO1", "FOO2", ... each minted a new series
// for as long as somebody cared to send them.
func metricMethod(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return m
	}
	return "OTHER"
}

// GinMiddleware records HTTP request count and duration using Gin's route
// template (never raw path values like student tokens). Re-entry guarded via
// c.Request.Context() (which survives r.HandleContext's c.reset()) so prefix
// aliases calling r.HandleContext(c) record once with the final route.
func GinMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Context().Value(metricsEnteredCtxKey{}) != nil {
			c.Next()
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), metricsEnteredCtxKey{}, true))

		started := time.Now()
		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		status := strconv.Itoa(c.Writer.Status())
		method := metricMethod(c.Request.Method)
		httpRequestsTotal.WithLabelValues(method, route, status).Inc()
		httpRequestDurationSeconds.WithLabelValues(method, route).Observe(time.Since(started).Seconds())
	}
}
