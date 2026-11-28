import psycopg
import pytest

from app import ai_config
from app.ai_config import DEFAULT_CONTACT, DEFAULT_MODEL, DEFAULT_PERSONA, AIConfig, from_env, load
from tests.fakes import FakeConnection


def test_from_env_defaults_with_nothing_configured():
    assert from_env() == AIConfig(
        api_key="",
        model=DEFAULT_MODEL,
        persona=DEFAULT_PERSONA,
        contact=DEFAULT_CONTACT,
        chat_enabled=False,
    )
    assert DEFAULT_MODEL == "gemini-2.5-flash"


def test_from_env_reads_and_trims_gemini_settings(monkeypatch):
    monkeypatch.setenv("GEMINI_API_KEY", "  abc  ")
    monkeypatch.setenv("GEMINI_MODEL", " gemini-2.5-pro\n")
    cfg = from_env()
    assert (cfg.api_key, cfg.model) == ("abc", "gemini-2.5-pro")
    # Chat has no environment switch: only a stored row can turn it on.
    assert cfg.chat_enabled is False


def test_from_env_blank_model_uses_default(monkeypatch):
    monkeypatch.setenv("GEMINI_MODEL", "   ")
    assert from_env().model == DEFAULT_MODEL


def test_config_is_immutable():
    with pytest.raises(Exception):
        from_env().api_key = "x"


def test_load_overlays_stored_row_on_environment(monkeypatch):
    monkeypatch.setenv("GEMINI_API_KEY", "env-key")
    conn = FakeConnection(
        [
            (
                "FROM ai_configs",
                [
                    {
                        "chat_enabled": 1,
                        "model": " gemini-2.5-pro ",
                        "api_key": "db-key",
                        "persona": "Persona kantor",
                        "contact_info": "0812",
                    }
                ],
            )
        ]
    )
    assert load(conn) == AIConfig(
        api_key="db-key", model="gemini-2.5-pro", persona="Persona kantor", contact="0812", chat_enabled=True
    )
    [(sql, params)] = conn.executed
    assert sql == (
        "SELECT chat_enabled, model, api_key, persona, contact_info FROM ai_configs WHERE id = %(id)s"
    )
    assert params == {"id": 1}
    assert conn.cursors_closed == 1


def test_load_blank_or_null_stored_values_fall_back_to_environment(monkeypatch):
    monkeypatch.setenv("GEMINI_API_KEY", "env-key")
    monkeypatch.setenv("GEMINI_MODEL", "env-model")
    row = {"chat_enabled": 0, "model": "   ", "api_key": None, "persona": "", "contact_info": None}
    assert load(FakeConnection([("FROM ai_configs", [row])])) == AIConfig(
        api_key="env-key",
        model="env-model",
        persona=DEFAULT_PERSONA,
        contact=DEFAULT_CONTACT,
        chat_enabled=False,
    )


def test_load_without_stored_row_is_environment_only(monkeypatch):
    monkeypatch.setenv("GEMINI_API_KEY", "env-key")
    assert load(FakeConnection()) == from_env()


def test_load_degrades_to_environment_when_table_is_missing(monkeypatch):
    # The Go gateway creates ai_configs on its first boot; either service can start first.
    monkeypatch.setenv("GEMINI_API_KEY", "env-key")
    missing = psycopg.errors.UndefinedTable('relation "ai_configs" does not exist')
    conn = FakeConnection([("FROM ai_configs", missing)])
    assert load(conn) == from_env()
    # The failed SELECT aborted the transaction; it is ended so the caller can
    # keep using the connection.
    assert conn.rollbacks == 1


def test_load_degrades_to_environment_without_a_usable_connection():
    assert load(None) == from_env()


def test_row_id_is_the_singleton_settings_row():
    assert ai_config._ROW_ID == 1
