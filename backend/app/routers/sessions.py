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


@router.post("/{session_id}/analyze", response_model=Session)
def analyze_session(session_id: int, body: AnalyzeRequest, db: Connection = Depends(get_db), user: TokenUser = Depends(require_roles("manager", "instructor"))):
    row = _fetch_one(db, session_id)
    if row is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Session not found")
    # An instructor analyzes only their own sessions. Every other session write
    # in the gateway is manager-only, and this one replaces the notes and the
    # status, so without the check any instructor could overwrite a
    # colleague's session from the shared list.
    if user.role == "instructor" and row["instructorId"] != user.userId:
        raise HTTPException(status_code=status.HTTP_403_FORBIDDEN, detail="Not your session")
    current = _row_to_session(row)
    analysis = analyze_session_notes(current, body.rawNotes, load_ai_config(db))
    with db.cursor() as cur:
        cur.execute(
            "UPDATE sessions SET raw_notes=%(notes)s, status='completed', "
            "ai_strengths=%(strengths)s, ai_weaknesses=%(weaknesses)s, "
            "ai_recommended_next_focus=%(focus)s, ai_upsell_recommendation=%(upsell)s "
            "WHERE id=%(id)s",
            {
                "notes": body.rawNotes,
                "strengths": json.dumps(analysis.strengths),
                "weaknesses": json.dumps(analysis.weaknesses),
                "focus": analysis.recommendedNextFocus,
                "upsell": analysis.upsellRecommendation,
                "id": session_id,
            },
        )
    current.rawNotes = body.rawNotes
    current.status = "completed"
    current.aiAnalysis = analysis
    return current
