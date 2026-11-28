import pytest
from psycopg.rows import dict_row

import app.database as database
from tests.fakes import FakeConnection

_FIXED = {"options": "-c TimeZone=Asia/Makassar", "row_factory": dict_row, "autocommit": False}


def test_config_defaults_target_local_dev_server(monkeypatch):
    monkeypatch.delenv("DATABASE_URL", raising=False)
    assert database._config() == {
        "host": "127.0.0.1",
        "port": 5432,
        "user": "handayani",
        "password": "password",
        "dbname": "handayani",
        "sslmode": "disable",
        **_FIXED,
    }


def test_config_reads_environment(monkeypatch):
    monkeypatch.delenv("DATABASE_URL", raising=False)
    monkeypatch.setenv("DB_HOST", "postgres-rw")
    monkeypatch.setenv("DB_PORT", "5433")
    monkeypatch.setenv("DB_USER", "app")
    monkeypatch.setenv("DB_PASSWORD", "s3cret")
    monkeypatch.setenv("DB_NAME", "handayani_test")
    monkeypatch.setenv("DB_SSLMODE", "require")
    cfg = database._config()
    assert (cfg["host"], cfg["port"], cfg["user"], cfg["password"], cfg["dbname"], cfg["sslmode"]) == (
        "postgres-rw",
        5433,
        "app",
        "s3cret",
        "handayani_test",
        "require",
    )
    # Rows are dicts, writes are explicit transactions, and the session runs in
    # WITA, whatever the env says.
    assert {k: cfg[k] for k in _FIXED} == _FIXED


def test_database_url_replaces_the_individual_variables(monkeypatch):
    monkeypatch.setenv("DB_HOST", "ignored")
    monkeypatch.setenv("DATABASE_URL", "postgresql://app:pw@postgres-rw:5432/kb")
    assert database._config() == {"conninfo": "postgresql://app:pw@postgres-rw:5432/kb", **_FIXED}


def test_get_connection_passes_config_to_psycopg(monkeypatch):
    seen = {}
    sentinel = object()

    def fake_connect(**kwargs):
        seen.update(kwargs)
        return sentinel

    monkeypatch.setattr(database.psycopg, "connect", fake_connect)
    monkeypatch.setenv("DB_NAME", "other")
    assert database.get_connection() is sentinel
    assert seen == database._config()


def test_get_db_commits_and_closes_on_success(monkeypatch):
    conn = FakeConnection()
    monkeypatch.setattr(database, "get_connection", lambda: conn)
    gen = database.get_db()
    assert next(gen) is conn
    assert (conn.commits, conn.closed) == (0, False)  # nothing happens while in use
    with pytest.raises(StopIteration):
        next(gen)
    assert (conn.commits, conn.rollbacks, conn.closed) == (1, 0, True)


def test_get_db_rolls_back_closes_and_reraises_on_error(monkeypatch):
    conn = FakeConnection()
    monkeypatch.setattr(database, "get_connection", lambda: conn)
    gen = database.get_db()
    next(gen)
    with pytest.raises(RuntimeError, match="boom"):
        gen.throw(RuntimeError("boom"))
    assert (conn.commits, conn.rollbacks, conn.closed) == (0, 1, True)


def test_get_db_still_closes_when_commit_fails(monkeypatch):
    class CommitFails(FakeConnection):
        def commit(self):
            raise RuntimeError("lost connection")

    conn = CommitFails()
    monkeypatch.setattr(database, "get_connection", lambda: conn)
    gen = database.get_db()
    next(gen)
    with pytest.raises(RuntimeError, match="lost connection"):
        next(gen)
    assert (conn.rollbacks, conn.closed) == (1, True)
