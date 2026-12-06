package observability

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

var tracingEnabled atomic.Bool

// TracingEnabled reports whether OpenTelemetry tracing is currently active.
func TracingEnabled() bool {
	return tracingEnabled.Load()
}

// dropRootlessGORMProcessor wraps a SpanProcessor and drops GORM SQL spans that
// have no parent trace (e.g. background queue polling) so Tempo stays clean.
type dropRootlessGORMProcessor struct {
	inner sdktrace.SpanProcessor
}

// OnStart also hides the student page token in the request path otelgin
// records (http.target, or url.path under the stable semconv). The token is
// the student's link, and the span's attributes are set by the time OnStart
// runs, so this is the one place every server span passes through.
func (p dropRootlessGORMProcessor) OnStart(parent context.Context, s sdktrace.ReadWriteSpan) {
	var redacted []attribute.KeyValue
	for _, kv := range s.Attributes() {
		switch kv.Key {
		case "http.target", "url.path", "url.full", "http.url":
			if v := kv.Value.AsString(); redactLogPath(v) != v {
				redacted = append(redacted, attribute.String(string(kv.Key), redactLogPath(v)))
			}
		}
	}
	if len(redacted) > 0 {
		s.SetAttributes(redacted...)
	}
	p.inner.OnStart(parent, s)
}

func (p dropRootlessGORMProcessor) OnEnd(s sdktrace.ReadOnlySpan) {
	scope := strings.ToLower(s.InstrumentationScope().Name)
	if strings.Contains(scope, "gorm") && !s.Parent().IsValid() {
		return
	}
	p.inner.OnEnd(s)
}

func (p dropRootlessGORMProcessor) Shutdown(ctx context.Context) error {
	return p.inner.Shutdown(ctx)
}

func (p dropRootlessGORMProcessor) ForceFlush(ctx context.Context) error {
	return p.inner.ForceFlush(ctx)
}

func buildResource() *resource.Resource {
	svc := strings.TrimSpace(os.Getenv("OTEL_SERVICE_NAME"))
	if svc == "" {
		svc = "core"
	}
	env := strings.TrimSpace(os.Getenv("DEPLOY_ENV"))
	if env == "" {
		env = "local"
	}
	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName(svc),
			semconv.DeploymentEnvironment(env),
		),
	)
	if err != nil {
		return resource.Default()
	}
	return res
}

func installProvider(proc sdktrace.SpanProcessor) func(context.Context) error {
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(buildResource()),
		sdktrace.WithSpanProcessor(dropRootlessGORMProcessor{inner: proc}),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	tracingEnabled.Store(true)

	return func(ctx context.Context) error {
		tracingEnabled.Store(false)
		otel.SetTracerProvider(noop.NewTracerProvider())
		return tp.Shutdown(ctx)
	}
}

// SetupTracing configures OpenTelemetry tracing when OTEL_EXPORTER_OTLP_ENDPOINT
// is set. When unset, returns a no-op shutdown and leaves the global provider untouched.
func SetupTracing(ctx context.Context) func(context.Context) error {
	if strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")) == "" {
		tracingEnabled.Store(false)
		return func(context.Context) error { return nil }
	}
	exp, err := otlptracehttp.New(ctx, otlptracehttp.WithTimeout(2*time.Second))
	if err != nil {
		log.Printf("WARNING: OpenTelemetry exporter init failed (tracing disabled): %v", err)
		tracingEnabled.Store(false)
		return func(context.Context) error { return nil }
	}
	bsp := sdktrace.NewBatchSpanProcessor(exp, sdktrace.WithExportTimeout(2*time.Second))
	return installProvider(bsp)
}

// SetupTracingWithExporter installs a synchronous in-memory/custom exporter for tests.
func SetupTracingWithExporter(exp sdktrace.SpanExporter) func(context.Context) error {
	return installProvider(sdktrace.NewSimpleSpanProcessor(exp))
}

// TraceID returns the active W3C trace ID from ctx as 32-char lowercase hex, or "".
func TraceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

// TraceLogPrefix returns "trace_id=<hex> " when ctx holds a valid span, else "".
func TraceLogPrefix(ctx context.Context) string {
	if id := TraceID(ctx); id != "" {
		return "trace_id=" + id + " "
	}
	return ""
}

type otelEnteredCtxKey struct{}

// OtelGinMiddleware instruments Gin requests with otelgin while skipping health
// probes and preventing duplicate server spans on r.HandleContext prefix aliases.
func OtelGinMiddleware(serviceName string) gin.HandlerFunc {
	inner := otelgin.Middleware(
		serviceName,
		otelgin.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != "/api/health" && r.URL.Path != "/api/ready"
		}),
	)
	return func(c *gin.Context) {
		if c.Request.Context().Value(otelEnteredCtxKey{}) != nil {
			c.Next()
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), otelEnteredCtxKey{}, true))
		inner(c)
	}
}

type loggerEnteredCtxKey struct{}

// studentTokenPath matches the student page token in a public API path.
var studentTokenPath = regexp.MustCompile(`^(/api/public/students/)[^/?]+`)

// redactLogPath hides the student page token in an access-log line. The
// token is the student's link, and these lines are shipped to Loki, where
// anyone who can read logs could open every student's page and need only
// the last four digits of their number to unlock it.
func redactLogPath(path string) string {
	return studentTokenPath.ReplaceAllString(path, "${1}:token")
}

// GinAccessLogger formats HTTP access logs with trace_id=<hex> when tracing is
// active, and skips inner re-entries triggered by r.HandleContext prefix aliases.
func GinAccessLogger() gin.HandlerFunc {
	logger := gin.LoggerWithFormatter(func(p gin.LogFormatterParams) string {
		tid := ""
		if p.Request != nil {
			if id := TraceID(p.Request.Context()); id != "" {
				tid = " trace_id=" + id
			}
		}
		return fmt.Sprintf("[GIN] %s | %3d | %13v | %15s | %-7s %q%s\n",
			p.TimeStamp.Format("2006/01/02 - 15:04:05"),
			p.StatusCode,
			p.Latency,
			p.ClientIP,
			p.Method,
			redactLogPath(p.Path),
			tid,
		)
	})
	return func(c *gin.Context) {
		if c.Request.Context().Value(loggerEnteredCtxKey{}) != nil {
			c.Next()
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), loggerEnteredCtxKey{}, true))
		// Also mark otel entry inside the inner call only after OtelGinMiddleware ran.
		logger(c)
	}
}
