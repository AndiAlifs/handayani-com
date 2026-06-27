"""WhatsApp chatbot reply generation (internal AI service, Phase 3).

Mirrors ai.py: uses Gemini via the google-genai SDK when GEMINI_API_KEY is set;
otherwise falls back to a deterministic defer-to-human reply so the bot stays
safe with zero configuration (graceful degradation, as elsewhere in this app).
The reply text is customer-facing and carries NO source markers; cited source
ids are returned separately for audit only."""
import json
import os

from .models import ChatReply

_CONTACT = "082191927620 atau 082193234971"

_FALLBACK = ChatReply(
    reply=(
        "Maaf, saat ini kami belum dapat menjawab pertanyaan Anda secara otomatis. "
        f"Silakan hubungi tim kami melalui WhatsApp di {_CONTACT}. \U0001f64f"
    ),
    citations=[],
)

_PROMPT = """Anda adalah asisten WhatsApp YPA Handayani yang membantu calon siswa
mendapatkan informasi tentang kursus, harga, instruktur, dan mekanisme pembuatan SIM.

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


def _parse_reply(data: dict) -> ChatReply:
    reply = str(data.get("reply", "")).strip()
    if not reply:
        return _FALLBACK
    citations = data.get("citations")
    if not isinstance(citations, list):
        citations = []
    return ChatReply(reply=reply, citations=[str(c) for c in citations])


def chat_reply(message: str, kb_markdown: str) -> ChatReply:
    api_key = os.getenv("GEMINI_API_KEY", "").strip()
    if not api_key or not message.strip():
        return _FALLBACK
    try:
        from google import genai
        from google.genai import types

        client = genai.Client(api_key=api_key)
        prompt = _PROMPT.format(contact=_CONTACT, kb=kb_markdown, message=message)
        resp = client.models.generate_content(
            model=os.getenv("GEMINI_MODEL", "gemini-2.5-flash"),
            contents=prompt,
            config=types.GenerateContentConfig(response_mime_type="application/json"),
        )
        return _parse_reply(json.loads(resp.text))
    except Exception:
        # Any SDK/network/parse failure degrades to the deterministic fallback.
        return _FALLBACK
