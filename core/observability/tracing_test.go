package observability

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"gorm.io/gorm"
	"gorm.io/plugin/opentelemetry/tracing"
)

func TestTracingOffWithoutEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	shutdown := SetupTracing(context.Background())
	if TracingEnabled() {
		t.Fatalf("TracingEnabled() = true when OTEL_EXPORTER_OTLP_ENDPOINT is unset")
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown returned error: %v", err)
	}
}

func TestAliasRouteDoesNotCreateDuplicateServerSpan(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	shutdown := SetupTracingWithExporter(exp)
	defer func() { _ = shutdown(context.Background()) }()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(OtelGinMiddleware("core"))
	r.POST("/api/login", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.Any("/api/auth/*rest", func(c *gin.Context) {
		c.Request.URL.Path = "/api" + c.Param("rest")
		r.HandleContext(c)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 server span for aliased route, got %d", len(spans))
	}
}

func TestRootlessGORMSpansAreDropped(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	shutdown := SetupTracingWithExporter(exp)
	defer func() { _ = shutdown(context.Background()) }()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Use(tracing.NewPlugin(tracing.WithoutQueryVariables(), tracing.WithoutMetrics())); err != nil {
		t.Fatalf("use gorm otel plugin: %v", err)
	}
	type item struct {
		ID   uint `gorm:"primaryKey"`
		Name string
	}
	_ = db.AutoMigrate(&item{})
	exp.Reset()

	// Query without an active parent trace must be dropped (no background polling spam).
	var rows []item
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("Find rootless: %v", err)
	}
	if got := exp.GetSpans(); len(got) != 0 {
		t.Fatalf("rootless GORM query emitted %d span(s), want 0", len(got))
	}

	// Query with an active parent span must emit a child GORM span without query variables.
	ctx, parent := otel.Tracer("test").Start(context.Background(), "webhook")
	if err := db.WithContext(ctx).Create(&item{Name: "SECRET_STUDENT_6281234567890"}).Error; err != nil {
		t.Fatalf("Create traced: %v", err)
	}
	parent.End()

	spans := exp.GetSpans()
	if len(spans) < 2 {
		t.Fatalf("expected parent + gorm child span, got %d", len(spans))
	}
	for _, s := range spans {
		for _, attr := range s.Attributes {
			if strings.Contains(attr.Value.Emit(), "SECRET_STUDENT") || strings.Contains(attr.Value.Emit(), "6281234567890") {
				t.Fatalf("query variable leaked into span %s attr %s=%s", s.Name, attr.Key, attr.Value.Emit())
			}
		}
	}
}

func TestUnreachableCollectorDoesNotBlock(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:9")
	shutdown := SetupTracing(context.Background())
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_ = shutdown(ctx)
	}()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(OtelGinMiddleware("core"))
	r.GET("/api/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})

	started := time.Now()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ping", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if time.Since(started) > time.Second {
		t.Fatalf("handler took %v with unreachable collector, want < 1s", time.Since(started))
	}
}
