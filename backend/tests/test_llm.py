import json

import httpx
import pytest

from app import llm
from app.ai_config import AIConfig
from app.llm import LLMError, TIMEOUT_SECONDS, complete_json
from tests.fakes import chat_completion, install_fake_llm

# Capture the real factory at import time, before conftest's autouse tripwire
# replaces app.llm._client for each test.
_REAL_CLIENT_FACTORY = llm._client


def _cfg(base_url="https://api.example/v1", api_key="k", model="vendor/model-x"):
    return AIConfig(
        api_key=api_key,
        model=model,
        persona="p",
        contact="c",
        chat_enabled=False,
        base_url=base_url,
    )


def test_posts_an_openai_chat_request(monkeypatch):
    reqs = install_fake_llm(monkeypatch, chat_completion('{"a": 1}'))
    out = complete_json(_cfg(), "halo prompt")

    assert out == {"a": 1}
    assert len(reqs) == 1
    req = reqs[0]
    assert req.method == "POST"
    assert str(req.url) == "https://api.example/v1/chat/completions"
    assert req.headers["authorization"] == "Bearer k"
    body = json.loads(req.content)
    assert body == {
        "model": "vendor/model-x",
        "messages": [{"role": "user", "content": "halo prompt"}],
        "response_format": {"type": "json_object"},
    }


def test_retries_without_json_mode_on_400(monkeypatch):
    reqs = install_fake_llm(
        monkeypatch,
        httpx.Response(400, json={"error": "response_format unsupported"}),
        chat_completion('{"ok": true}'),
    )
    out = complete_json(_cfg(), "prompt")

    assert out == {"ok": True}
    assert len(reqs) == 2
    first = json.loads(reqs[0].content)
    second = json.loads(reqs[1].content)
    assert first["response_format"] == {"type": "json_object"}
    assert "response_format" not in second
    assert second["model"] == "vendor/model-x"
    assert second["messages"] == [{"role": "user", "content": "prompt"}]


@pytest.mark.parametrize("status_code", [500, 401])
def test_other_http_errors_do_not_retry(monkeypatch, status_code):
    reqs = install_fake_llm(
        monkeypatch,
        httpx.Response(status_code, text="x" * 300),
    )
    with pytest.raises(LLMError) as exc_info:
        complete_json(_cfg(), "prompt")

    assert len(reqs) == 1
    msg = str(exc_info.value)
    assert str(status_code) in msg
    assert len(msg) < 250


def test_second_400_after_retry_raises(monkeypatch):
    reqs = install_fake_llm(
        monkeypatch,
        httpx.Response(400, text="bad response_format"),
        httpx.Response(400, text="still bad"),
    )
    with pytest.raises(LLMError) as exc_info:
        complete_json(_cfg(), "prompt")

    assert len(reqs) == 2
    assert "400" in str(exc_info.value)
    assert "still bad" in str(exc_info.value)


@pytest.mark.parametrize(
    "content",
    [
        '```json\n{"a": 1}\n```',
        '```\n{"a": 1}\n```',
        '  ```JSON\n{"a": 1}\n```  ',
    ],
)
def test_strips_markdown_fences(monkeypatch, content):
    install_fake_llm(monkeypatch, chat_completion(content))
    assert complete_json(_cfg(), "prompt") == {"a": 1}


def test_non_object_json_raises(monkeypatch):
    install_fake_llm(monkeypatch, chat_completion("[1, 2]"))
    with pytest.raises(LLMError):
        complete_json(_cfg(), "prompt")


def test_invalid_content_json_raises(monkeypatch):
    install_fake_llm(monkeypatch, chat_completion("not json at all"))
    with pytest.raises(LLMError):
        complete_json(_cfg(), "prompt")


@pytest.mark.parametrize(
    "response",
    [
        httpx.Response(200, json={"choices": []}),
        httpx.Response(200, json={"choices": [{"message": {"content": None}}]}),
        httpx.Response(200, text="not json"),
    ],
)
def test_missing_content_raises(monkeypatch, response):
    install_fake_llm(monkeypatch, response)
    with pytest.raises(LLMError):
        complete_json(_cfg(), "prompt")


def test_network_error_propagates(monkeypatch):
    install_fake_llm(monkeypatch, httpx.ReadTimeout("timed out"))
    with pytest.raises(httpx.ReadTimeout):
        complete_json(_cfg(), "prompt")


def test_client_timeout():
    assert TIMEOUT_SECONDS == 25.0
    with _REAL_CLIENT_FACTORY() as client:
        assert client.timeout.read == 25.0
