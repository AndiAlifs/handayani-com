import json

from app.ai_config import DEFAULT_CONTACT, DEFAULT_MODEL, DEFAULT_PERSONA, AIConfig
from app.wa_ai import _fallback, _parse_reply, chat_reply
from tests.fakes import block_genai, install_fake_genai


def _cfg(**overrides):
    values = dict(
        api_key="key-123",
        model="gemini-test",
        persona="Anda adalah Yani (persona uji).",
        contact="0811-TEST",
        chat_enabled=True,
    )
    values.update(overrides)
    return AIConfig(**values)


def test_chat_reply_without_api_key_defers(monkeypatch):
    monkeypatch.delenv("GEMINI_API_KEY", raising=False)
    out = chat_reply("Berapa biaya SIM A?", "BASIS PENGETAHUAN: ...")
    assert out.citations == []
    assert "082191927620" in out.reply


def test_chat_reply_blank_message_defers(monkeypatch):
    monkeypatch.setenv("GEMINI_API_KEY", "fake-key")
    calls = install_fake_genai(monkeypatch, text='{"reply": "should not be used"}')
    out = chat_reply("   ", "KB")
    assert out.reply == _fallback(DEFAULT_CONTACT).reply
    assert calls.api_key is None  # the SDK was never touched


def test_parse_reply_extracts_reply_and_citations():
    out = _parse_reply({"reply": "Biaya kursus SIM A adalah Rp...", "citations": ["kursus-3"]}, "0800")
    assert out.reply.startswith("Biaya")
    assert out.citations == ["kursus-3"]


def test_parse_reply_empty_reply_falls_back():
    out = _parse_reply({"reply": "   ", "citations": []}, "0800")
    assert out.reply == _fallback("0800").reply


def test_parse_reply_coerces_non_list_citations():
    out = _parse_reply({"reply": "Halo", "citations": "kursus-3"}, "0800")
    assert out.citations == []


def test_parse_reply_strips_reply_and_stringifies_citations():
    out = _parse_reply({"reply": "  Halo Kak  ", "citations": [3, "mekanisme-1"]}, "0800")
    assert out.reply == "Halo Kak"
    assert out.citations == ["3", "mekanisme-1"]


def test_parse_reply_missing_reply_falls_back():
    assert _parse_reply({"citations": ["kursus-1"]}, "0800") == _fallback("0800")


def test_fallback_carries_the_configured_contact_and_no_citations():
    out = _fallback("0812-3456")
    assert "0812-3456" in out.reply
    assert out.reply.startswith("Maaf, saat ini kami belum dapat menjawab")
    assert out.citations == []


def test_chat_reply_env_config_uses_default_contact(monkeypatch):
    # No cfg passed: from_env() supplies the default contact for the fallback.
    out = chat_reply("Halo", "KB")
    assert out == _fallback(DEFAULT_CONTACT)


def test_chat_reply_calls_gemini_with_grounded_prompt(monkeypatch):
    calls = install_fake_genai(
        monkeypatch,
        text=json.dumps({"reply": "Biaya SIM A Rp1.500.000.", "citations": ["kursus-3"]}),
    )
    out = chat_reply("Berapa biaya SIM A?", "- Kursus SIM A [#kursus-3]", _cfg())

    assert out.reply == "Biaya SIM A Rp1.500.000."
    assert out.citations == ["kursus-3"]
    assert calls.api_key == "key-123"
    assert calls.model == "gemini-test"
    assert calls.config.kwargs == {"response_mime_type": "application/json"}
    prompt = calls.contents
    assert prompt.startswith("Anda adalah Yani (persona uji).\n\nATURAN:")
    assert "arahkan calon\n   siswa ke kontak resmi: 0811-TEST." in prompt
    assert '"""- Kursus SIM A [#kursus-3]"""' in prompt
    assert prompt.endswith('PERTANYAAN PELANGGAN:\n"""Berapa biaya SIM A?"""')
    # The literal JSON contract survives str.format (doubled braces).
    assert '{"reply": "...jawaban untuk pelanggan' in prompt


def test_chat_reply_env_key_and_default_persona(monkeypatch):
    monkeypatch.setenv("GEMINI_API_KEY", "  env-key  ")
    calls = install_fake_genai(monkeypatch, text='{"reply": "Halo Kak", "citations": []}')
    out = chat_reply("Halo", "KB")
    assert out.reply == "Halo Kak"
    assert calls.api_key == "env-key"
    assert calls.model == DEFAULT_MODEL
    assert calls.contents.startswith(DEFAULT_PERSONA)


def test_chat_reply_sdk_error_falls_back_with_configured_contact(monkeypatch):
    install_fake_genai(monkeypatch, error=RuntimeError("quota exceeded"))
    assert chat_reply("Halo", "KB", _cfg()) == _fallback("0811-TEST")


def test_chat_reply_non_json_response_falls_back(monkeypatch):
    install_fake_genai(monkeypatch, text="Maaf, saya tidak bisa membantu.")
    assert chat_reply("Halo", "KB", _cfg()) == _fallback("0811-TEST")


def test_chat_reply_blank_model_reply_falls_back(monkeypatch):
    install_fake_genai(monkeypatch, text='{"reply": "", "citations": ["kursus-1"]}')
    assert chat_reply("Halo", "KB", _cfg()) == _fallback("0811-TEST")


def test_chat_reply_without_sdk_installed_falls_back(monkeypatch):
    block_genai(monkeypatch)
    assert chat_reply("Halo", "KB", _cfg()) == _fallback("0811-TEST")
