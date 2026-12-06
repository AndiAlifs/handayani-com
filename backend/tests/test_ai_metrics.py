from __future__ import annotations

import json

import httpx
import pytest
from prometheus_client import REGISTRY

from app.ai import analyze_session_notes
from app.ai_config import AIConfig
from app.models import Session
from app.routers.rag import _build_kb
from app.wa_ai import chat_reply
from tests.fakes import FakeConnection, chat_completion, install_fake_llm


def _sample(name: str, labels: dict[str, str] | None = None) -> float:
    val = REGISTRY.get_sample_value(name, labels or {})
    return 0.0 if val is None else float(val)


def _cfg(**overrides) -> AIConfig:
    vals = dict(
        api_key="test-key",
        model="m",
        persona="Yani",
        contact="0811",
        chat_enabled=True,
        base_url="https://openrouter.ai/api/v1",
    )
    vals.update(overrides)
    return AIConfig(**vals)


def _session() -> Session:
    return Session(
        id=7,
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


def test_chat_without_key_counts_fallback_no_key():
    before_req = _sample("ai_requests_total", {"feature": "chat", "outcome": "fallback"})
    before_fb = _sample("ai_fallbacks_total", {"feature": "chat", "reason": "no_key"})

    out = chat_reply("halo", "kb", _cfg(api_key=""))

    assert out.fallback is True
    assert _sample("ai_requests_total", {"feature": "chat", "outcome": "fallback"}) - before_req == 1.0
    assert _sample("ai_fallbacks_total", {"feature": "chat", "reason": "no_key"}) - before_fb == 1.0


def test_analysis_without_key_counts_stub_no_key():
    before_req = _sample("ai_requests_total", {"feature": "analysis", "outcome": "stub"})
    before_fb = _sample("ai_fallbacks_total", {"feature": "analysis", "reason": "no_key"})

    analyze_session_notes(_session(), "catatan", _cfg(api_key=""))

    assert _sample("ai_requests_total", {"feature": "analysis", "outcome": "stub"}) - before_req == 1.0
    assert _sample("ai_fallbacks_total", {"feature": "analysis", "reason": "no_key"}) - before_fb == 1.0


def test_chat_ok_records_tokens_cost_citations_and_kb_size(monkeypatch):
    monkeypatch.setenv("AI_PRICES_USD_PER_MTOK", json.dumps({"m": [1.0, 2.0]}))
    install_fake_llm(
        monkeypatch,
        httpx.Response(
            200,
            json={
                "model": "m",
                "choices": [
                    {
                        "message": {
                            "role": "assistant",
                            "content": json.dumps(
                                {
                                    "reply": "Biaya SIM A Rp1.500.000.",
                                    "citations": ["kursus-3", "mekanisme-1", "kursus-9"],
                                }
                            ),
                        }
                    }
                ],
                "usage": {"prompt_tokens": 1000, "completion_tokens": 500},
            },
        ),
    )

    before_ok = _sample("ai_requests_total", {"feature": "chat", "outcome": "ok"})
    before_pt = _sample("ai_llm_tokens_total", {"feature": "chat", "model": "m", "kind": "prompt"})
    before_ct = _sample("ai_llm_tokens_total", {"feature": "chat", "model": "m", "kind": "completion"})
    before_cost = _sample("ai_llm_cost_usd_total", {"feature": "chat", "model": "m"})
    before_kursus = _sample("ai_chat_citations_total", {"source_type": "kursus"})
    before_mek = _sample("ai_chat_citations_total", {"source_type": "mekanisme"})

    kb = "Basis pengetahuan YPA Handayani"
    out = chat_reply("berapa biaya?", kb, _cfg(model="m"))

    assert out.fallback is False
    assert _sample("ai_requests_total", {"feature": "chat", "outcome": "ok"}) - before_ok == 1.0
    assert _sample("ai_llm_tokens_total", {"feature": "chat", "model": "m", "kind": "prompt"}) - before_pt == 1000.0
    assert _sample("ai_llm_tokens_total", {"feature": "chat", "model": "m", "kind": "completion"}) - before_ct == 500.0
    assert _sample("ai_llm_cost_usd_total", {"feature": "chat", "model": "m"}) - before_cost == pytest.approx(0.002)
    assert _sample("ai_chat_citations_total", {"source_type": "kursus"}) - before_kursus == 2.0
    assert _sample("ai_chat_citations_total", {"source_type": "mekanisme"}) - before_mek == 1.0
    assert _sample("ai_kb_size_bytes") == float(len(kb.encode("utf-8")))


def test_analysis_schema_error_still_records_llm_tokens_and_stub(monkeypatch):
    install_fake_llm(
        monkeypatch,
        httpx.Response(
            200,
            json={
                "model": "m-schema",
                "choices": [{"message": {"role": "assistant", "content": '{"strengths": 123}'}}],
                "usage": {"prompt_tokens": 50, "completion_tokens": 10},
            },
        ),
    )

    before_pt = _sample("ai_llm_tokens_total", {"feature": "analysis", "model": "m-schema", "kind": "prompt"})
    before_stub = _sample("ai_requests_total", {"feature": "analysis", "outcome": "stub"})
    before_ok = _sample("ai_requests_total", {"feature": "analysis", "outcome": "ok"})
    before_err = _sample("ai_fallbacks_total", {"feature": "analysis", "reason": "error"})

    analyze_session_notes(_session(), "bagus", _cfg(model="m-schema"))

    assert _sample("ai_llm_tokens_total", {"feature": "analysis", "model": "m-schema", "kind": "prompt"}) - before_pt == 50.0
    assert _sample("ai_requests_total", {"feature": "analysis", "outcome": "stub"}) - before_stub == 1.0
    assert _sample("ai_requests_total", {"feature": "analysis", "outcome": "ok"}) - before_ok == 0.0
    assert _sample("ai_fallbacks_total", {"feature": "analysis", "reason": "error"}) - before_err == 1.0


def test_chat_timeout_and_network_reasons(monkeypatch):
    install_fake_llm(monkeypatch, httpx.ReadTimeout("slow"))
    before_to = _sample("ai_fallbacks_total", {"feature": "chat", "reason": "timeout"})
    chat_reply("halo", "kb", _cfg())
    assert _sample("ai_fallbacks_total", {"feature": "chat", "reason": "timeout"}) - before_to == 1.0

    install_fake_llm(monkeypatch, httpx.ConnectError("down"))
    before_net = _sample("ai_fallbacks_total", {"feature": "chat", "reason": "network"})
    chat_reply("halo", "kb", _cfg())
    assert _sample("ai_fallbacks_total", {"feature": "chat", "reason": "network"}) - before_net == 1.0


def test_unknown_model_costs_nothing(monkeypatch):
    monkeypatch.setenv("AI_PRICES_USD_PER_MTOK", json.dumps({"other/model": [1.0, 2.0]}))
    install_fake_llm(
        monkeypatch,
        httpx.Response(
            200,
            json={
                "model": "unknown/model",
                "choices": [{"message": {"role": "assistant", "content": '{"reply": "Halo", "citations": []}'}}],
                "usage": {"prompt_tokens": 500, "completion_tokens": 200},
            },
        ),
    )
    before_cost = _sample("ai_llm_cost_usd_total", {"feature": "chat", "model": "unknown/model"})
    chat_reply("halo", "kb", _cfg(model="unknown/model"))
    assert _sample("ai_llm_cost_usd_total", {"feature": "chat", "model": "unknown/model"}) - before_cost == 0.0


def test_json_mode_retry_counts_separately(monkeypatch):
    install_fake_llm(
        monkeypatch,
        httpx.Response(400, json={"error": "no json mode"}),
        chat_completion('{"reply": "Halo", "citations": []}'),
    )
    before_retry = _sample("ai_llm_json_mode_retries_total", {"feature": "chat"})
    before_ok = _sample("ai_requests_total", {"feature": "chat", "outcome": "ok"})
    chat_reply("halo", "kb", _cfg())
    assert _sample("ai_llm_json_mode_retries_total", {"feature": "chat"}) - before_retry == 1.0
    assert _sample("ai_requests_total", {"feature": "chat", "outcome": "ok"}) - before_ok == 1.0


def test_rag_build_kb_sets_kb_size_gauge():
    conn = FakeConnection([("FROM courses", []), ("FROM mechanisms", [])])
    markdown, _ = _build_kb(conn)
    assert _sample("ai_kb_size_bytes") == float(len(markdown.encode("utf-8")))


def test_no_label_value_contains_message_text(monkeypatch):
    install_fake_llm(monkeypatch, chat_completion('{"reply": "Baik Kak", "citations": ["kursus-1"]}'))
    chat_reply("NOMOR 6281234567890 halo", "kb", _cfg())

    for family in REGISTRY.collect():
        for sample in family.samples:
            for val in sample.labels.values():
                assert "6281234567890" not in str(val)
                assert "halo" not in str(val).lower()


def test_known_series_exist_from_startup():
    # Prometheus' increase() loses a counter's first event unless the series
    # already exists at 0, so every known label set is created on import.
    from app.ai_metrics import FALLBACK_REASONS, FEATURE_OUTCOMES

    for feature, outcomes in FEATURE_OUTCOMES.items():
        for outcome in outcomes:
            assert REGISTRY.get_sample_value("ai_requests_total", {"feature": feature, "outcome": outcome}) is not None
        for reason in FALLBACK_REASONS[feature]:
            assert REGISTRY.get_sample_value("ai_fallbacks_total", {"feature": feature, "reason": reason}) is not None
        assert REGISTRY.get_sample_value("ai_llm_json_mode_retries_total", {"feature": feature}) is not None
    for source_type in ("kursus", "mekanisme", "instruktur", "other"):
        assert REGISTRY.get_sample_value("ai_chat_citations_total", {"source_type": source_type}) is not None


def test_prime_metrics_covers_configured_models(monkeypatch):
    from app.ai_metrics import prime_metrics

    monkeypatch.setenv("AI_MODEL", "primed-env-model")
    monkeypatch.setenv("AI_PRICES_USD_PER_MTOK", json.dumps({"primed-price-model": [1, 2]}))
    prime_metrics()

    for model in ("primed-env-model", "primed-price-model"):
        for kind in ("prompt", "completion"):
            labels = {"feature": "chat", "model": model, "kind": kind}
            assert REGISTRY.get_sample_value("ai_llm_tokens_total", labels) is not None
        assert REGISTRY.get_sample_value("ai_llm_cost_usd_total", {"feature": "analysis", "model": model}) is not None


def test_unknown_citation_prefix_is_counted_as_other():
    # The model writes the citations; whatever it invents must not become a
    # label value (it could be a fragment of the customer's message).
    from app.ai_metrics import record_citations

    before = _sample("ai_chat_citations_total", {"source_type": "other"})
    record_citations(["budi santoso 0812-3456", "kursus-1"])
    assert _sample("ai_chat_citations_total", {"source_type": "other"}) - before == 1.0
    assert REGISTRY.get_sample_value("ai_chat_citations_total", {"source_type": "budi santoso 0812"}) is None
