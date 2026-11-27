"""Session-note analysis: Gemini when a key is configured, else a deterministic stub."""
import json

import pytest

from app.ai import _stub, analyze_session_notes
from app.ai_config import DEFAULT_MODEL, AIConfig
from app.models import AiAnalysis, Session
from tests.fakes import block_genai, install_fake_genai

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


def _cfg(api_key="key-1", model="gemini-test"):
    return AIConfig(api_key=api_key, model=model, persona="p", contact="c", chat_enabled=False)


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


def test_without_api_key_returns_stub_and_never_loads_sdk(monkeypatch):
    calls = install_fake_genai(monkeypatch, text="{}")
    assert analyze_session_notes(_session(9), "catatan", _cfg(api_key="")) == _stub_for(9)
    assert calls.api_key is None


def test_defaults_to_environment_config(monkeypatch):
    # No cfg and no GEMINI_API_KEY: the stub.
    assert analyze_session_notes(_session(2), "catatan") == _stub_for(2)
    # No cfg but GEMINI_API_KEY set: Gemini with the env key and default model.
    monkeypatch.setenv("GEMINI_API_KEY", "env-key")
    calls = install_fake_genai(monkeypatch, text=json.dumps({"strengths": ["Rem halus"]}))
    out = analyze_session_notes(_session(2), "catatan")
    assert out.strengths == ["Rem halus"]
    assert (calls.api_key, calls.model) == ("env-key", DEFAULT_MODEL)


def test_gemini_result_is_parsed_and_prompt_carries_session_context(monkeypatch):
    calls = install_fake_genai(
        monkeypatch,
        text=json.dumps(
            {
                "strengths": ["Kontrol setir stabil"],
                "weaknesses": ["Parkir mundur", "Tanjakan"],
                "recommendedNextFocus": "Latihan tanjakan",
                "upsellRecommendation": "Tambah 2 sesi",
            }
        ),
    )
    out = analyze_session_notes(_session(9, 10), "Masih ragu di tanjakan.", _cfg())

    assert out == AiAnalysis(
        strengths=["Kontrol setir stabil"],
        weaknesses=["Parkir mundur", "Tanjakan"],
        recommendedNextFocus="Latihan tanjakan",
        upsellRecommendation="Tambah 2 sesi",
    )
    assert (calls.api_key, calls.model) == ("key-1", "gemini-test")
    assert calls.config.kwargs == {"response_mime_type": "application/json"}
    prompt = calls.contents
    assert "- Siswa: Budi Santoso\n- Kursus: SIM A Reguler\n- Sesi ke-9 dari 10" in prompt
    assert '"""Masih ragu di tanjakan."""' in prompt
    assert '"upsellRecommendation": "... atau null"' in prompt  # literal braces survive format()


@pytest.mark.parametrize("raw", ["null", " None ", "", "NULL", None])
def test_null_like_upsell_becomes_none(monkeypatch, raw):
    install_fake_genai(
        monkeypatch,
        text=json.dumps({"strengths": [], "weaknesses": [], "recommendedNextFocus": "x", "upsellRecommendation": raw}),
    )
    assert analyze_session_notes(_session(), "n", _cfg()).upsellRecommendation is None


def test_missing_fields_default_to_empty(monkeypatch):
    install_fake_genai(monkeypatch, text="{}")
    assert analyze_session_notes(_session(), "n", _cfg()) == AiAnalysis()


@pytest.mark.parametrize(
    "text",
    [
        pytest.param("```json\n{}\n```", id="markdown-fenced"),
        pytest.param("[]", id="json-array"),
        pytest.param('{"recommendedNextFocus": null}', id="null-focus"),
        pytest.param('{"strengths": null}', id="null-list"),
    ],
)
def test_unusable_model_output_degrades_to_stub(monkeypatch, text):
    install_fake_genai(monkeypatch, text=text)
    assert analyze_session_notes(_session(9), "n", _cfg()) == _stub_for(9)


def test_sdk_error_degrades_to_stub(monkeypatch):
    install_fake_genai(monkeypatch, error=ConnectionError("network down"))
    assert analyze_session_notes(_session(1), "n", _cfg()) == _stub_for(1)


def test_missing_sdk_degrades_to_stub(monkeypatch):
    block_genai(monkeypatch)
    assert analyze_session_notes(_session(8), "n", _cfg()) == _stub_for(8)


def test_bare_string_for_a_list_becomes_one_item(monkeypatch):
    # Gemini sometimes answers a one-item list with a bare string. list() on
    # it used to save one character per bullet.
    install_fake_genai(
        monkeypatch,
        text=json.dumps({"strengths": "Kontrol setir baik", "weaknesses": "  ", "recommendedNextFocus": "Parkir"}),
    )
    out = analyze_session_notes(_session(2), "catatan", _cfg())
    assert out.strengths == ["Kontrol setir baik"]
    assert out.weaknesses == []
    assert out.recommendedNextFocus == "Parkir"


@pytest.mark.parametrize("value", [5, {"a": 1}, True])
def test_non_list_strengths_still_degrade_to_stub(monkeypatch, value):
    install_fake_genai(monkeypatch, text=json.dumps({"strengths": value}))
    assert analyze_session_notes(_session(9), "catatan", _cfg()) == _stub_for(9)
