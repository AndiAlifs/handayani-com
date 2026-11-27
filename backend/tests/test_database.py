import pytest
from pymysql.cursors import DictCursor

import app.database as database
from tests.fakes import FakeConnection


def test_config_defaults_target_local_dev_server():
    assert database._config() == {
        "host": "127.0.0.1",
        "port": 3306,
        "user": "root",
        "password": "",
        "database": "handayani",
        "charset": "utf8mb4",
        "cursorclass": DictCursor,
        "autocommit": False,
    }


def test_config_reads_environment(monkeypatch):
    monkeypatch.setenv("DB_HOST", "mysql")
    monkeypatch.setenv("DB_PORT", "3307")
    monkeypatch.setenv("DB_USER", "app")
    monkeypatch.setenv("DB_PASSWORD", "s3cret")
    monkeypatch.setenv("DB_NAME", "handayani_test")
    cfg = database._config()
    assert (cfg["host"], cfg["port"], cfg["user"], cfg["password"], cfg["database"]) == (
        "mysql",
        3307,
        "app",
        "s3cret",
        "handayani_test",
    )
    # Rows are dicts and writes are explicit transactions, whatever the env says.
    assert cfg["cursorclass"] is DictCursor
    assert cfg["autocommit"] is False


def test_get_connection_passes_config_to_pymysql(monkeypatch):
    seen = {}
    sentinel = object()

    def fake_connect(**kwargs):
        seen.update(kwargs)
        return sentinel

    monkeypatch.setattr(database.pymysql, "connect", fake_connect)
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
