from app.wa_ai import chat_reply, _parse_reply, _FALLBACK


def test_chat_reply_without_api_key_defers(monkeypatch):
    monkeypatch.delenv("GEMINI_API_KEY", raising=False)
    out = chat_reply("Berapa biaya SIM A?", "BASIS PENGETAHUAN: ...")
    assert out.citations == []
    assert "082191927620" in out.reply


def test_chat_reply_blank_message_defers(monkeypatch):
    monkeypatch.setenv("GEMINI_API_KEY", "fake-key")
    out = chat_reply("   ", "KB")
    assert out.reply == _FALLBACK.reply


def test_parse_reply_extracts_reply_and_citations():
    out = _parse_reply({"reply": "Biaya kursus SIM A adalah Rp...", "citations": ["kursus-3"]})
    assert out.reply.startswith("Biaya")
    assert out.citations == ["kursus-3"]


def test_parse_reply_empty_reply_falls_back():
    out = _parse_reply({"reply": "   ", "citations": []})
    assert out.reply == _FALLBACK.reply


def test_parse_reply_coerces_non_list_citations():
    out = _parse_reply({"reply": "Halo", "citations": "kursus-3"})
    assert out.citations == []
