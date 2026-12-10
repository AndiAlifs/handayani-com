"""RAG knowledge sync: the flattened markdown/JSON knowledge base and the
instructor fetch from the Go gateway (manager service account)."""
import json
import logging
import re
import time
from datetime import datetime

import httpx
import pytest
from fastapi.testclient import TestClient

import app.database as database
from app.main import app
from app.routers import rag
from tests.fakes import FakeConnection, FakeGo

COURSE_ROWS = [
    {
        "id": 3,
        "category": "SIM A",
        "program_type": "Reguler",
        "specifics": "Mobil manual",
        "duration": "10 sesi",
        "price": 1500000,
        "registration_fee": 100000,
        "remarks": "Termasuk ujian",
        "updated_at": datetime(2026, 11, 2, 14, 30),
    },
    {
        "id": 4,
        "category": "SIM C",
        "program_type": "Kilat",
        "specifics": "Motor",
        "duration": "3 sesi",
        "price": 0,
        "registration_fee": 0,
        "remarks": None,
        "updated_at": None,
    },
]
MECHANISM_ROWS = [
    {"id": 1, "requirement_name": "Tes Psikologi", "issuing_body": "Biro Psikologi", "cost": 100000, "notes": None},
    {"id": 2, "requirement_name": "Surat Kesehatan", "issuing_body": "Klinik", "cost": 50000, "notes": "Bawa KTP"},
]
INSTRUCTORS = [
    {
        "id": 7,
        "full_name": "Joko Widodo",
        "username": "joko",
        "office": {"name": "Kendari"},
        "updated_at": "2026-10-05T08:00:00+08:00",
    },
    {"id": 8, "full_name": "", "username": "sari", "office": None, "updated_at": None},
    {"id": 9, "full_name": None, "username": None, "office": "Kendari", "updated_at": "2026"},
    "not-a-row",
]

LOGIN = ("POST", "/api/login")
INSTRUCTORS_GET = ("GET", "/api/admin/instructors")


def _db():
    return FakeConnection([("FROM courses", COURSE_ROWS), ("FROM mechanisms", MECHANISM_ROWS)])


@pytest.fixture
def service_account(monkeypatch):
    monkeypatch.setenv("RAG_SERVICE_USERNAME", " rag-bot ")
    monkeypatch.setenv("RAG_SERVICE_PASSWORD", " s3cret ")


def _install_go(monkeypatch, routes):
    go = FakeGo(routes)
    monkeypatch.setattr(rag, "httpx", go.httpx_module())
    return go


# ── helpers ──────────────────────────────────────────────────────────────────


@pytest.mark.parametrize(
    "value,text", [(0, "Gratis"), (500, "Rp500"), (1500000, "Rp1.500.000"), (12345678, "Rp12.345.678")]
)
def test_rupiah(value, text):
    assert rag.rupiah(value) == text


def test_chunk_tag():
    assert rag.KbChunk(sourceId="kursus-3", type="kursus", title="t", body="b").tag == "[#kursus-3]"


def test_fmt_date_only_formats_datetimes():
    assert rag._fmt_date(datetime(2026, 1, 9, 23, 59)) == "2026-01-09"
    assert rag._fmt_date("2026-01-09") is None
    assert rag._fmt_date(None) is None


@pytest.mark.parametrize(
    "value,expected",
    [("2026-10-05T08:00:00Z", "2026-10-05"), ("2026-10-05", "2026-10-05"), ("2026", None), (None, None), (20261005, None)],
)
def test_fmt_date_str(value, expected):
    assert rag._fmt_date_str(value) == expected


# ── DB sections ──────────────────────────────────────────────────────────────


def test_course_chunks():
    conn = _db()
    first, second = rag._course_chunks(conn)
    assert first == rag.KbChunk(
        sourceId="kursus-3",
        type="kursus",
        title="SIM A (Reguler)",
        body=(
            "Kursus SIM A (Reguler) — Mobil manual. Durasi: 10 sesi. Biaya kursus: Rp1.500.000. "
            "Biaya pendaftaran: Rp100.000. Keterangan: Termasuk ujian."
        ),
        updatedAt="2026-11-02",
    )
    assert second.body.endswith("Biaya kursus: Gratis. Biaya pendaftaran: Gratis. Keterangan: -.")
    assert second.updatedAt is None
    [(sql, params)] = conn.executed
    # Courses of a retired category are left out, as on the landing page;
    # a category with no master row is kept.
    assert sql == (
        "SELECT c.id, c.category, c.program_type, c.specifics, c.duration, c.price, "
        "c.registration_fee, c.remarks, c.updated_at FROM courses c "
        "LEFT JOIN course_categories cc ON cc.name = c.category "
        "WHERE cc.id IS NULL OR cc.is_active "
        "ORDER BY c.category, c.id"
    )
    assert params is None


def test_mechanism_chunks_and_total():
    conn = _db()
    chunks, total = rag._mechanism_chunks(conn)
    assert total == 150000
    assert [c.sourceId for c in chunks] == ["mekanisme-1", "mekanisme-2"]
    assert chunks[0].body == "Tes Psikologi — diterbitkan oleh Biro Psikologi. Biaya: Rp100.000. Catatan: -."
    assert chunks[1].body == "Surat Kesehatan — diterbitkan oleh Klinik. Biaya: Rp50.000. Catatan: Bawa KTP."
    assert chunks[1].title == "Surat Kesehatan" and chunks[1].type == "mekanisme"
    assert conn.executed[0][0].endswith("FROM mechanisms ORDER BY sort_order, id")


def test_mechanism_chunks_empty():
    assert rag._mechanism_chunks(FakeConnection()) == ([], 0)


# ── service token ────────────────────────────────────────────────────────────


def _client(go):
    return go.httpx_module().Client(timeout=rag._GO_TIMEOUT)


def test_service_token_logs_in_and_caches(monkeypatch):
    go = FakeGo({LOGIN: httpx.Response(200, json={"token": "tok-1"})})
    before = time.time()
    with _client(go) as cx:
        assert rag._service_token(cx, "rag-bot", "pw") == "tok-1"
        # Second call within the validity window is served from the cache.
        assert rag._service_token(cx, "rag-bot", "pw") == "tok-1"

    [login] = go.requests
    assert str(login.url) == rag.GO_BACKEND_URL + "/api/login"
    assert json.loads(login.content) == {"username": "rag-bot", "password": "pw", "remember_me": True}
    assert rag._token_cache["token"] == "tok-1"
    six_days = 6 * 24 * 60 * 60
    assert before + six_days <= rag._token_cache["exp"] <= time.time() + six_days


def test_service_token_refreshes_when_cache_is_about_to_expire(monkeypatch):
    monkeypatch.setattr(rag, "_token_cache", {"token": "old", "exp": time.time() + 30})
    go = FakeGo({LOGIN: httpx.Response(200, json={"token": "new"})})
    with _client(go) as cx:
        assert rag._service_token(cx, "u", "p") == "new"
    assert len(go.requests) == 1


def test_service_token_without_token_in_response_is_not_cached():
    go = FakeGo({LOGIN: httpx.Response(200, json={"error": "nope"})})
    with _client(go) as cx:
        assert rag._service_token(cx, "u", "p") is None
    assert rag._token_cache == {"token": None, "exp": 0.0}


def test_service_token_raises_on_login_failure():
    go = FakeGo({LOGIN: httpx.Response(401, json={"error": "bad credentials"})})
    with _client(go) as cx, pytest.raises(httpx.HTTPStatusError):
        rag._service_token(cx, "u", "p")


# ── instructor section ───────────────────────────────────────────────────────


def test_instructor_section_disabled_without_service_account(monkeypatch):
    # The autouse tripwire fails the test if any HTTP client is created.
    assert rag._instructor_chunks() == []
    monkeypatch.setenv("RAG_SERVICE_USERNAME", "rag-bot")
    monkeypatch.setenv("RAG_SERVICE_PASSWORD", "   ")
    assert rag._instructor_chunks() == []


def test_instructor_chunks_from_go(monkeypatch, service_account):
    go = _install_go(
        monkeypatch,
        {
            LOGIN: httpx.Response(200, json={"token": "tok-1"}),
            INSTRUCTORS_GET: httpx.Response(200, json={"data": INSTRUCTORS}),
        },
    )
    chunks = rag._instructor_chunks()

    assert chunks == [
        rag.KbChunk(
            sourceId="instruktur-7",
            type="instruktur",
            title="Joko Widodo",
            body="Instruktur Joko Widodo (kantor Kendari) mengajar di YPA Handayani.",
            updatedAt="2026-10-05",
        ),
        rag.KbChunk(
            sourceId="instruktur-8",
            type="instruktur",
            title="sari",
            body="Instruktur sari mengajar di YPA Handayani.",
        ),
        # No name at all, and an office that is not an object: generic text.
        rag.KbChunk(
            sourceId="instruktur-9",
            type="instruktur",
            title="Instruktur",
            body="Instruktur Instruktur mengajar di YPA Handayani.",
        ),
    ]
    assert go.client_kwargs == [{"timeout": rag._GO_TIMEOUT}]
    [login] = go.calls(*LOGIN)
    assert json.loads(login.content) == {"username": "rag-bot", "password": "s3cret", "remember_me": True}
    [get] = go.calls(*INSTRUCTORS_GET)
    assert get.headers["Authorization"] == "Bearer tok-1"


def test_instructor_chunks_reuse_cached_token(monkeypatch, service_account):
    monkeypatch.setattr(rag, "_token_cache", {"token": "cached", "exp": time.time() + 3600})
    go = _install_go(monkeypatch, {INSTRUCTORS_GET: httpx.Response(200, json={"data": []})})
    assert rag._instructor_chunks() == []
    assert go.calls(*LOGIN) == []
    assert go.requests[0].headers["Authorization"] == "Bearer cached"


def test_stale_token_is_refreshed_once_on_401(monkeypatch, service_account):
    monkeypatch.setattr(rag, "_token_cache", {"token": "stale", "exp": time.time() + 3600})
    go = _install_go(
        monkeypatch,
        {
            LOGIN: httpx.Response(200, json={"token": "fresh"}),
            INSTRUCTORS_GET: [
                httpx.Response(401, json={"error": "expired"}),
                httpx.Response(200, json={"data": [INSTRUCTORS[0]]}),
            ],
        },
    )
    [chunk] = rag._instructor_chunks()
    assert chunk.sourceId == "instruktur-7"
    first, second = go.calls(*INSTRUCTORS_GET)
    assert first.headers["Authorization"] == "Bearer stale"
    assert second.headers["Authorization"] == "Bearer fresh"
    assert len(go.calls(*LOGIN)) == 1
    assert rag._token_cache["token"] == "fresh"


def test_second_401_after_refresh_omits_section(monkeypatch, service_account, caplog):
    _install_go(
        monkeypatch,
        {
            LOGIN: httpx.Response(200, json={"token": "tok"}),
            INSTRUCTORS_GET: httpx.Response(401, json={"error": "expired"}),
        },
    )
    with caplog.at_level(logging.WARNING, logger=rag.logger.name):
        assert rag._instructor_chunks() == []
    assert "401" in caplog.text


def test_login_without_token_omits_section_with_warning(monkeypatch, service_account, caplog):
    go = _install_go(monkeypatch, {LOGIN: httpx.Response(200, json={})})
    with caplog.at_level(logging.WARNING, logger=rag.logger.name):
        assert rag._instructor_chunks() == []
    assert f"service-account login to {rag.GO_BACKEND_URL} returned no token" in caplog.text
    assert go.calls(*INSTRUCTORS_GET) == []


@pytest.mark.parametrize(
    "routes",
    [
        pytest.param({LOGIN: httpx.ConnectError("connection refused")}, id="gateway-down"),
        pytest.param({LOGIN: httpx.Response(500, text="boom")}, id="login-500"),
        pytest.param(
            {LOGIN: httpx.Response(200, json={"token": "t"}), INSTRUCTORS_GET: httpx.Response(403, json={})},
            id="not-a-manager-403",
        ),
        pytest.param(
            {LOGIN: httpx.Response(200, json={"token": "t"}), INSTRUCTORS_GET: httpx.Response(200, text="<html>")},
            id="non-json-body",
        ),
        pytest.param({LOGIN: httpx.Response(200, text="not json")}, id="non-json-login"),
    ],
)
def test_gateway_failures_omit_section_with_warning(monkeypatch, service_account, caplog, routes):
    _install_go(monkeypatch, routes)
    with caplog.at_level(logging.WARNING, logger=rag.logger.name):
        assert rag._instructor_chunks() == []
    assert "RAG instructor section omitted" in caplog.text


@pytest.mark.parametrize("payload", [{"data": None}, {"data": {"id": 1}}, {}])
def test_unexpected_data_shapes_yield_no_instructors(monkeypatch, service_account, payload):
    _install_go(
        monkeypatch,
        {LOGIN: httpx.Response(200, json={"token": "t"}), INSTRUCTORS_GET: httpx.Response(200, json=payload)},
    )
    assert rag._instructor_chunks() == []


# ── markdown assembly ────────────────────────────────────────────────────────


def test_render_section_and_legend():
    chunks = [
        rag.KbChunk(sourceId="kursus-3", type="kursus", title="SIM A", body="Fakta A.", updatedAt="2026-11-02"),
        rag.KbChunk(sourceId="mekanisme-12", type="mekanisme", title="Tes", body="Fakta B."),
    ]
    assert rag._render_section("Judul", chunks) == (
        "## Judul\n\n- Fakta A. _(diperbarui 2026-11-02)_ [#kursus-3]\n- Fakta B. [#mekanisme-12]\n"
    )
    assert rag._render_legend(chunks) == (
        "## Sumber (Source)\n\nSetiap fakta di atas ditandai sumbernya:\n"
        "- [#kursus-3] → tabel `kursus`, id `3` — SIM A\n"
        "- [#mekanisme-12] → tabel `mekanisme`, id `12` — Tes\n"
    )


def test_build_kb_without_instructors():
    markdown, chunks = rag._build_kb(_db())

    assert [c.sourceId for c in chunks] == ["kursus-3", "kursus-4", "mekanisme-1", "mekanisme-2"]
    assert markdown.startswith("# Basis Pengetahuan YPA Handayani\n\nDisinkronkan pada ")
    assert re.search(r"Disinkronkan pada \d{4}-\d{2}-\d{2} \d{2}:\d{2}\. ", markdown)
    # No stored settings: the default contact.
    assert "Kontak pendaftaran resmi (WhatsApp): 082191927620 atau 082193234971." in markdown
    assert "## Instruktur" not in markdown
    course_section = markdown.index("## Katalog kursus dan harga")
    mech_section = markdown.index("## Mekanisme dan biaya pembuatan SIM A")
    legend = markdown.index("## Sumber (Source)")
    assert course_section < mech_section < legend
    assert "- Kursus SIM A (Reguler) — Mobil manual." in markdown
    assert "Keterangan: Termasuk ujian. _(diperbarui 2026-11-02)_ [#kursus-3]" in markdown
    assert "\nPerkiraan total biaya administrasi SIM: Rp150.000.\n" in markdown
    assert "- [#mekanisme-2] → tabel `mekanisme`, id `2` — Surat Kesehatan" in markdown


def test_build_kb_uses_the_configured_contact():
    conn = FakeConnection([
        ("FROM courses", COURSE_ROWS),
        ("FROM mechanisms", MECHANISM_ROWS),
        ("FROM ai_configs", [{"contact_info": "0811 2222 3333", "chat_enabled": False}]),
    ])
    markdown, _ = rag._build_kb(conn)
    assert "Kontak pendaftaran resmi (WhatsApp): 0811 2222 3333." in markdown
    assert "082191927620" not in markdown


def test_instructor_chunks_skip_hidden_instructors(monkeypatch, service_account):
    rows = [
        {"id": 7, "full_name": "Joko Widodo", "is_public": True},
        {"id": 8, "full_name": "Rahasia", "is_public": False},
        {"id": 9, "full_name": "Lama"},  # no flag: an older gateway, still public
    ]
    _install_go(
        monkeypatch,
        {LOGIN: httpx.Response(200, json={"token": "t"}), INSTRUCTORS_GET: httpx.Response(200, json={"data": rows})},
    )
    assert [c.sourceId for c in rag._instructor_chunks()] == ["instruktur-7", "instruktur-9"]


def test_build_kb_with_instructors(monkeypatch):
    instructor = rag.KbChunk(sourceId="instruktur-7", type="instruktur", title="Joko", body="Instruktur Joko.")
    monkeypatch.setattr(rag, "_instructor_chunks", lambda: [instructor])
    markdown, chunks = rag._build_kb(_db())
    assert [c.sourceId for c in chunks] == ["kursus-3", "kursus-4", "instruktur-7", "mekanisme-1", "mekanisme-2"]
    assert (
        markdown.index("## Katalog kursus dan harga")
        < markdown.index("## Instruktur\n\n- Instruktur Joko. [#instruktur-7]")
        < markdown.index("## Mekanisme")
    )
    assert "- [#instruktur-7] → tabel `instruktur`, id `7` — Joko" in markdown


def test_build_kb_empty_catalogue():
    markdown, chunks = rag._build_kb(FakeConnection())
    assert chunks == []
    assert "Perkiraan total biaya administrasi SIM: Gratis." in markdown


# ── endpoints ────────────────────────────────────────────────────────────────


@pytest.fixture
def db(monkeypatch):
    conn = _db()
    monkeypatch.setattr(database, "get_connection", lambda: conn)
    return conn


def test_knowledge_sync_serves_markdown(db):
    r = TestClient(app).get("/api/rag/knowledge-sync")
    assert r.status_code == 200
    assert r.headers["content-type"] == "text/markdown; charset=utf-8"
    assert r.text.startswith("# Basis Pengetahuan YPA Handayani")
    assert "[#kursus-3]" in r.text and "Rp1.500.000" in r.text
    assert (db.commits, db.rollbacks, db.closed) == (1, 0, True)


def test_knowledge_sync_json_serves_chunks(db, monkeypatch, service_account):
    _install_go(
        monkeypatch,
        {
            LOGIN: httpx.Response(200, json={"token": "t"}),
            INSTRUCTORS_GET: httpx.Response(200, json={"data": [INSTRUCTORS[0]]}),
        },
    )
    r = TestClient(app).get("/api/rag/knowledge-sync.json")
    assert r.status_code == 200
    body = r.json()
    assert set(body) == {"syncedAt", "chunks"}
    assert re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}", body["syncedAt"])
    assert [c["sourceId"] for c in body["chunks"]] == [
        "kursus-3",
        "kursus-4",
        "instruktur-7",
        "mekanisme-1",
        "mekanisme-2",
    ]
    assert body["chunks"][0] == {
        "sourceId": "kursus-3",
        "type": "kursus",
        "title": "SIM A (Reguler)",
        "body": (
            "Kursus SIM A (Reguler) — Mobil manual. Durasi: 10 sesi. Biaya kursus: Rp1.500.000. "
            "Biaya pendaftaran: Rp100.000. Keterangan: Termasuk ujian."
        ),
        "updatedAt": "2026-11-02",
    }
    assert body["chunks"][2]["updatedAt"] == "2026-10-05"
    assert body["chunks"][3]["updatedAt"] is None


def test_knowledge_sync_db_failure_rolls_back(monkeypatch):
    import psycopg

    conn = FakeConnection([("FROM courses", psycopg.OperationalError("server closed the connection unexpectedly"))])
    monkeypatch.setattr(database, "get_connection", lambda: conn)
    with pytest.raises(psycopg.OperationalError):
        TestClient(app).get("/api/rag/knowledge-sync")
    assert (conn.commits, conn.rollbacks, conn.closed) == (0, 1, True)


@pytest.mark.parametrize("body", [b"[]", b"null", b'"token"'], ids=["array", "null", "string"])
def test_login_body_that_is_not_an_object_has_no_token(body):
    # Raw bytes: httpx's json=None would send an empty body, not "null".
    go = FakeGo({LOGIN: httpx.Response(200, content=body, headers={"content-type": "application/json"})})
    with _client(go) as cx:
        assert rag._service_token(cx, "u", "p") is None
    assert rag._token_cache == {"token": None, "exp": 0.0}


@pytest.mark.parametrize("body", [b"[]", b"null"], ids=["array", "null"])
def test_instructor_body_that_is_not_an_object_degrades(monkeypatch, service_account, body):
    # Valid JSON that is not an object used to raise AttributeError past the
    # handler and fail the whole sync.
    _install_go(
        monkeypatch,
        {
            LOGIN: httpx.Response(200, json={"token": "t"}),
            INSTRUCTORS_GET: httpx.Response(200, content=body, headers={"content-type": "application/json"}),
        },
    )
    assert rag._instructor_chunks() == []


def test_relogin_without_token_omits_section_without_bearer_none(monkeypatch, service_account, caplog):
    monkeypatch.setattr(rag, "_token_cache", {"token": "stale", "exp": time.time() + 3600})
    go = _install_go(
        monkeypatch,
        {LOGIN: httpx.Response(200, json={}), INSTRUCTORS_GET: httpx.Response(401, json={"error": "expired"})},
    )
    with caplog.at_level(logging.WARNING, logger=rag.logger.name):
        assert rag._instructor_chunks() == []
    assert "re-login" in caplog.text and "returned no token" in caplog.text
    # One request with the stale token, none with "Bearer None".
    [only] = go.calls(*INSTRUCTORS_GET)
    assert only.headers["Authorization"] == "Bearer stale"
