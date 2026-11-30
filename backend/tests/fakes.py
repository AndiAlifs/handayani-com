"""Test doubles for the AI service: a psycopg-shaped connection, the Go
gateway (behind httpx.MockTransport), the OpenAI-compatible LLM client, and Go-style JWTs."""
import time
from types import SimpleNamespace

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


# ── OpenAI-compatible LLM ────────────────────────────────────────────────────


def chat_completion(content: str) -> httpx.Response:
    """A 200 /chat/completions response carrying ``content`` as the assistant message."""
    return httpx.Response(
        200,
        json={"choices": [{"message": {"role": "assistant", "content": content}}]},
    )


def install_fake_llm(monkeypatch, *responses) -> list:
    """Replace ``app.llm._client`` with an httpx MockTransport serving ``responses``
    in order (raising any item that is an exception). Returns recorded requests."""
    import app.llm as llm

    queue = list(responses)
    requests = []

    def handler(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        if not queue:
            raise AssertionError(f"unexpected extra LLM request: {request.method} {request.url}")
        item = queue.pop(0)
        if isinstance(item, BaseException):
            raise item
        return item

    monkeypatch.setattr(llm, "_client", lambda: httpx.Client(transport=httpx.MockTransport(handler)))
    return requests
