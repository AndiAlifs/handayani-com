from __future__ import annotations

from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import threading

from fastapi import FastAPI
from fastapi.testclient import TestClient
from opentelemetry import trace
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter
from prometheus_client import REGISTRY

from app import ai_trace, database, llm
from app.database import get_db
from app.main import app as main_app
from app.routers import rag, sessions, whatsapp_ai
from tests.fakes import FakeConnection, bearer, chat_completion, install_fake_llm, make_token
from tests.test_llm import _REAL_CLIENT_FACTORY


def _sample(name: str, labels: dict[str, str]) -> float:
    val = REGISTRY.get_sample_value(name, labels)
    return 0.0 if val is None else float(val)


def _fresh_app() -> FastAPI:
    test_app = FastAPI()
    test_app.include_router(rag.router)
    test_app.include_router(sessions.router)
    test_app.include_router(whatsapp_ai.router)

    @test_app.get("/api/health")
    def health():
        return {"status": "ok"}

    return test_app


def _chat_db(base_url: str = "https://openrouter.ai/api/v1") -> FakeConnection:
    return FakeConnection(
        [
            ("FROM courses", []),
            ("FROM mechanisms", []),
            (
                "FROM ai_configs",
                [
                    {
                        "chat_enabled": 1,
                        "model": "openai/gpt-4o-mini",
                        "api_key": "k-test",
                        "persona": "Yani",
                        "contact_info": "0811",
                        "base_url": base_url,
                        "api_key_base_url": base_url,
                    }
                ],
            ),
        ]
    )


def test_tracing_off_without_endpoint():
    from app.telemetry import setup_telemetry, teardown_telemetry

    test_app = _fresh_app()
    orig_tp = trace.get_tracer_provider()
    try:
        setup_telemetry(test_app)
        assert trace.get_tracer_provider() is orig_tp
    finally:
        teardown_telemetry(test_app)


def test_spans_carry_no_customer_text_and_keep_one_trace_with_langfuse(monkeypatch):
    from app.telemetry import setup_telemetry, teardown_telemetry

    # Enable Langfuse against a fake recording client AND also verify real
    # isolation with a live Langfuse client in Task 3; here capture otel_trace_id
    # while real OTel FastAPI + httpx instrumentation runs end-to-end.
    captured_lf_meta = {}

    class FakeGen:
        def end(self):
            pass

    class FakeSpan:
        def __init__(self, metadata):
            captured_lf_meta.update(metadata or {})

        def update_trace(self, **kwargs):
            return self

        def update(self, **kwargs):
            return self

        def start_observation(self, **kwargs):
            return FakeGen()

        def end(self):
            return self

    class FakeLF:
        def start_span(self, **kwargs):
            return FakeSpan(kwargs.get("metadata"))

    monkeypatch.setattr(ai_trace, "langfuse_client", lambda: FakeLF())

    received_headers = {}
    reply_payload = json.dumps(
        {
            "model": "openai/gpt-4o-mini",
            "choices": [
                {
                    "message": {
                        "role": "assistant",
                        "content": json.dumps({"reply": "Halo Kak, biaya SIM A Rp1.500.000", "citations": []}),
                    }
                }
            ],
        }
    ).encode("utf-8")

    class _ProviderHandler(BaseHTTPRequestHandler):
        def do_POST(self):
            length = int(self.headers.get("Content-Length", "0"))
            _ = self.rfile.read(length)
            received_headers.update({k.lower(): v for k, v in self.headers.items()})
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(reply_payload)))
            self.end_headers()
            self.wfile.write(reply_payload)

        def log_message(self, format, *args):
            return

    server = HTTPServer(("127.0.0.1", 0), _ProviderHandler)
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()

    monkeypatch.setattr(llm, "_client", _REAL_CLIENT_FACTORY)

    test_app = _fresh_app()
    # /api/wa/chat opens its own short-lived connection (it is released before
    # the model call), so the fake goes in where connections are made.
    monkeypatch.setattr(database, "get_connection", lambda: _chat_db(f"http://127.0.0.1:{port}/v1"))
    exporter = InMemorySpanExporter()
    try:
        setup_telemetry(test_app, span_exporter=exporter)
        client = TestClient(test_app)
        resp = client.post(
            "/api/wa/chat",
            json={"message": "NOMOR 6281234567890 halo", "conversationId": "c1"},
            headers=bearer(make_token()),
        )
        assert resp.status_code == 200

        spans = exporter.get_finished_spans()
        assert len(spans) >= 2

        for span in spans:
            attrs = dict(span.attributes or {})
            blob = f"{span.name} {attrs} {[dict(e.attributes or {}) for e in span.events]}"
            assert "6281234567890" not in blob
            assert "halo" not in blob.lower()
            url = str(attrs.get("url.full") or attrs.get("http.url") or "")
            assert "/api/public/otel" not in url

        server_spans = [s for s in spans if "/api/wa/chat" in s.name or (s.attributes or {}).get("http.route") == "/api/wa/chat"]
        client_spans = [s for s in spans if s.kind == trace.SpanKind.CLIENT]
        assert server_spans, f"missing server span in {[s.name for s in spans]}"
        assert client_spans, f"missing httpx client span in {[s.name for s in spans]}"

        server_tid = format(server_spans[0].context.trace_id, "032x")
        client_tid = format(client_spans[0].context.trace_id, "032x")
        assert server_tid == client_tid
        assert captured_lf_meta.get("otel_trace_id") == server_tid
        assert server_tid in received_headers.get("traceparent", "")
    finally:
        teardown_telemetry(test_app)
        server.shutdown()
        server.server_close()


def test_http_metrics_use_route_template():
    conn = FakeConnection(
        [
            ("FROM courses", []),
            ("FROM mechanisms", []),
            (
                "FROM sessions",
                [
                    {
                        "id": 7,
                        "studentId": 1,
                        "studentName": "Budi",
                        "instructorId": 2,
                        "instructorName": "Pak Joko",
                        "courseId": 3,
                        "courseName": "SIM A",
                        "startTime": "2026-11-30T09:00:00",
                        "endTime": "2026-11-30T10:00:00",
                        "status": "scheduled",
                        "sessionNumber": 1,
                        "totalSessions": 10,
                        "rawNotes": None,
                        "aiStrengths": None,
                        "aiWeaknesses": None,
                        "aiNextFocus": None,
                        "aiUpsell": None,
                    }
                ],
            ),
            ("UPDATE sessions", [{"id": 7}]),
        ]
    )
    main_app.dependency_overrides[get_db] = lambda: conn
    client = TestClient(main_app)

    before_rag = _sample(
        "http_requests_total",
        {"method": "GET", "route": "/api/rag/knowledge-sync", "status": "200"},
    )
    before_ana = _sample(
        "http_requests_total",
        {"method": "POST", "route": "/api/sessions/{session_id}/analyze", "status": "200"},
    )

    r1 = client.get("/api/rag/knowledge-sync")
    r2 = client.post(
        "/api/sessions/7/analyze",
        json={"rawNotes": "baik"},
        headers=bearer(make_token()),
    )
    assert r1.status_code == 200
    assert r2.status_code == 200
    assert (
        _sample("http_requests_total", {"method": "GET", "route": "/api/rag/knowledge-sync", "status": "200"})
        - before_rag
        == 1.0
    )
    assert (
        _sample(
            "http_requests_total",
            {"method": "POST", "route": "/api/sessions/{session_id}/analyze", "status": "200"},
        )
        - before_ana
        == 1.0
    )
    for family in REGISTRY.collect():
        if family.name.startswith("http_"):
            for sample in family.samples:
                assert "/api/sessions/7/" not in str(sample.labels.get("route", ""))


def test_unreachable_endpoint_does_not_fail_requests(monkeypatch):
    from app.telemetry import setup_telemetry, teardown_telemetry

    monkeypatch.setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:9")
    install_fake_llm(monkeypatch, chat_completion('{"reply": "Tetap 200", "citations": []}'))

    test_app = _fresh_app()
    monkeypatch.setattr(database, "get_connection", _chat_db)
    try:
        setup_telemetry(test_app)
        client = TestClient(test_app)
        resp = client.post(
            "/api/wa/chat",
            json={"message": "halo"},
            headers=bearer(make_token()),
        )
        assert resp.status_code == 200
        assert resp.json()["reply"] == "Tetap 200"
    finally:
        teardown_telemetry(test_app)


def test_http_metrics_bound_the_method_label():
    # The method is whatever token the client sends; each made-up one used to
    # mint its own series.
    client = TestClient(main_app)
    before = _sample("http_requests_total", {"method": "OTHER", "route": "unmatched", "status": "405"}) + _sample(
        "http_requests_total", {"method": "OTHER", "route": "unmatched", "status": "404"}
    )
    for i in range(3):
        client.request(f"FOO{i}", "/nope")
    after = _sample("http_requests_total", {"method": "OTHER", "route": "unmatched", "status": "405"}) + _sample(
        "http_requests_total", {"method": "OTHER", "route": "unmatched", "status": "404"}
    )
    assert after - before == 3.0
    for family in REGISTRY.collect():
        if family.name.startswith("http_"):
            for sample in family.samples:
                assert not str(sample.labels.get("method", "")).startswith("FOO")
