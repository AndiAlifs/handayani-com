"""WhatsApp chatbot reply generation (internal AI service, Phase 3).

Mirrors ai.py: calls the configured OpenAI-compatible provider — from the
dashboard's AI settings, else AI_BASE_URL / AI_API_KEY / AI_MODEL — and
otherwise falls back to a deterministic defer-to-human reply, so the bot stays
safe with zero configuration (graceful degradation, as elsewhere in this app).
The reply text is customer-facing and carries NO source markers; cited source
ids are returned separately for audit only."""
import re

from .ai_config import AIConfig, from_env
from .ai_metrics import fallback_reason, record_citations, record_llm, record_outcome, set_kb_size
from .ai_trace import ai_trace
from .llm import complete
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
            "Maaf, pertanyaan Anda belum bisa kami jawab secara otomatis. "
            f"Silakan hubungi tim kami lewat WhatsApp di {contact}. 🙏"
        ),
        citations=[],
        fallback=True,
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
   murid ke kontak resmi: {contact}.
3. Jangan menjawab pertanyaan di luar konteks YPA Handayani.
4. Jawab dalam Bahasa Indonesia, sopan dan ringkas (maksimal 3 paragraf).
5. Sapa dengan "Anda", bukan "kamu". Tulis kalimat pendek dan aktif, jangan
   mendesak, dan pakai paling banyak satu tanda seru.

Kembalikan HANYA JSON valid (tanpa markdown) dengan struktur persis:
{{"reply": "...jawaban untuk pelanggan, TANPA tanda sumber seperti [#kursus-3]...", "citations": ["kursus-3"]}}
"citations" berisi sourceId fakta yang Anda kutip (lihat tanda [#...] pada Basis
Pengetahuan); gunakan [] jika Anda tidak mengutip apa pun.

BASIS PENGETAHUAN:
\"\"\"{kb}\"\"\"

PERTANYAAN PELANGGAN:
\"\"\"{message}\"\"\""""


# A source marker as the knowledge base writes it, `[#kursus-3]`, with the
# backticks the KB header shows it in. The KB tells the model to name its
# sources and puts a marker beside every fact, so models copy them into the
# reply however firmly the prompt says not to; the customer would read them.
_SOURCE_MARKER = re.compile(r"[ \t]*`?\[#([\w.-]+)\]`?")

# The longest customer message put into a prompt. WhatsApp allows 65,536
# characters, and every one of them is billed as input tokens.
MAX_MESSAGE_CHARS = 2000


def _prompt_message(message: str) -> str:
    """The customer's text as it goes into the prompt: capped, and unable to
    close the triple-quoted block it sits in and write its own rules after it."""
    text = message.strip()
    if len(text) > MAX_MESSAGE_CHARS:
        text = text[:MAX_MESSAGE_CHARS] + "…"
    return text.replace('"""', "'''")


def _parse_reply(data: dict, contact: str) -> ChatReply:
    raw = data.get("reply")
    # Only text is a reply. {"reply": null} used to reach the customer as the
    # word "None", and an object as its Python repr.
    if not isinstance(raw, str):
        return _fallback(contact)
    inline = _SOURCE_MARKER.findall(raw)
    reply = _SOURCE_MARKER.sub("", raw).strip()
    if not reply:
        return _fallback(contact)
    citations = data.get("citations")
    if not isinstance(citations, list):
        citations = []
    cited = [str(c) for c in citations]
    # A marker the model wrote inline is still a citation, kept for the audit.
    cited += [c for c in dict.fromkeys(inline) if c not in cited]
    return ChatReply(reply=reply, citations=cited)


def chat_reply(
    message: str,
    kb_markdown: str,
    cfg: AIConfig | None = None,
    conversation_id: str | None = None,
) -> ChatReply:
    """Answer one customer message, grounded in the knowledge base.

    cfg defaults to the environment so a caller with no database handle still
    works; the router passes the stored settings."""
    set_kb_size(kb_markdown)
    cfg = cfg or from_env()
    with ai_trace("yani.chat", session_id=conversation_id, input={"message": message}) as trace:
        if not cfg.usable:
            record_outcome("chat", "fallback", "no_key")
            fb = _fallback(cfg.contact)
            trace.finish(fb.model_dump(), outcome="fallback", reason="no_key")
            return fb
        if not message.strip():
            record_outcome("chat", "fallback", "empty_message")
            fb = _fallback(cfg.contact)
            trace.finish(fb.model_dump(), outcome="fallback", reason="empty_message")
            return fb
        prompt = _PROMPT.format(
            persona=cfg.persona, contact=cfg.contact, kb=kb_markdown,
            message=_prompt_message(message),
        )
        res = None
        try:
            res = complete(cfg, prompt)
            record_llm("chat", cfg, res)
            trace.generation(cfg, prompt, res, None)
            parsed = _parse_reply(res.data, cfg.contact)
            if parsed.fallback:
                record_outcome("chat", "fallback", "empty_reply")
                trace.finish(parsed.model_dump(), outcome="fallback", reason="empty_reply")
            else:
                record_outcome("chat", "ok")
                record_citations(parsed.citations)
                trace.finish(parsed.model_dump(), outcome="ok")
            return parsed
        except Exception as exc:
            # Any HTTP/network/parse failure degrades to the deterministic fallback.
            if res is None:
                trace.generation(cfg, prompt, None, exc)
            reason = fallback_reason(exc)
            record_outcome("chat", "fallback", reason)
            fb = _fallback(cfg.contact)
            trace.finish(fb.model_dump(), outcome="fallback", reason=reason)
            return fb
