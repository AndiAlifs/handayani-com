"""WhatsApp chatbot reply generation (internal AI service, Phase 3).

Mirrors ai.py: uses Gemini via the google-genai SDK when a key is configured —
in the dashboard's AI settings, else GEMINI_API_KEY — and otherwise falls back
to a deterministic defer-to-human reply, so the bot stays safe with zero
configuration (graceful degradation, as elsewhere in this app).
The reply text is customer-facing and carries NO source markers; cited source
ids are returned separately for audit only."""
import json

from .ai_config import AIConfig, from_env
from .models import ChatReply


def _fallback(contact: str) -> ChatReply:
    """The deterministic defer-to-human reply.

    Built per call rather than kept as a module constant so it carries the
    contact number from settings. It used to be hardcoded here, which meant an
    office that changed its number could not correct this text without a
    redeploy — and this is the text most customers see, since it is what every
    failure path returns."""
    return ChatReply(
        reply=(
            "Maaf, saat ini kami belum dapat menjawab pertanyaan Anda secara otomatis. "
            f"Silakan hubungi tim kami melalui WhatsApp di {contact}. 🙏"
        ),
        citations=[],
    )


# The {persona} block is manager-editable; everything else is not.
#
# The split is the whole point. Tone and identity are copy, and the people who
# own the copy should be able to change them. The grounding rules, the knowledge
# base and the JSON contract are load-bearing: rule 2 is the only thing standing
# between a customer and an invented course fee, and the contract is how the
# reply gets parsed at all. Neither belongs in a textarea.
_PROMPT = """{persona}

ATURAN:
1. Jawab HANYA berdasarkan Basis Pengetahuan di bawah.
2. Jika informasinya tidak ada di Basis Pengetahuan, JANGAN mengarang — arahkan calon
   siswa ke kontak resmi: {contact}.
3. Jangan menjawab pertanyaan di luar konteks YPA Handayani.
4. Jawab dalam Bahasa Indonesia, sopan dan ringkas (maksimal 3 paragraf).

Kembalikan HANYA JSON valid (tanpa markdown) dengan struktur persis:
{{"reply": "...jawaban untuk pelanggan, TANPA tanda sumber seperti [#kursus-3]...", "citations": ["kursus-3"]}}
"citations" berisi sourceId fakta yang Anda kutip (lihat tanda [#...] pada Basis
Pengetahuan); gunakan [] jika Anda tidak mengutip apa pun.

BASIS PENGETAHUAN:
\"\"\"{kb}\"\"\"

PERTANYAAN PELANGGAN:
\"\"\"{message}\"\"\""""


def _parse_reply(data: dict, contact: str) -> ChatReply:
    reply = str(data.get("reply", "")).strip()
    if not reply:
        return _fallback(contact)
    citations = data.get("citations")
    if not isinstance(citations, list):
        citations = []
    return ChatReply(reply=reply, citations=[str(c) for c in citations])


def chat_reply(message: str, kb_markdown: str, cfg: AIConfig | None = None) -> ChatReply:
    """Answer one customer message, grounded in the knowledge base.

    cfg defaults to the environment so a caller with no database handle still
    works; the router passes the stored settings."""
    cfg = cfg or from_env()
    if not cfg.api_key or not message.strip():
        return _fallback(cfg.contact)
    try:
        from google import genai
        from google.genai import types

        client = genai.Client(api_key=cfg.api_key)
        prompt = _PROMPT.format(
            persona=cfg.persona, contact=cfg.contact, kb=kb_markdown, message=message
        )
        resp = client.models.generate_content(
            model=cfg.model,
            contents=prompt,
            config=types.GenerateContentConfig(response_mime_type="application/json"),
        )
        return _parse_reply(json.loads(resp.text), cfg.contact)
    except Exception:
        # Any SDK/network/parse failure degrades to the deterministic fallback.
        return _fallback(cfg.contact)
