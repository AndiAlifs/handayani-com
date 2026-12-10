from fastapi.testclient import TestClient

import app.database as database
import app.routers.whatsapp_ai as wa_router
from app.ai_config import DEFAULT_CONTACT
from app.auth import require_auth
from app.database import get_db
from app.main import app
from app.models import ChatReply
from tests.fakes import FakeConnection, bearer, make_token


def test_chat_route_returns_reply(monkeypatch):
    app.dependency_overrides[require_auth] = lambda: None
    conn = FakeConnection()
    monkeypatch.setattr(database, "get_connection", lambda: conn)
    monkeypatch.setattr(wa_router, "_build_kb", lambda db: ("KB MARKDOWN", []))
    seen = {}

    def fake_chat_reply(message, kb, cfg, conversation_id=None):
        # The model is asked only after the connection is back: it used to stay
        # open, mid-transaction, for the whole call.
        seen.update(message=message, kb=kb, cfg=cfg, conversation_id=conversation_id,
                    closed_before_model=conn.closed, commits=conn.commits)
        return ChatReply(reply="Halo! Biaya SIM A ...", citations=["kursus-3"])

    monkeypatch.setattr(wa_router, "chat_reply", fake_chat_reply)
    try:
        client = TestClient(app)
        r = client.post("/api/wa/chat", json={"message": "berapa harga SIM A?"})
        assert r.status_code == 200
        body = r.json()
        assert body["reply"] == "Halo! Biaya SIM A ..."
        assert body["citations"] == ["kursus-3"]
        assert seen["message"] == "berapa harga SIM A?"
        assert seen["kb"] == "KB MARKDOWN"
        assert seen["closed_before_model"] is True
        assert seen["commits"] == 1
        # No stored settings row: the settings fall back to the environment.
        assert seen["cfg"].contact == DEFAULT_CONTACT
        assert seen["cfg"].chat_enabled is False
    finally:
        app.dependency_overrides.clear()


def test_chat_route_requires_auth():
    # Stub get_db so no Postgres connection is attempted; leave require_auth real
    # so the missing token is rejected.
    app.dependency_overrides[get_db] = lambda: None
    try:
        client = TestClient(app)
        r = client.post("/api/wa/chat", json={"message": "halo"})
        assert r.status_code == 401
    finally:
        app.dependency_overrides.clear()


def test_chat_route_rejects_before_opening_a_db_connection(monkeypatch):
    opened = []
    monkeypatch.setattr(database, "get_connection", lambda: opened.append(1) or FakeConnection())
    client = TestClient(app)

    assert client.post("/api/wa/chat", json={"message": "halo"}).status_code == 401
    r = client.post("/api/wa/chat", json={"message": "halo"}, headers=bearer("not-a-jwt"))
    assert r.status_code == 401
    assert r.json() == {"detail": "Waktu masuk Anda sudah habis. Silakan masuk lagi."}
    assert opened == []


def test_chat_route_grounds_on_db_kb_and_stored_settings(monkeypatch):
    conn = FakeConnection(
        [
            (
                "FROM courses",
                [
                    {
                        "id": 3,
                        "category": "SIM A",
                        "program_type": "Reguler",
                        "specifics": "Mobil manual",
                        "duration": "10 sesi",
                        "price": 1500000,
                        "registration_fee": 0,
                        "remarks": None,
                        "updated_at": None,
                    }
                ],
            ),
            ("FROM mechanisms", []),
            (
                "FROM ai_configs",
                [
                    {
                        "chat_enabled": 1,
                        "model": "m-db",
                        "api_key": "stored-key",
                        "persona": "",
                        "contact_info": "0899-KANTOR",
                        "base_url": "https://api.groq.com/openai/v1",
                        "api_key_base_url": "https://api.groq.com/openai/v1",
                    }
                ],
            ),
        ]
    )
    monkeypatch.setattr(database, "get_connection", lambda: conn)
    seen = {}

    def fake_chat_reply(message, kb, cfg, conversation_id=None):
        seen.update(message=message, kb=kb, cfg=cfg, conversation_id=conversation_id)
        return ChatReply(reply="Rp1.500.000, Kak.", citations=["kursus-3"])

    monkeypatch.setattr(wa_router, "chat_reply", fake_chat_reply)

    r = TestClient(app).post(
        "/api/wa/chat", json={"message": "harga SIM A?"}, headers=bearer(make_token(role="employee"))
    )

    assert r.status_code == 200
    assert r.json() == {"reply": "Rp1.500.000, Kak.", "citations": ["kursus-3"], "fallback": False}
    assert "Biaya kursus: Rp1.500.000. Biaya pendaftaran: Gratis." in seen["kb"]
    assert "[#kursus-3]" in seen["kb"]
    assert (seen["cfg"].base_url, seen["cfg"].api_key, seen["cfg"].model, seen["cfg"].contact) == (
        "https://api.groq.com/openai/v1",
        "stored-key",
        "m-db",
        "0899-KANTOR",
    )
    assert seen["cfg"].chat_enabled is True
    assert (conn.commits, conn.rollbacks, conn.closed) == (1, 0, True)


def test_chat_route_validates_body():
    app.dependency_overrides[get_db] = lambda: None
    r = TestClient(app).post("/api/wa/chat", json={}, headers=bearer(make_token()))
    assert r.status_code == 422
