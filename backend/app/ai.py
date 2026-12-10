"""Session-note analysis. Calls the configured OpenAI-compatible provider —
from the dashboard's AI settings, else AI_BASE_URL / AI_API_KEY / AI_MODEL —
and otherwise falls back to a deterministic stub so the feature works with zero
configuration (graceful degradation, as elsewhere in this app)."""
from .ai_config import AIConfig, from_env
from .ai_metrics import fallback_reason, record_llm, record_outcome
from .ai_trace import ai_trace
from .llm import complete
from .models import AiAnalysis, Session

_PROMPT = """Anda adalah evaluator instruktur mengemudi di YPA Handayani.
Analisis catatan sesi berikut dan kembalikan HANYA JSON valid (tanpa markdown).

Konteks sesi:
- Murid: {student}
- Kursus: {course}
- Sesi ke-{n} dari {total}

Catatan instruktur:
\"\"\"{notes}\"\"\"

Kembalikan JSON dengan struktur persis:
{{
  "strengths": ["..."],
  "weaknesses": ["..."],
  "recommendedNextFocus": "...",
  "upsellRecommendation": "... atau null"
}}
Semua teks dalam Bahasa Indonesia: kalimat pendek dan lugas, sebut peserta
"murid" (bukan "siswa"), tanpa tanda seru. "upsellRecommendation" diisi hanya jika
murid mendekati akhir paket namun masih ada kelemahan signifikan; jika tidak,
gunakan null."""


def _stub(session: Session, raw_notes: str) -> AiAnalysis:
    near_end = session.sessionNumber >= session.totalSessions - 2
    return AiAnalysis(
        strengths=["Kontrol kemudi dasar", "Kepatuhan instruksi"],
        weaknesses=["Parkir masih perlu dilatih", "Masih ragu saat pindah gigi"],
        recommendedNextFocus="Fokus pada teknik parkir paralel dan mundur di area sempit.",
        upsellRecommendation=(
            "Murid hampir menyelesaikan paket, tetapi tekniknya masih perlu dilatih. "
            "Tawarkan paket tambahan 3 sesi."
            if near_end
            else None
        ),
    )


def _as_list(value) -> list:
    """A model field that should be a list of strings, as one.

    Models sometimes answer a one-item list with a bare string. ``list()`` on
    that string split it into single characters, which were then saved to
    sessions.ai_* and shown as one letter per bullet. Anything else that is
    not a list (null, a number, an object) is still unusable output: it raises,
    and the caller degrades to the deterministic stub as before.
    """
    if isinstance(value, str):
        return [value] if value.strip() else []
    if isinstance(value, (list, tuple)):
        return list(value)
    raise TypeError(f"expected a list, got {type(value).__name__}")


def analyze_session_notes(
    session: Session, raw_notes: str, cfg: AIConfig | None = None
) -> AiAnalysis:
    """Summarise a session's notes.

    Takes the same configuration as the chatbot so the provider, key and model
    named on the settings screen are the ones both AI features use — two sources
    of truth for "which model does this app run?" is one too many. cfg defaults
    to the environment for callers with no database handle."""
    cfg = cfg or from_env()
    with ai_trace(
        "session.analysis",
        session_id=None,
        input={"session_id": session.id, "notes": raw_notes},
    ) as trace:
        if not cfg.usable:
            record_outcome("analysis", "stub", "no_key")
            stub = _stub(session, raw_notes)
            trace.finish(stub.model_dump(), outcome="stub", reason="no_key")
            return stub
        prompt = _PROMPT.format(
            student=session.studentName,
            course=session.courseName,
            n=session.sessionNumber,
            total=session.totalSessions,
            notes=raw_notes,
        )
        res = None
        try:
            res = complete(cfg, prompt)
            record_llm("analysis", cfg, res)
            trace.generation(cfg, prompt, res, None)
            data = res.data
            upsell = data.get("upsellRecommendation")
            if isinstance(upsell, str) and upsell.strip().lower() in ("null", "none", ""):
                upsell = None
            analysis = AiAnalysis(
                strengths=_as_list(data.get("strengths", [])),
                weaknesses=_as_list(data.get("weaknesses", [])),
                recommendedNextFocus=data.get("recommendedNextFocus", ""),
                upsellRecommendation=upsell,
            )
            record_outcome("analysis", "ok")
            trace.finish(analysis.model_dump(), outcome="ok")
            return analysis
        except Exception as exc:
            # Any HTTP/network/parse failure degrades to the deterministic stub.
            if res is None:
                trace.generation(cfg, prompt, None, exc)
            reason = fallback_reason(exc)
            record_outcome("analysis", "stub", reason)
            stub = _stub(session, raw_notes)
            trace.finish(stub.model_dump(), outcome="stub", reason=reason)
            return stub
