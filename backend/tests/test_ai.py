"""Session-note analysis: OpenAI-compatible provider when usable, else a deterministic stub."""
import json

import httpx
import pytest

from app.ai import _stub, analyze_session_notes
from app.ai_config import DEFAULT_BASE_URL, DEFAULT_MODEL, AIConfig
from app.models import AiAnalysis, Session
from tests.fakes import chat_completion, install_fake_llm

UPSELL = (
    "Siswa hampir menyelesaikan paket namun masih ada kekurangan teknis. "
    "Tawarkan paket top-up 3 sesi tambahan."
)


def _session(number=3, total=10):
    return Session(
        id=11,
        studentId=1,
        studentName="Budi Santoso",
        instructorId=2,
        instructorName="Pak Joko",
        courseId=3,
        courseName="SIM A Reguler",
        startTime="2026-11-20T08:00:00",
        endTime="2026-11-20T09:00:00",
        sessionNumber=number,
        totalSessions=total,
    )


def _cfg(api_key="key-1", model="model-test", base_url="https://api.example/v1"):
    return AIConfig(
        api_key=api_key,
        model=model,
        persona="p",
        contact="c",
        chat_enabled=False,
        base_url=base_url,
    )


def _stub_for(number, total=10):
    return AiAnalysis(
        strengths=["Kontrol kemudi dasar", "Kepatuhan instruksi"],
        weaknesses=["Perlu perbaikan pada saat parkir", "Masih ragu saat perpindahan gigi"],
        recommendedNextFocus="Fokus pada teknik parkir paralel dan mundur di area sempit.",
        upsellRecommendation=UPSELL if number >= total - 2 else None,
    )


@pytest.mark.parametrize(
    "number,total,upsell",
    [(1, 10, None), (7, 10, None), (8, 10, UPSELL), (10, 10, UPSELL), (1, 3, UPSELL), (1, 4, None)],
)
def test_stub_offers_top_up_only_in_last_three_sessions(number, total, upsell):
    out = _stub(_session(number, total), "catatan")
    assert out.upsellRecommendation == upsell
    assert out.strengths == ["Kontrol kemudi dasar", "Kepatuhan instruksi"]
    assert out.weaknesses == ["Perlu perbaikan pada saat parkir", "Masih ragu saat perpindahan gigi"]
    assert out.recommendedNextFocus == "Fokus pada teknik parkir paralel dan mundur di area sempit."


def test_without_a_usable_config_returns_stub_and_never_calls_the_provider(monkeypatch):
    reqs = install_fake_llm(monkeypatch, chat_completion("{}"))
    assert analyze_session_notes(_session(9), "catatan", _cfg(api_key="")) == _stub_for(9)
    assert reqs == []


def test_defaults_to_environment_config(monkeypatch):
    # No cfg and no AI_API_KEY: the stub (and tripwire proves no HTTP call).
    assert analyze_session_notes(_session(2), "catatan") == _stub_for(2)
    # No cfg but AI_API_KEY set: calls the default provider with the env key and default model.
    monkeypatch.setenv("AI_API_KEY", "env-key")
    reqs = install_fake_llm(monkeypatch, chat_completion(json.dumps({"strengths": ["Rem halus"]})))
    out = analyze_session_notes(_session(2), "catatan")
    assert out.strengths == ["Rem halus"]
    assert len(reqs) == 1
    assert str(reqs[0].url) == f"{DEFAULT_BASE_URL}/chat/completions"
    assert reqs[0].headers["authorization"] == "Bearer env-key"
    assert json.loads(reqs[0].content)["model"] == DEFAULT_MODEL


def test_prompt_carries_session_context(monkeypatch):
    reqs = install_fake_llm(
        monkeypatch,
        chat_completion(
            json.dumps(
                {
                    "strengths": ["Kontrol setir stabil"],
                    "weaknesses": ["Parkir mundur", "Tanjakan"],
                    "recommendedNextFocus": "Latihan tanjakan",
                    "upsellRecommendation": "Tambah 2 sesi",
                }
            )
        ),
    )
    cfg = _cfg(base_url="https://api.groq.com/openai/v1")
    out = analyze_session_notes(_session(3, 10), "Masih ragu di tanjakan.", cfg)

    assert out == AiAnalysis(
        strengths=["Kontrol setir stabil"],
        weaknesses=["Parkir mundur", "Tanjakan"],
        recommendedNextFocus="Latihan tanjakan",
        upsellRecommendation="Tambah 2 sesi",
    )
    assert len(reqs) == 1
    assert str(reqs[0].url) == f"{cfg.base_url}/chat/completions"
    assert reqs[0].headers["authorization"] == "Bearer key-1"
    body = json.loads(reqs[0].content)
    assert body["model"] == "model-test"
    assert body["response_format"] == {"type": "json_object"}
    prompt = body["messages"][0]["content"]
    assert "- Siswa: Budi Santoso\n- Kursus: SIM A Reguler\n- Sesi ke-3 dari 10" in prompt
    assert '"""Masih ragu di tanjakan."""' in prompt
    assert '"upsellRecommendation": "... atau null"' in prompt  # literal braces survive format()


@pytest.mark.parametrize("raw", ["null", " None ", "", "NULL", None])
def test_null_like_upsell_becomes_none(monkeypatch, raw):
    install_fake_llm(
        monkeypatch,
        chat_completion(
            json.dumps({"strengths": [], "weaknesses": [], "recommendedNextFocus": "x", "upsellRecommendation": raw})
        ),
    )
    assert analyze_session_notes(_session(), "n", _cfg()).upsellRecommendation is None


def test_missing_fields_default_to_empty(monkeypatch):
    install_fake_llm(monkeypatch, chat_completion("{}"))
    assert analyze_session_notes(_session(), "n", _cfg()) == AiAnalysis()


@pytest.mark.parametrize(
    "text",
    [
        pytest.param("not json", id="invalid-json"),
        pytest.param("[]", id="json-array"),
        pytest.param('{"recommendedNextFocus": null}', id="null-focus"),
        pytest.param('{"strengths": null}', id="null-list"),
    ],
)
def test_unusable_model_output_degrades_to_stub(monkeypatch, text):
    install_fake_llm(monkeypatch, chat_completion(text))
    assert analyze_session_notes(_session(9), "n", _cfg()) == _stub_for(9)


@pytest.mark.parametrize(
    "response",
    [
        pytest.param(httpx.Response(500, text="server error"), id="http-500"),
        pytest.param(httpx.ConnectError("network down"), id="connect-error"),
        pytest.param(httpx.ReadTimeout("slow provider"), id="read-timeout"),
    ],
)
def test_provider_failure_degrades_to_stub(monkeypatch, response):
    install_fake_llm(monkeypatch, response)
    assert analyze_session_notes(_session(1), "n", _cfg()) == _stub_for(1)


def test_bare_string_for_a_list_becomes_one_item(monkeypatch):
    # Models sometimes answer a one-item list with a bare string. list() on
    # it used to save one character per bullet.
    install_fake_llm(
        monkeypatch,
        chat_completion(
            json.dumps({"strengths": "Kontrol setir baik", "weaknesses": "  ", "recommendedNextFocus": "Parkir"})
        ),
    )
    out = analyze_session_notes(_session(2), "catatan", _cfg())
    assert out.strengths == ["Kontrol setir baik"]
    assert out.weaknesses == []
    assert out.recommendedNextFocus == "Parkir"


@pytest.mark.parametrize("value", [5, {"a": 1}, True])
def test_non_list_strengths_still_degrade_to_stub(monkeypatch, value):
    install_fake_llm(monkeypatch, chat_completion(json.dumps({"strengths": value})))
    assert analyze_session_notes(_session(9), "catatan", _cfg()) == _stub_for(9)
