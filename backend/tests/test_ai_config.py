import psycopg
import pytest

from app import ai_config
from app.ai_config import (
    DEFAULT_BASE_URL,
    DEFAULT_CONTACT,
    DEFAULT_MODEL,
    DEFAULT_PERSONA,
    AIConfig,
    from_env,
    load,
    normalize_base_url,
    resolve,
)
from tests.fakes import FakeConnection


def _env_cfg(**overrides):
    values = dict(
        api_key="",
        model=DEFAULT_MODEL,
        persona=DEFAULT_PERSONA,
        contact=DEFAULT_CONTACT,
        chat_enabled=False,
        base_url=DEFAULT_BASE_URL,
    )
    values.update(overrides)
    return AIConfig(**values)


def test_env_defaults():
    cfg = from_env()
    assert cfg == _env_cfg()
    assert DEFAULT_BASE_URL == "https://openrouter.ai/api/v1"
    assert DEFAULT_MODEL == "openai/gpt-4o-mini"
    assert cfg.base_url == DEFAULT_BASE_URL
    assert cfg.model == DEFAULT_MODEL
    assert cfg.api_key == ""
    assert cfg.usable is False


def test_env_base_url_is_normalized(monkeypatch):
    monkeypatch.setenv("AI_BASE_URL", " https://api.openai.com/v1/ ")
    assert from_env().base_url == "https://api.openai.com/v1"


def test_from_env_reads_and_trims_ai_settings(monkeypatch):
    monkeypatch.setenv("AI_BASE_URL", "  https://api.groq.com/openai/v1///  ")
    monkeypatch.setenv("AI_API_KEY", "  abc  ")
    monkeypatch.setenv("AI_MODEL", " llama-3.3-70b-versatile\n")
    cfg = from_env()
    assert (cfg.base_url, cfg.api_key, cfg.model) == (
        "https://api.groq.com/openai/v1",
        "abc",
        "llama-3.3-70b-versatile",
    )
    assert cfg.usable is True
    # Chat has no environment switch: only a stored row can turn it on.
    assert cfg.chat_enabled is False


def test_from_env_blank_values_use_defaults(monkeypatch):
    monkeypatch.setenv("AI_BASE_URL", "   ")
    monkeypatch.setenv("AI_MODEL", "   ")
    cfg = from_env()
    assert (cfg.base_url, cfg.model) == (DEFAULT_BASE_URL, DEFAULT_MODEL)


def test_normalize_base_url_handles_none_spaces_and_slashes():
    assert normalize_base_url(None) == ""
    assert normalize_base_url("   ") == ""
    assert normalize_base_url(" https://api.openai.com/v1// ") == "https://api.openai.com/v1"


def test_config_is_immutable():
    with pytest.raises(Exception):
        from_env().api_key = "x"


@pytest.mark.parametrize(
    "case_id,row,env,expected_base,expected_key",
    [
        (
            "a_stored_key_bound_to_stored_base_trailing_slash_ignored",
            {
                "base_url": "https://api.groq.com/openai/v1/",
                "api_key": "k",
                "api_key_base_url": "https://api.groq.com/openai/v1",
            },
            _env_cfg(),
            "https://api.groq.com/openai/v1",
            "k",
        ),
        (
            "b_stored_key_never_reaches_another_host",
            {
                "base_url": "https://evil.example/v1",
                "api_key": "k",
                "api_key_base_url": "https://openrouter.ai/api/v1",
            },
            _env_cfg(),
            "https://evil.example/v1",
            "",
        ),
        (
            "c_legacy_key_with_no_binding_reads_as_unset",
            {"api_key": "old-provider-key", "api_key_base_url": None, "base_url": None},
            _env_cfg(api_key=""),
            DEFAULT_BASE_URL,
            "",
        ),
        (
            "d_env_key_never_reaches_stored_base",
            {"base_url": "https://other.example/v1"},
            _env_cfg(api_key="envk"),
            "https://other.example/v1",
            "",
        ),
        (
            "e_env_key_with_no_stored_base",
            {},
            _env_cfg(api_key="envk"),
            DEFAULT_BASE_URL,
            "envk",
        ),
        (
            "f_stored_key_bound_to_env_base_wins_over_env_key",
            {"api_key": "k", "api_key_base_url": "https://api.openai.com/v1"},
            _env_cfg(base_url="https://api.openai.com/v1", api_key="envk"),
            "https://api.openai.com/v1",
            "k",
        ),
    ],
)
def test_resolve_key_bound_to_its_host(case_id, row, env, expected_base, expected_key):
    got = resolve(row, env)
    assert (got.base_url, got.api_key) == (expected_base, expected_key), case_id


def test_resolve_with_no_row_returns_env():
    env = _env_cfg(api_key="envk", model="m-env")
    assert resolve(None, env) == env


def test_load_selects_the_new_columns_and_overlays_stored_row(monkeypatch):
    monkeypatch.setenv("AI_API_KEY", "env-key")
    conn = FakeConnection(
        [
            (
                "FROM ai_configs",
                [
                    {
                        "chat_enabled": 1,
                        "model": " m-stored ",
                        "api_key": "db-key",
                        "persona": "Persona kantor",
                        "contact_info": "0812",
                        "base_url": "https://api.groq.com/openai/v1/",
                        "api_key_base_url": "https://api.groq.com/openai/v1",
                    }
                ],
            )
        ]
    )
    assert load(conn) == AIConfig(
        api_key="db-key",
        model="m-stored",
        persona="Persona kantor",
        contact="0812",
        chat_enabled=True,
        base_url="https://api.groq.com/openai/v1",
    )
    [(sql, params)] = conn.executed
    assert "base_url" in sql
    assert "api_key_base_url" in sql
    assert params == {"id": 1}
    assert conn.cursors_closed == 1


def test_load_blank_or_null_stored_values_fall_back_to_environment(monkeypatch):
    monkeypatch.setenv("AI_API_KEY", "env-key")
    monkeypatch.setenv("AI_MODEL", "m-env")
    row = {
        "chat_enabled": 0,
        "model": "   ",
        "api_key": None,
        "persona": "",
        "contact_info": None,
        "base_url": "  ",
        "api_key_base_url": None,
    }
    assert load(FakeConnection([("FROM ai_configs", [row])])) == AIConfig(
        api_key="env-key",
        model="m-env",
        persona=DEFAULT_PERSONA,
        contact=DEFAULT_CONTACT,
        chat_enabled=False,
        base_url=DEFAULT_BASE_URL,
    )


def test_load_without_stored_row_is_environment_only(monkeypatch):
    monkeypatch.setenv("AI_API_KEY", "env-key")
    assert load(FakeConnection()) == from_env()


def test_load_degrades_to_environment_when_table_is_missing(monkeypatch):
    # The Go gateway creates ai_configs on its first boot; either service can start first.
    monkeypatch.setenv("AI_API_KEY", "env-key")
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
