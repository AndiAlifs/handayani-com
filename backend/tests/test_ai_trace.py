from __future__ import annotations

import time
from types import SimpleNamespace

import httpx
from opentelemetry import trace
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import SimpleSpanProcessor
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

from app.ai import analyze_session_notes
from app.ai_config import AIConfig
from app.models import Session
from app.wa_ai import chat_reply
from tests.fakes import chat_completion, install_fake_llm


def _cfg(**overrides) -> AIConfig:
    vals = dict(
        api_key="test-key",
        model="vendor/model-x",
        persona="Yani",
        contact="0811",
        chat_enabled=True,
        base_url="https://openrouter.ai/api/v1",
    )
    vals.update(overrides)
    return AIConfig(**vals)


def _session() -> Session:
    return Session(
        id=12,
        studentId=1,
        studentName="Budi",
        instructorId=2,
        instructorName="Pak Joko",
        courseId=3,
        courseName="SIM A",
        startTime="2026-11-30T09:00:00",
        endTime="2026-11-30T10:00:00",
        sessionNumber=3,
        totalSessions=10,
    )


def test_disabled_without_env(monkeypatch):
    from app.ai_trace import langfuse_client

    assert langfuse_client() is None
    install_fake_llm(monkeypatch, chat_completion('{"reply": "Halo Kak", "citations": []}'))
    out = chat_reply("halo", "kb", _cfg())
    assert out.reply == "Halo Kak"


def test_client_uses_isolated_tracer_provider(monkeypatch):
    from app.ai_trace import langfuse_client, reset_langfuse_client

    monkeypatch.setenv("LANGFUSE_HOST", "http://127.0.0.1:9")
    monkeypatch.setenv("LANGFUSE_PUBLIC_KEY", "pk-lf-iso")
    monkeypatch.setenv("LANGFUSE_SECRET_KEY", "sk-lf-iso")

    exporter = InMemorySpanExporter()
    global_tp = TracerProvider()
    global_tp.add_span_processor(SimpleSpanProcessor(exporter))
    monkeypatch.setattr(trace, "get_tracer_provider", lambda: global_tp)

    try:
        client = langfuse_client()
        assert client is not None
        assert client._otel_tracer.span_processor is not global_tp._active_span_processor

        install_fake_llm(monkeypatch, chat_completion('{"reply": "SECRET_REPLY_TEXT", "citations": []}'))
        out = chat_reply("SECRET_PROMPT_TEXT 6281234567890", "KB_TEXT", _cfg(), conversation_id="conv-1")
        assert out.reply == "SECRET_REPLY_TEXT"

        global_tp.force_flush()
        for span in exporter.get_finished_spans():
            attrs = str(dict(span.attributes or {}))
            assert "SECRET_PROMPT_TEXT" not in attrs
            assert "SECRET_REPLY_TEXT" not in attrs
            assert "6281234567890" not in attrs
    finally:
        reset_langfuse_client()
        global_tp.shutdown()


def test_does_not_clobber_active_otel_span_context(monkeypatch):
    from app import ai_trace, llm

    recorded = []

    class FakeGen:
        def __init__(self, kwargs):
            self.kwargs = kwargs
            self.ended = False

        def end(self):
            self.ended = True

    class FakeSpan:
        def __init__(self, kwargs):
            self.kwargs = kwargs
            self.trace_updates = []
            self.generations = []
            self.updates = []
            self.ended = False

        def update_trace(self, **kwargs):
            self.trace_updates.append(kwargs)
            return self

        def update(self, **kwargs):
            self.updates.append(kwargs)
            return self

        def start_generation(self, **kwargs):
            g = FakeGen(kwargs)
            self.generations.append(g)
            return g

        def end(self):
            self.ended = True
            return self

    class FakeClient:
        def start_span(self, **kwargs):
            s = FakeSpan(kwargs)
            recorded.append(s)
            return s

    monkeypatch.setattr(ai_trace, "langfuse_client", lambda: FakeClient())

    exporter = InMemorySpanExporter()
    tp = TracerProvider()
    tp.add_span_processor(SimpleSpanProcessor(exporter))
    tracer = tp.get_tracer("test")

    observed_trace_ids = []

    def handler(request: httpx.Request) -> httpx.Response:
        sc = trace.get_current_span().get_span_context()
        observed_trace_ids.append(format(sc.trace_id, "032x") if sc and sc.is_valid else None)
        return httpx.Response(
            200,
            json={
                "model": "vendor/model-x",
                "choices": [{"message": {"role": "assistant", "content": '{"reply": "Ok", "citations": []}'}}],
                "usage": {"prompt_tokens": 120, "completion_tokens": 30},
            },
        )

    monkeypatch.setattr(llm, "_client", lambda: httpx.Client(transport=httpx.MockTransport(handler)))

    try:
        with tracer.start_as_current_span("outer-http") as outer:
            expected_tid = format(outer.get_span_context().trace_id, "032x")
            chat_reply("halo", "kb", _cfg(), conversation_id="abc123")

        assert observed_trace_ids == [expected_tid]
        assert len(recorded) == 1
        span = recorded[0]
        assert span.ended is True
        assert span.kwargs["name"] == "yani.chat"
        assert span.kwargs["metadata"]["otel_trace_id"] == expected_tid
        assert any(u.get("session_id") == "abc123" for u in span.trace_updates)
    finally:
        tp.shutdown()


def test_trace_survives_unreachable_langfuse(monkeypatch):
    from app.ai_trace import reset_langfuse_client

    monkeypatch.setenv("LANGFUSE_HOST", "http://127.0.0.1:9")
    monkeypatch.setenv("LANGFUSE_PUBLIC_KEY", "pk-lf-down")
    monkeypatch.setenv("LANGFUSE_SECRET_KEY", "sk-lf-down")
    install_fake_llm(monkeypatch, chat_completion('{"reply": "Tetap jalan", "citations": []}'))

    try:
        started = time.perf_counter()
        out = chat_reply("halo", "kb", _cfg(), conversation_id="conv-down")
        elapsed = time.perf_counter() - started
        assert out.reply == "Tetap jalan"
        assert elapsed < 2.0
    finally:
        reset_langfuse_client()


def test_chat_passes_conversation_id_as_session_and_records_usage(monkeypatch):
    from app import ai_trace

    recorded = []

    class FakeGen:
        def __init__(self, kwargs):
            self.kwargs = kwargs
            self.ended = False

        def end(self):
            self.ended = True

    class FakeSpan:
        def __init__(self, kwargs):
            self.kwargs = kwargs
            self.trace_updates = []
            self.generations = []
            self.updates = []
            self.ended = False

        def update_trace(self, **kwargs):
            self.trace_updates.append(kwargs)
            return self

        def update(self, **kwargs):
            self.updates.append(kwargs)
            return self

        def start_generation(self, **kwargs):
            g = FakeGen(kwargs)
            self.generations.append(g)
            return g

        def end(self):
            self.ended = True
            return self

    class FakeClient:
        def start_span(self, **kwargs):
            s = FakeSpan(kwargs)
            recorded.append(s)
            return s

    monkeypatch.setattr(ai_trace, "langfuse_client", lambda: FakeClient())
    install_fake_llm(
        monkeypatch,
        httpx.Response(
            200,
            json={
                "model": "openai/gpt-4o-mini",
                "choices": [{"message": {"role": "assistant", "content": '{"reply": "Halo Kak", "citations": ["kursus-1"]}'}}],
                "usage": {"prompt_tokens": 120, "completion_tokens": 30},
            },
        ),
    )

    chat_reply("halo", "kb", _cfg(model="openai/gpt-4o-mini"), conversation_id="abc123")

    assert len(recorded) == 1
    span = recorded[0]
    assert span.kwargs["input"] == {"message": "halo"}
    assert span.trace_updates[0]["session_id"] == "abc123"
    assert len(span.generations) == 1
    gen = span.generations[0]
    assert gen.ended is True
    assert gen.kwargs["model"] == "openai/gpt-4o-mini"
    assert gen.kwargs["usage_details"] == {"input": 120, "output": 30}


def test_fallback_trace_has_reason(monkeypatch):
    from app import ai_trace

    recorded = []

    class FakeSpan:
        def __init__(self, kwargs):
            self.kwargs = kwargs
            self.trace_updates = []
            self.updates = []
            self.ended = False

        def update_trace(self, **kwargs):
            self.trace_updates.append(kwargs)
            return self

        def update(self, **kwargs):
            self.updates.append(kwargs)
            return self

        def start_generation(self, **kwargs):
            return SimpleNamespace(end=lambda: None)

        def end(self):
            self.ended = True
            return self

    class FakeClient:
        def start_span(self, **kwargs):
            s = FakeSpan(kwargs)
            recorded.append(s)
            return s

    monkeypatch.setattr(ai_trace, "langfuse_client", lambda: FakeClient())
    chat_reply("halo", "kb", _cfg(api_key=""))
    analyze_session_notes(_session(), "catatan bagus", _cfg(api_key=""))

    assert len(recorded) == 2
    chat_meta = recorded[0].updates[-1]["metadata"]
    assert chat_meta["outcome"] == "fallback"
    assert chat_meta["reason"] == "no_key"
    ana_span = recorded[1]
    assert ana_span.kwargs["name"] == "session.analysis"
    assert ana_span.kwargs["input"] == {"session_id": 12, "notes": "catatan bagus"}
    assert ana_span.updates[-1]["metadata"]["outcome"] == "stub"
    assert ana_span.updates[-1]["metadata"]["reason"] == "no_key"
