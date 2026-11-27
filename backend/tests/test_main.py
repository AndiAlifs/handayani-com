from fastapi.testclient import TestClient

from app.main import app


def test_health():
    r = TestClient(app).get("/api/health")
    assert (r.status_code, r.json()) == (200, {"status": "ok"})


def test_only_the_internal_ai_endpoints_are_mounted():
    routes = {
        (route.path, method)
        for route in app.routes
        for method in getattr(route, "methods", ()) or ()
        if not route.path.startswith(("/docs", "/redoc", "/openapi"))
    }
    assert routes == {
        ("/api/health", "GET"),
        ("/api/rag/knowledge-sync", "GET"),
        ("/api/rag/knowledge-sync.json", "GET"),
        ("/api/sessions/{session_id}/analyze", "POST"),
        ("/api/wa/chat", "POST"),
    }


def test_no_cors_middleware():
    # Internal service: the Go gateway terminates browser requests.
    r = TestClient(app).options(
        "/api/health", headers={"Origin": "http://localhost:4200", "Access-Control-Request-Method": "GET"}
    )
    assert "access-control-allow-origin" not in r.headers


def test_app_metadata():
    # Read off the app rather than /openapi.json: pydantic 2.12's schema
    # generator trips over a typing.Literal bug in Python 3.9.0.
    assert (app.title, app.version) == ("YPA Handayani AI Service", "2.0.0")
