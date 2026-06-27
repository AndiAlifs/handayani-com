from fastapi.testclient import TestClient

from app.main import app
from app.auth import require_auth
from app.database import get_db
from app.models import ChatReply
import app.routers.whatsapp_ai as wa_router


def test_chat_route_returns_reply(monkeypatch):
    app.dependency_overrides[get_db] = lambda: None
    app.dependency_overrides[require_auth] = lambda: None
    monkeypatch.setattr(wa_router, "_build_kb", lambda db: ("KB MARKDOWN", []))
    monkeypatch.setattr(
        wa_router, "chat_reply",
        lambda message, kb: ChatReply(reply="Halo! Biaya SIM A ...", citations=["kursus-3"]),
    )
    try:
        client = TestClient(app)
        r = client.post("/api/wa/chat", json={"message": "berapa harga SIM A?"})
        assert r.status_code == 200
        body = r.json()
        assert body["reply"] == "Halo! Biaya SIM A ..."
        assert body["citations"] == ["kursus-3"]
    finally:
        app.dependency_overrides.clear()


def test_chat_route_requires_auth():
    # Stub get_db so no MySQL connection is attempted; leave require_auth real
    # so the missing token is rejected.
    app.dependency_overrides[get_db] = lambda: None
    try:
        client = TestClient(app)
        r = client.post("/api/wa/chat", json={"message": "halo"})
        assert r.status_code == 401
    finally:
        app.dependency_overrides.clear()
