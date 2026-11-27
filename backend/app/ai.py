"""Session-note analysis. Uses Gemini 2.5 via the google-genai SDK when a key is
configured — in the dashboard's AI settings, else GEMINI_API_KEY — and
otherwise falls back to a deterministic stub so the
feature works with zero configuration (graceful degradation, as elsewhere in
this app)."""
import json

from .ai_config import AIConfig, from_env
from .models import AiAnalysis, Session

_PROMPT = """Anda adalah evaluator instruktur mengemudi di YPA Handayani.
Analisis catatan sesi berikut dan kembalikan HANYA JSON valid (tanpa markdown).

Konteks sesi:
- Siswa: {student}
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
Semua teks dalam Bahasa Indonesia. "upsellRecommendation" diisi hanya jika
siswa mendekati akhir paket namun masih ada kelemahan signifikan; jika tidak,
gunakan null."""


def _stub(session: Session, raw_notes: str) -> AiAnalysis:
    near_end = session.sessionNumber >= session.totalSessions - 2
    return AiAnalysis(
        strengths=["Kontrol kemudi dasar", "Kepatuhan instruksi"],
        weaknesses=["Perlu perbaikan pada saat parkir", "Masih ragu saat perpindahan gigi"],
        recommendedNextFocus="Fokus pada teknik parkir paralel dan mundur di area sempit.",
        upsellRecommendation=(
            "Siswa hampir menyelesaikan paket namun masih ada kekurangan teknis. "
            "Tawarkan paket top-up 3 sesi tambahan."
            if near_end
            else None
        ),
    )


def _as_list(value) -> list:
    """A model field that should be a list of strings, as one.

    Gemini sometimes answers a one-item list with a bare string. ``list()`` on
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

    Takes the same configuration as the chatbot so the key and model named on
    the settings screen are the ones both AI features use — two sources of
    truth for "which model does this app run?" is one too many. cfg defaults to
    the environment for callers with no database handle."""
    cfg = cfg or from_env()
    if not cfg.api_key:
        return _stub(session, raw_notes)
    try:
        from google import genai
        from google.genai import types

        client = genai.Client(api_key=cfg.api_key)
        prompt = _PROMPT.format(
            student=session.studentName,
            course=session.courseName,
            n=session.sessionNumber,
            total=session.totalSessions,
            notes=raw_notes,
        )
        resp = client.models.generate_content(
            model=cfg.model,
            contents=prompt,
            config=types.GenerateContentConfig(response_mime_type="application/json"),
        )
        data = json.loads(resp.text)
        upsell = data.get("upsellRecommendation")
        if isinstance(upsell, str) and upsell.strip().lower() in ("null", "none", ""):
            upsell = None
        return AiAnalysis(
            strengths=_as_list(data.get("strengths", [])),
            weaknesses=_as_list(data.get("weaknesses", [])),
            recommendedNextFocus=data.get("recommendedNextFocus", ""),
            upsellRecommendation=upsell,
        )
    except Exception:
        # Any SDK/network/parse failure degrades to the deterministic stub.
        return _stub(session, raw_notes)
