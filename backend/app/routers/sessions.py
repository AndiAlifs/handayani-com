"""Training session AI analysis (internal AI service).

Session CRUD (list/create/update/delete) now lives in the Go gateway; this
service only runs the LLM analysis and persists the result. Analyze requires
a manager or instructor token: it writes the notes and status and spends the
LLM budget, so an employee token must not reach it. The four ai_* columns map to a nested AiAnalysis object
on the wire (`aiAnalysis`, or null when empty) to match the Angular Session
interface. psycopg decodes the jsonb columns into Python lists; _as_list also
accepts a JSON string, so a row read any other way still parses."""
import json
from typing import Optional

from fastapi import APIRouter, Depends, HTTPException, status
from psycopg import Connection

from ..ai import analyze_session_notes
from ..ai_config import load as load_ai_config
from ..auth import TokenUser, require_roles
from ..database import get_db
from ..models import AiAnalysis, AnalyzeRequest, Session

router = APIRouter(prefix="/api/sessions", tags=["sessions"])

# Notes go into the model prompt whole, so their size is spend. Far above
# what an instructor types after a lesson; the dashboard's textarea has the
# same limit.
NOTES_MAX = 5000

# The camelCase aliases are double-quoted: Postgres folds an unquoted alias to
# lower case, and _row_to_session reads them by their exact names.
_SELECT = (
    'SELECT id, student_id AS "studentId", student_name AS "studentName", '
    'instructor_id AS "instructorId", instructor_name AS "instructorName", '
    'course_id AS "courseId", course_name AS "courseName", '
    """to_char(start_time, 'YYYY-MM-DD"T"HH24:MI:SS') AS "startTime", """
    """to_char(end_time, 'YYYY-MM-DD"T"HH24:MI:SS') AS "endTime", """
    'status, session_number AS "sessionNumber", total_sessions AS "totalSessions", '
    'raw_notes AS "rawNotes", ai_strengths AS "aiStrengths", ai_weaknesses AS "aiWeaknesses", '
    'ai_recommended_next_focus AS "aiNextFocus", ai_upsell_recommendation AS "aiUpsell" '
    "FROM sessions"
)


def _as_list(value) -> list[str]:
    if value is None:
        return []
    if isinstance(value, str):
        return json.loads(value)
    return list(value)


def _row_to_session(row: dict) -> Session:
    analysis = None
    # Gate on the parsed content, not the raw columns: a stored empty array is
    # the string "[]", which is truthy, so testing the raw value would wrongly
    # emit an empty aiAnalysis object instead of null.
    focus = row["aiNextFocus"] or ""
    strengths = _as_list(row["aiStrengths"])
    weaknesses = _as_list(row["aiWeaknesses"])
    # An upsell-only analysis is still real content — include it in the gate so
    # it is not silently dropped to a null aiAnalysis.
    upsell = (row["aiUpsell"] or "").strip()
    if focus or strengths or weaknesses or upsell:
        analysis = AiAnalysis(
            strengths=strengths,
            weaknesses=weaknesses,
            recommendedNextFocus=focus,
            upsellRecommendation=row["aiUpsell"],
        )
    return Session(
        id=row["id"],
        studentId=row["studentId"],
        studentName=row["studentName"],
        instructorId=row["instructorId"],
        instructorName=row["instructorName"],
        courseId=row["courseId"],
        courseName=row["courseName"],
        startTime=row["startTime"],
        endTime=row["endTime"],
        status=row["status"],
        sessionNumber=row["sessionNumber"],
        totalSessions=row["totalSessions"],
        rawNotes=row["rawNotes"],
        aiAnalysis=analysis,
    )


def _fetch_one(db: Connection, session_id: int) -> Optional[dict]:
    with db.cursor() as cur:
        cur.execute(_SELECT + " WHERE id=%s", (session_id,))
        return cur.fetchone()


def _refuse_changed_session(db: Connection, session_id: int) -> None:
    """Raises the error for a session that changed while it was analyzed,
    so the write found nothing it was still allowed to update."""
    row = _fetch_one(db, session_id)
    if row is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi.")
    if row["status"] == "cancelled":
        raise HTTPException(
            status_code=status.HTTP_409_CONFLICT,
            detail="Sesi ini dibatalkan. Ubah statusnya dulu sebelum menambah catatan.",
        )
    raise HTTPException(status_code=status.HTTP_403_FORBIDDEN, detail="Sesi ini milik instruktur lain. Anda hanya bisa menganalisis sesi Anda sendiri.")


@router.post("/{session_id}/analyze", response_model=Session)
def analyze_session(session_id: int, body: AnalyzeRequest, db: Connection = Depends(get_db), user: TokenUser = Depends(require_roles("manager", "instructor"))):
    # Checked before anything is read or spent. Blank notes used to replace the
    # stored ones with nothing, mark the session completed and still call the
    # model; the messages are Indonesian because the dashboard shows them.
    notes = body.rawNotes.strip()
    if not notes:
        raise HTTPException(status_code=status.HTTP_400_BAD_REQUEST, detail="Catatan sesi wajib diisi.")
    if len(notes) > NOTES_MAX:
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail=(
                f"Catatan sesi paling banyak {NOTES_MAX:,} karakter.".replace(",", ".")
                + " Persingkat catatannya, lalu coba lagi."
            ),
        )
    row = _fetch_one(db, session_id)
    if row is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi.")
    # An instructor analyzes only their own sessions. Every other session write
    # in the gateway is manager-only, and this one replaces the notes and the
    # status, so without the check any instructor could overwrite a
    # colleague's session from the shared list.
    if user.role == "instructor" and row["instructorId"] != user.userId:
        raise HTTPException(status_code=status.HTTP_403_FORBIDDEN, detail="Sesi ini milik instruktur lain. Anda hanya bisa menganalisis sesi Anda sendiri.")
    # Analyzing marks the session completed, which turned a cancelled lesson
    # into a taught one. A manager reopens it in the gateway first.
    if row["status"] == "cancelled":
        raise HTTPException(
            status_code=status.HTTP_409_CONFLICT,
            detail="Sesi ini dibatalkan. Ubah statusnya dulu sebelum menambah catatan.",
        )
    current = _row_to_session(row)
    analysis = analyze_session_notes(current, notes, load_ai_config(db))
    # The model call takes seconds (up to two 25 s attempts), and the checks
    # above were made on the row as it was before it. The write repeats them,
    # so a manager who cancels the lesson, or hands it to another instructor,
    # while the analysis runs is not overruled by it: the session used to come
    # back completed with the first instructor's notes.
    params = {
        "notes": notes,
        "strengths": json.dumps(analysis.strengths),
        "weaknesses": json.dumps(analysis.weaknesses),
        "focus": analysis.recommendedNextFocus,
        "upsell": analysis.upsellRecommendation,
        "id": session_id,
    }
    where = "WHERE id=%(id)s AND status <> 'cancelled'"
    if user.role == "instructor":
        where += " AND instructor_id=%(instructor)s"
        params["instructor"] = user.userId
    with db.cursor() as cur:
        cur.execute(
            "UPDATE sessions SET raw_notes=%(notes)s, status='completed', "
            "ai_strengths=%(strengths)s, ai_weaknesses=%(weaknesses)s, "
            "ai_recommended_next_focus=%(focus)s, ai_upsell_recommendation=%(upsell)s "
            + where
            + " RETURNING id",
            params,
        )
        written = cur.fetchone()
    if written is None:
        _refuse_changed_session(db, session_id)
    current.rawNotes = notes
    current.status = "completed"
    current.aiAnalysis = analysis
    return current
