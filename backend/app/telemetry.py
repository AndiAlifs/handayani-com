"""OpenTelemetry tracing, Prometheus HTTP metrics, and log correlation for the AI service.

Privacy invariants:
  - No request/response bodies, prompts, replies, or SQL bound parameters enter
    OpenTelemetry spans.
  - HTTP metrics label by matched FastAPI route template (``/api/sessions/{session_id}/analyze``),
    never raw paths.
  - Telemetry never fails or stalls a request: an unset OTLP endpoint is a no-op,
    and an unreachable collector drops exports asynchronously.
"""
from contextlib import asynccontextmanager
import logging
import os
import time

from fastapi import FastAPI, Request
from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from opentelemetry.instrumentation.fastapi import FastAPIInstrumentor
from opentelemetry.instrumentation.httpx import HTTPXClientInstrumentor
from opentelemetry.instrumentation.logging import LoggingInstrumentor
from opentelemetry.instrumentation.psycopg import PsycopgInstrumentor
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import ReadableSpan, TracerProvider
from opentelemetry.sdk.trace.export import (
    BatchSpanProcessor,
    SimpleSpanProcessor,
    SpanExporter,
    SpanExportResult,
)
from prometheus_client import Counter, Histogram, start_http_server

from . import ai_trace

logger = logging.getLogger(__name__)

CONTENT_ATTRIBUTE_DENYLIST: tuple[str, ...] = (
    "http.request.body",
    "http.response.body",
    "db.statement.parameters",
    "gen_ai.prompt",
    "gen_ai.completion",
)

_DENYLIST_PREFIXES: tuple[str, ...] = (
    "http.request.body",
    "http.response.body",
    "gen_ai.",
)

HTTP_REQUESTS_TOTAL = Counter(
    "http_requests_total",
    "Total HTTP requests served by the AI service.",
    ("method", "route", "status"),
)

HTTP_REQUEST_DURATION_SECONDS = Histogram(
    "http_request_duration_seconds",
    "HTTP request latency in seconds for the AI service.",
    ("method", "route"),
)

_metrics_server_started = False
_active_provider: TracerProvider | None = None
_previous_provider = None
_instrumented_global = False


def _is_denied_attr(key: str) -> bool:
    if key in CONTENT_ATTRIBUTE_DENYLIST:
        return True
    return any(key.startswith(prefix) for prefix in _DENYLIST_PREFIXES)


def _is_langfuse_export_span(span: ReadableSpan) -> bool:
    attrs = span.attributes or {}
    url = str(attrs.get("url.full") or attrs.get("http.url") or "")
    return "/api/public/otel" in url


class _SanitizingExporter(SpanExporter):
    """Wraps a SpanExporter to strip content attributes and drop Langfuse OTLP spans."""

    def __init__(self, inner: SpanExporter):
        self._inner = inner

    def export(self, spans):
        cleaned = []
        for span in spans:
            if _is_langfuse_export_span(span):
                continue
            attrs = span.attributes
            if attrs and any(_is_denied_attr(k) for k in attrs):
                filtered = {k: v for k, v in attrs.items() if not _is_denied_attr(k)}
                span = ReadableSpan(
                    name=span.name,
                    context=span.context,
                    parent=span.parent,
                    resource=span.resource,
                    attributes=filtered,
                    events=span.events,
                    links=span.links,
                    kind=span.kind,
                    instrumentation_scope=span.instrumentation_scope,
                    status=span.status,
                    start_time=span.start_time,
                    end_time=span.end_time,
                )
            cleaned.append(span)
        if not cleaned:
            return SpanExportResult.SUCCESS
        return self._inner.export(cleaned)

    def shutdown(self) -> None:
        self._inner.shutdown()

    def force_flush(self, timeout_millis: int = 30000) -> bool:
        return self._inner.force_flush(timeout_millis)


def start_metrics_server() -> None:
    """Start the standalone Prometheus HTTP server on METRICS_PORT (default 9091)."""
    global _metrics_server_started
    if _metrics_server_started:
        return
    raw = (os.getenv("METRICS_PORT") or "9091").strip()
    try:
        port = int(raw)
    except ValueError:
        logger.warning("Invalid METRICS_PORT=%r; skipping metrics server", raw)
        return
    if port <= 0:
        return
    try:
        start_http_server(port)
        _metrics_server_started = True
        logger.info("Prometheus metrics server listening on :%d", port)
    except OSError as exc:
        logger.warning("Could not bind Prometheus metrics server on :%d: %s", port, exc)


# The methods HTTP defines. Anything else a client sends is labelled OTHER,
# so made-up methods cannot mint a new series each.
_KNOWN_METHODS = frozenset(
    {"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "TRACE"}
)


def _metric_method(method: str) -> str:
    method = (method or "").upper()
    return method if method in _KNOWN_METHODS else "OTHER"


def _install_http_metrics(app: FastAPI) -> None:
    if getattr(app.state, "_obs_http_metrics", False):
        return
    app.state._obs_http_metrics = True

    @app.middleware("http")
    async def _prometheus_http_metrics(request: Request, call_next):
        started = time.perf_counter()
        status_code = 500
        try:
            response = await call_next(request)
            status_code = response.status_code
            return response
        finally:
            elapsed = max(0.0, time.perf_counter() - started)
            route_obj = request.scope.get("route")
            route = getattr(route_obj, "path", None) or "unmatched"
            method = _metric_method(request.method)
            HTTP_REQUESTS_TOTAL.labels(method=method, route=route, status=str(status_code)).inc()
            HTTP_REQUEST_DURATION_SECONDS.labels(method=method, route=route).observe(elapsed)


def setup_telemetry(app: FastAPI, *, span_exporter: SpanExporter | None = None) -> None:
    """Attach HTTP metrics middleware and, when configured, OpenTelemetry tracing."""
    global _active_provider, _previous_provider, _instrumented_global
    _install_http_metrics(app)

    endpoint = (os.getenv("OTEL_EXPORTER_OTLP_ENDPOINT") or "").strip()
    if span_exporter is None and not endpoint:
        return

    service_name = (os.getenv("OTEL_SERVICE_NAME") or "ai").strip() or "ai"
    deploy_env = (os.getenv("DEPLOY_ENV") or "local").strip() or "local"
    resource = Resource.create(
        {
            "service.name": service_name,
            "deployment.environment": deploy_env,
        }
    )

    provider = TracerProvider(resource=resource)
    if span_exporter is not None:
        processor = SimpleSpanProcessor(_SanitizingExporter(span_exporter))
    else:
        otlp_exporter = OTLPSpanExporter(timeout=2)
        processor = BatchSpanProcessor(
            _SanitizingExporter(otlp_exporter),
            export_timeout_millis=2000,
        )
    provider.add_span_processor(processor)

    if _previous_provider is None:
        _previous_provider = trace.get_tracer_provider()
    # Allow test suites to install fresh providers cleanly across test cases.
    trace._TRACER_PROVIDER = provider
    _active_provider = provider

    FastAPIInstrumentor.instrument_app(
        app,
        tracer_provider=provider,
        excluded_urls="/api/health",
    )
    if not _instrumented_global:
        HTTPXClientInstrumentor().instrument(tracer_provider=provider)
        PsycopgInstrumentor().instrument(tracer_provider=provider, enable_commenter=False)
        LoggingInstrumentor().instrument(set_logging_format=True)
        _instrumented_global = True


def teardown_telemetry(app: FastAPI) -> None:
    """Uninstrument app/global hooks and shut down the active TracerProvider."""
    global _active_provider, _previous_provider, _instrumented_global
    try:
        FastAPIInstrumentor.uninstrument_app(app)
    except Exception:
        pass
    if _instrumented_global:
        for instr in (HTTPXClientInstrumentor(), PsycopgInstrumentor(), LoggingInstrumentor()):
            try:
                instr.uninstrument()
            except Exception:
                pass
        _instrumented_global = False
    if _active_provider is not None:
        try:
            _active_provider.shutdown()
        except Exception:
            pass
        _active_provider = None
    if _previous_provider is not None:
        trace._TRACER_PROVIDER = _previous_provider
        _previous_provider = None


@asynccontextmanager
async def telemetry_lifespan(app: FastAPI):
    """FastAPI lifespan: start the :9091 metrics server and flush exporters on exit."""
    start_metrics_server()
    try:
        yield
    finally:
        if _active_provider is not None:
            try:
                _active_provider.shutdown()
            except Exception:
                pass
        ai_trace.reset_langfuse_client()
