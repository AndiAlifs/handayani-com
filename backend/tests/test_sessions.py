"""POST /api/sessions/{id}/analyze and the row <-> Session mapping."""
import json

import pytest
from fastapi.testclient import TestClient

import app.database as database
import app.routers.sessions as sessions
from app.main import app
from app.models import AiAnalysis
from tests.fakes import FakeConnection, bearer, make_token

STUB_FOCUS = "Fokus pada teknik parkir paralel dan mundur di area sempit."


def _row(**overrides):
    row = {
        "id": 5,
        "studentId": 1,
        "studentName": "Budi Santoso",
        "instructorId": 2,
        "instructorName": "Pak Joko",
        "courseId": 3,
        "courseName": "SIM A Reguler",
        "startTime": "2026-11-20T08:00:00",
        "endTime": "2026-11-20T09:00:00",
        "status": "scheduled",
        "sessionNumber": 4,
        "totalSessions": 10,
        "rawNotes": None,
        "aiStrengths": None,
        "aiWeaknesses": None,
        "aiNextFocus": None,
        "aiUpsell": None,
    }
    row.update(overrides)
    return row


# ── _as_list / _row_to_session ───────────────────────────────────────────────


@pytest.mark.parametrize(
    "value,expected",
    [
        (None, []),
        ('["a", "b"]', ["a", "b"]),  # a JSON string still parses
        ("[]", []),
        (["x"], ["x"]),
        (("y", "z"), ["y", "z"]),
    ],
)
def test_as_list(value, expected):
    assert sessions._as_list(value) == expected


def test_row_without_analysis_maps_to_null_ai_analysis():
    s = sessions._row_to_session(_row())
    assert s.aiAnalysis is None
    assert s.model_dump(exclude={"aiAnalysis"}) == {
        "id": 5,
        "studentId": 1,
        "studentName": "Budi Santoso",
        "instructorId": 2,
        "instructorName": "Pak Joko",
        "courseId": 3,
        "courseName": "SIM A Reguler",
        "startTime": "2026-11-20T08:00:00",
        "endTime": "2026-11-20T09:00:00",
        "status": "scheduled",
        "sessionNumber": 4,
        "totalSessions": 10,
        "rawNotes": None,
    }


def test_stored_empty_arrays_still_map_to_null_ai_analysis():
    # "[]" is a truthy string; the gate must test the parsed lists.
    row = _row(aiStrengths="[]", aiWeaknesses="[]", aiNextFocus="", aiUpsell="  ")
    assert sessions._row_to_session(row).aiAnalysis is None


@pytest.mark.parametrize(
    "overrides,expected",
    [
        (
            {"aiStrengths": '["Setir stabil"]'},
            AiAnalysis(strengths=["Setir stabil"]),
        ),
        (
            {"aiWeaknesses": '["Parkir"]'},
            AiAnalysis(weaknesses=["Parkir"]),
        ),
        (
            {"aiNextFocus": "Tanjakan"},
            AiAnalysis(recommendedNextFocus="Tanjakan"),
        ),
        # An upsell-only analysis is real content and must not be dropped.
        (
            {"aiUpsell": "Tambah 3 sesi"},
            AiAnalysis(upsellRecommendation="Tambah 3 sesi"),
        ),
    ],
)
def test_any_stored_ai_column_produces_an_analysis(overrides, expected):
    assert sessions._row_to_session(_row(**overrides)).aiAnalysis == expected


def test_select_quotes_camelcase_aliases_and_formats_times():
    # Postgres folds an unquoted alias to lower case; _row_to_session reads the
    # exact camelCase names, so every one must be double-quoted.
    sql = sessions._SELECT
    for alias in ("studentId", "studentName", "instructorId", "instructorName", "courseId",
                  "courseName", "startTime", "endTime", "sessionNumber", "totalSessions",
                  "rawNotes", "aiStrengths", "aiWeaknesses", "aiNextFocus", "aiUpsell"):
        assert f'AS "{alias}"' in sql, alias
    assert "to_char(start_time, 'YYYY-MM-DD\"T\"HH24:MI:SS') AS \"startTime\"" in sql
    assert "to_char(end_time, 'YYYY-MM-DD\"T\"HH24:MI:SS') AS \"endTime\"" in sql
    # No literal % left: psycopg would read it as a placeholder.
    assert "%" not in sql
    assert sql.endswith("FROM sessions")


def test_fetch_one_queries_by_id():
    conn = FakeConnection([("FROM sessions", [_row()])])
    assert sessions._fetch_one(conn, 5) == _row()
    assert conn.executed == [(sessions._SELECT + " WHERE id=%s", (5,))]
    assert sessions._fetch_one(FakeConnection(), 6) is None


# ── POST /api/sessions/{id}/analyze ──────────────────────────────────────────


@pytest.fixture
def db(monkeypatch):
    """The real get_db over a fake connection, so commit/rollback is observable."""
    conn = FakeConnection(
        [("FROM sessions", [_row(sessionNumber=9)]), ("FROM ai_configs", []), ("UPDATE sessions", [{"id": 5}])]
    )
    monkeypatch.setattr(database, "get_connection", lambda: conn)
    return conn


def _analyze(session_id=5, notes="Masih ragu parkir.", token=None, **kwargs):
    headers = bearer(token or make_token(role="instructor", user_id=2))
    return TestClient(app).post(
        f"/api/sessions/{session_id}/analyze", json={"rawNotes": notes}, headers=headers, **kwargs
    )


def test_analyze_persists_stub_analysis_and_returns_completed_session(db):
    r = _analyze()

    assert r.status_code == 200
    body = r.json()
    assert body["id"] == 5
    assert body["status"] == "completed"
    assert body["rawNotes"] == "Masih ragu parkir."
    assert body["aiAnalysis"] == {
        "strengths": ["Kontrol kemudi dasar", "Kepatuhan instruksi"],
        "weaknesses": ["Parkir masih perlu dilatih", "Masih ragu saat pindah gigi"],
        "recommendedNextFocus": STUB_FOCUS,
        # Session 9 of 10 is near the end of the package.
        "upsellRecommendation": (
            "Murid hampir menyelesaikan paket, tetapi tekniknya masih perlu dilatih. "
            "Tawarkan paket tambahan 3 sesi."
        ),
    }

    select_sql, select_params = db.executed[0]
    assert select_sql.endswith("FROM sessions WHERE id=%s") and select_params == (5,)
    assert "FROM ai_configs" in db.executed[1][0]
    [(update_sql, params)] = db.sql_matching("UPDATE sessions")
    assert update_sql == (
        "UPDATE sessions SET raw_notes=%(notes)s, status='completed', "
        "ai_strengths=%(strengths)s, ai_weaknesses=%(weaknesses)s, "
        "ai_recommended_next_focus=%(focus)s, ai_upsell_recommendation=%(upsell)s "
        "WHERE id=%(id)s AND status <> 'cancelled' AND instructor_id=%(instructor)s RETURNING id"
    )
    assert params == {
        "notes": "Masih ragu parkir.",
        "strengths": json.dumps(["Kontrol kemudi dasar", "Kepatuhan instruksi"]),
        "weaknesses": json.dumps(["Parkir masih perlu dilatih", "Masih ragu saat pindah gigi"]),
        "focus": STUB_FOCUS,
        "upsell": body["aiAnalysis"]["upsellRecommendation"],
        "id": 5,
        "instructor": 2,
    }
    update_sql % params  # every named placeholder has a value
    assert (db.commits, db.rollbacks, db.closed) == (1, 0, True)


def test_analyze_uses_stored_ai_settings(monkeypatch, db):
    db.results[1] = (
        "FROM ai_configs",
        [
            {
                "chat_enabled": 0,
                "model": "m-db",
                "api_key": "db-key",
                "persona": "",
                "contact_info": "",
                "base_url": "https://api.groq.com/openai/v1",
                "api_key_base_url": "https://api.groq.com/openai/v1",
            }
        ],
    )
    seen = {}

    def fake_analyze(current, notes, cfg):
        seen.update(current=current, notes=notes, cfg=cfg)
        return AiAnalysis(strengths=["Rem halus"], recommendedNextFocus="Tanjakan")

    monkeypatch.setattr(sessions, "analyze_session_notes", fake_analyze)
    r = _analyze(notes="Catatan baru")

    assert r.status_code == 200
    assert r.json()["aiAnalysis"] == {
        "strengths": ["Rem halus"],
        "weaknesses": [],
        "recommendedNextFocus": "Tanjakan",
        "upsellRecommendation": None,
    }
    assert (seen["cfg"].base_url, seen["cfg"].api_key, seen["cfg"].model) == (
        "https://api.groq.com/openai/v1",
        "db-key",
        "m-db",
    )
    assert seen["notes"] == "Catatan baru"
    assert seen["current"].sessionNumber == 9
    [(_, params)] = db.sql_matching("UPDATE sessions")
    assert (params["weaknesses"], params["upsell"]) == ("[]", None)


def test_analyze_overwrites_previous_analysis_in_response(db):
    db.results[0] = (
        "FROM sessions",
        [_row(rawNotes="lama", aiStrengths='["lama"]', aiNextFocus="lama", status="completed")],
    )
    body = _analyze(notes="baru").json()
    assert body["rawNotes"] == "baru"
    assert body["aiAnalysis"]["strengths"] == ["Kontrol kemudi dasar", "Kepatuhan instruksi"]


def test_analyze_unknown_session_is_404_and_rolls_back(db):
    db.results[0] = ("FROM sessions", [])
    r = _analyze(session_id=999)
    assert (r.status_code, r.json()) == (404, {"detail": "Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi."})
    assert db.sql_matching("UPDATE") == []
    assert (db.commits, db.rollbacks, db.closed) == (0, 1, True)


def test_analyze_db_error_rolls_back_and_propagates(db):
    import psycopg

    db.results.insert(0, ("UPDATE sessions", psycopg.OperationalError("server closed the connection unexpectedly")))
    with pytest.raises(psycopg.OperationalError):
        _analyze()
    assert (db.commits, db.rollbacks, db.closed) == (0, 1, True)


@pytest.mark.parametrize(
    "token,detail",
    [
        (None, "Silakan masuk dulu untuk membuka fitur ini."),
        ("garbage", "Waktu masuk Anda sudah habis. Silakan masuk lagi."),
        (make_token(exp_in=-5), "Waktu masuk Anda sudah habis. Silakan masuk lagi."),
        (make_token(secret="not-the-shared-secret"), "Waktu masuk Anda sudah habis. Silakan masuk lagi."),
    ],
)
def test_analyze_requires_a_valid_token(db, token, detail):
    headers = bearer(token) if token else {}
    r = TestClient(app).post("/api/sessions/5/analyze", json={"rawNotes": "x"}, headers=headers)
    assert (r.status_code, r.json()) == (401, {"detail": detail})
    assert db.sql_matching("UPDATE") == []


def test_analyze_accepts_manager_and_the_sessions_instructor(db):
    # The fixture session belongs to instructor 2; a manager may analyze any.
    assert _analyze(token=make_token(role="manager", user_id=7)).status_code == 200
    assert _analyze(token=make_token(role="instructor", user_id=2)).status_code == 200


def test_analyze_rejects_another_instructors_session_before_writing(db):
    r = _analyze(token=make_token(role="instructor", user_id=3))
    assert (r.status_code, r.json()) == (403, {"detail": "Sesi ini milik instruktur lain. Anda hanya bisa menganalisis sesi Anda sendiri."})
    assert db.sql_matching("UPDATE") == []


def test_analyze_rejects_employee_before_writing(db):
    r = _analyze(token=make_token(role="employee"))
    assert (r.status_code, r.json()) == (403, {"detail": "Akun Anda tidak punya akses ke fitur ini."})
    assert db.sql_matching("UPDATE") == []


def test_analyze_validates_path_and_body(db):
    client = TestClient(app)
    headers = bearer(make_token())
    assert client.post("/api/sessions/abc/analyze", json={"rawNotes": "x"}, headers=headers).status_code == 422
    assert client.post("/api/sessions/5/analyze", json={}, headers=headers).status_code == 422


# ── Review pass 12 (2026-12-07) ──────────────────────────────────────────────


@pytest.mark.parametrize(
    "notes,detail",
    [
        ("", "Catatan sesi wajib diisi."),
        ("   \n\t", "Catatan sesi wajib diisi."),
        pytest.param(
            "x" * (sessions.NOTES_MAX + 1),
            "Catatan sesi paling banyak 5.000 karakter. Persingkat catatannya, lalu coba lagi.",
            id="too-long",
        ),
    ],
)
def test_analyze_refuses_blank_or_oversized_notes_before_reading_or_spending(db, monkeypatch, notes, detail):
    # Blank notes used to erase the stored ones and mark the session completed;
    # oversized ones went into the model prompt whole.
    def no_model(*_args, **_kwargs):
        raise AssertionError("the model must not be called")

    monkeypatch.setattr(sessions, "analyze_session_notes", no_model)
    r = _analyze(notes=notes)
    assert (r.status_code, r.json()) == (400, {"detail": detail})
    assert db.executed == []


def test_analyze_trims_the_notes_it_stores(db):
    r = _analyze(notes="  Masih ragu parkir.\n")
    assert r.json()["rawNotes"] == "Masih ragu parkir."
    [(_, params)] = db.sql_matching("UPDATE sessions")
    assert params["notes"] == "Masih ragu parkir."


def test_analyze_refuses_a_cancelled_session(db, monkeypatch):
    # Analyzing marks the session completed: a cancelled lesson became a
    # taught one.
    db.results[0] = ("FROM sessions", [_row(status="cancelled")])
    monkeypatch.setattr(sessions, "analyze_session_notes", lambda *a: AiAnalysis())
    r = _analyze()
    assert r.status_code == 409
    assert "dibatalkan" in r.json()["detail"]
    assert db.sql_matching("UPDATE") == []


# ── Review pass 23 (2026-12-07) ──────────────────────────────────────────────


def _changed_while_analyzing(db, monkeypatch, row_after):
    """The model call is where the session changes: the row read afterwards
    is row_after, and the conditional write finds nothing to update."""

    def analyze_then_change(*_args):
        db.results[0] = ("FROM sessions", [row_after] if row_after else [])
        db.results[2] = ("UPDATE sessions", [])
        return AiAnalysis(strengths=["Rem halus"])

    monkeypatch.setattr(sessions, "analyze_session_notes", analyze_then_change)


@pytest.mark.parametrize(
    "row_after,code,detail",
    [
        (_row(status="cancelled"), 409, "Sesi ini dibatalkan. Ubah statusnya dulu sebelum menambah catatan."),
        (_row(instructorId=3), 403, "Sesi ini milik instruktur lain. Anda hanya bisa menganalisis sesi Anda sendiri."),
        (None, 404, "Sesi ini tidak ditemukan. Muat ulang halaman, lalu coba lagi."),
    ],
    ids=["cancelled", "reassigned", "deleted"],
)
def test_analyze_does_not_overrule_a_change_made_while_it_ran(db, monkeypatch, row_after, code, detail):
    # A manager cancelled the lesson, gave it to another instructor, or
    # deleted it during the model call. The write used to mark it completed
    # with the first instructor's notes regardless.
    _changed_while_analyzing(db, monkeypatch, row_after)
    r = _analyze()
    assert (r.status_code, r.json()) == (code, {"detail": detail})
    [(update_sql, params)] = db.sql_matching("UPDATE sessions")
    assert "status <> 'cancelled'" in update_sql and "instructor_id=%(instructor)s" in update_sql
    assert params["instructor"] == 2
    assert (db.commits, db.rollbacks) == (0, 1)


def test_analyze_by_a_manager_is_not_tied_to_the_instructor(db):
    assert _analyze(token=make_token(role="manager", user_id=7)).status_code == 200
    [(update_sql, params)] = db.sql_matching("UPDATE sessions")
    assert "instructor_id" not in update_sql and "instructor" not in params
    assert "status <> 'cancelled'" in update_sql
