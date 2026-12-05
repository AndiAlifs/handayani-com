"""Shared setup for the AI-service tests.

Everything is hermetic: no Postgres, no Go gateway, no external AI provider. Each test starts
with the service's environment variables cleared (a developer's backend/.env is
loaded by app.database at import time and must not leak in), an empty RAG token
cache, no FastAPI dependency overrides, and tripwires on psycopg.connect and on
the RAG module's HTTP client so an accidental real connection fails loudly.
"""
import sys

import pytest

from tests._py39_compat import install as _install_py39_compat


def _ensure_pyjwt() -> None:
    """Use the stdlib PyJWT stand-in only if the installed ``jwt`` is not PyJWT."""
    try:
        import jwt

        if all(hasattr(jwt, name) for name in ("encode", "decode", "PyJWTError")):
            return
    except ImportError:
        pass
    from tests import _pyjwt_fallback

    sys.modules["jwt"] = _pyjwt_fallback


# Both must run before anything imports app.* (see the two modules for why).
_install_py39_compat()
_ensure_pyjwt()

_SERVICE_ENV = (
    "JWT_SECRET",
    "AI_BASE_URL",
    "AI_API_KEY",
    "AI_MODEL",
    "AI_PRICES_USD_PER_MTOK",
    "RAG_SERVICE_USERNAME",
    "RAG_SERVICE_PASSWORD",
    "DB_HOST",
    "DB_PORT",
    "DB_USER",
    "DB_PASSWORD",
    "DB_NAME",
    "LANGFUSE_HOST",
    "LANGFUSE_PUBLIC_KEY",
    "LANGFUSE_SECRET_KEY",
    "OTEL_EXPORTER_OTLP_ENDPOINT",
    "OTEL_SERVICE_NAME",
    "DEPLOY_ENV",
    "METRICS_PORT",
)


class _NoNetworkHttpx:
    """Replaces rag.httpx: a test that wants HTTP installs a MockTransport."""

    from httpx import HTTPError

    @staticmethod
    def Client(**_kwargs):
        raise AssertionError("test tried to reach the Go gateway without a fake transport")


@pytest.fixture(autouse=True)
def _hermetic(monkeypatch):
    import psycopg

    from app import ai_trace, llm
    from app.main import app
    from app.routers import rag

    for name in _SERVICE_ENV:
        monkeypatch.delenv(name, raising=False)
    monkeypatch.setenv("METRICS_PORT", "0")
    # The service has no fallback key; tests sign with the Go dev secret.
    from tests.fakes import GO_DEV_SECRET

    monkeypatch.setenv("JWT_SECRET", GO_DEV_SECRET)

    def _no_postgres(*_args, **_kwargs):
        raise AssertionError("test tried to open a real Postgres connection")

    def _no_llm(*_args, **_kwargs):
        raise AssertionError("test tried to reach an AI provider without install_fake_llm")

    monkeypatch.setattr(psycopg, "connect", _no_postgres)
    monkeypatch.setattr(rag, "httpx", _NoNetworkHttpx)
    monkeypatch.setattr(rag, "_token_cache", {"token": None, "exp": 0.0})
    monkeypatch.setattr(llm, "_client", _no_llm)
    ai_trace.reset_langfuse_client()
    app.dependency_overrides.clear()
    yield
    ai_trace.reset_langfuse_client()
    app.dependency_overrides.clear()
