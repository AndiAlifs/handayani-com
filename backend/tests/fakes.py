"""Test doubles for the AI service: a psycopg-shaped connection, the Go
gateway (behind httpx.MockTransport), the google-genai SDK, and Go-style JWTs."""
import sys
import time
from types import ModuleType, SimpleNamespace

import httpx
import jwt

GO_DEV_SECRET = "super-secret-key-default"


# ── Postgres ────────────────────────────────────────────────────────────────────


class FakeCursor:
    def __init__(self, conn):
        self._conn = conn
        self._rows = []

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self._conn.cursors_closed += 1
        return False

    def execute(self, sql, params=None):
        self._conn.executed.append((sql, params))
        for needle, result in self._conn.results:
            if needle in sql:
                if isinstance(result, BaseException):
                    raise result
                self._rows = list(result)
                break
        else:
            self._rows = []
        return len(self._rows)

    def fetchone(self):
        return self._rows[0] if self._rows else None

    def fetchall(self):
        return list(self._rows)


class FakeConnection:
    """Answers each query with the rows of the first ``(needle, rows)`` pair
    whose needle is a substring of the SQL (an exception instance is raised
    instead). Records every execute and the commit/rollback/close calls."""

    def __init__(self, results=()):
        self.results = list(results)
        self.executed = []
        self.commits = 0
        self.rollbacks = 0
        self.closed = False
        self.cursors_closed = 0

    def cursor(self):
        return FakeCursor(self)

    def commit(self):
        self.commits += 1

    def rollback(self):
        self.rollbacks += 1

    def close(self):
        self.closed = True

    def sql_matching(self, needle):
        return [(sql, params) for sql, params in self.executed if needle in sql]


# ── JWT (as minted by the Go gateway) ────────────────────────────────────────


def make_token(role="manager", user_id=1, secret=GO_DEV_SECRET, exp_in=3600, **claims):
    payload = {"user_id": user_id, "role": role, "exp": int(time.time()) + exp_in}
    payload.update(claims)
    return jwt.encode(payload, secret, algorithm="HS256")


def bearer(token):
    return {"Authorization": f"Bearer {token}"}


# ── Go gateway ───────────────────────────────────────────────────────────────


class FakeGo:
    """Routes ``(method, path)`` to a canned httpx.Response, a list of them
    (served in order), a callable(request), or an exception to raise."""

    def __init__(self, routes=None):
        self.routes = dict(routes or {})
        self.requests = []
        self.client_kwargs = []

    def _handle(self, request):
        self.requests.append(request)
        answer = self.routes[(request.method, request.url.path)]
        if isinstance(answer, list):
            answer = answer.pop(0)
        if isinstance(answer, BaseException):
            raise answer
        return answer(request) if callable(answer) else answer

    def httpx_module(self):
        """A drop-in for the ``httpx`` name inside app.routers.rag."""
        fake = self

        def client(**kwargs):
            fake.client_kwargs.append(kwargs)
            return httpx.Client(transport=httpx.MockTransport(fake._handle), **kwargs)

        return SimpleNamespace(Client=client, HTTPError=httpx.HTTPError)

    def calls(self, method, path):
        return [r for r in self.requests if r.method == method and r.url.path == path]


# ── google-genai SDK ─────────────────────────────────────────────────────────


def install_fake_genai(monkeypatch, text="", error=None):
    """Put a stand-in google.genai into sys.modules. Returns a record of the
    Client/generate_content call; ``error`` is raised from generate_content."""
    calls = SimpleNamespace(api_key=None, model=None, contents=None, config=None)

    class GenerateContentConfig:
        def __init__(self, **kwargs):
            self.kwargs = kwargs

    class _Models:
        def generate_content(self, *, model, contents, config):
            calls.model, calls.contents, calls.config = model, contents, config
            if error is not None:
                raise error
            return SimpleNamespace(text=text)

    class Client:
        def __init__(self, *, api_key):
            calls.api_key = api_key
            self.models = _Models()

    google = ModuleType("google")
    google.__path__ = []
    genai = ModuleType("google.genai")
    genai.__path__ = []
    gtypes = ModuleType("google.genai.types")
    gtypes.GenerateContentConfig = GenerateContentConfig
    genai.Client = Client
    genai.types = gtypes
    google.genai = genai
    for name, module in (("google", google), ("google.genai", genai), ("google.genai.types", gtypes)):
        monkeypatch.setitem(sys.modules, name, module)
    return calls


def block_genai(monkeypatch):
    """Make ``from google import genai`` fail, as when the SDK is not installed."""
    google = ModuleType("google")
    google.__path__ = []
    monkeypatch.setitem(sys.modules, "google", google)
    monkeypatch.setitem(sys.modules, "google.genai", None)
