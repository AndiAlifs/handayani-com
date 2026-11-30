"""Single OpenAI-compatible HTTP client for all model calls.

Both CRM session analysis and Yani's WhatsApp replies go through
``complete`` / ``complete_json``. Any provider that speaks
``POST {base_url}/chat/completions`` with a Bearer key works (OpenRouter,
OpenAI, Groq, local Ollama/vLLM, etc.).
"""
from dataclasses import dataclass
import json
import re
import time

import httpx

from .ai_config import AIConfig

# Below the Go gateway's 30 s chatbot wait so a slow provider degrades cleanly
# to the fallback instead of hanging the webhook.
TIMEOUT_SECONDS = 25.0


class LLMError(Exception):
    """Raised when the provider answers with a non-2xx status or unusable body."""

    def __init__(self, message: str, *, reason: str = "bad_json"):
        super().__init__(message)
        self.reason = reason


@dataclass(frozen=True)
class LLMResult:
    data: dict
    content: str
    model: str
    prompt_tokens: int | None
    completion_tokens: int | None
    latency_s: float
    json_mode_retry: bool


def _client() -> httpx.Client:
    """Module-level seam replaced by tests with an httpx.MockTransport."""
    return httpx.Client(timeout=TIMEOUT_SECONDS)


def _strip_fences(text: str) -> str:
    s = text.strip()
    if s.startswith("```"):
        s = re.sub(r"^```[a-zA-Z]*\s*", "", s)
        s = re.sub(r"\s*```$", "", s)
    return s.strip()


def _int_or_none(value) -> int | None:
    if isinstance(value, bool):
        return None
    if isinstance(value, int) and value >= 0:
        return value
    return None


def complete(cfg: AIConfig, prompt: str) -> LLMResult:
    """Send one user prompt and parse the assistant's JSON object reply with metadata."""
    url = f"{cfg.base_url}/chat/completions"
    headers = {"Authorization": f"Bearer {cfg.api_key}"}
    payload = {
        "model": cfg.model,
        "messages": [{"role": "user", "content": prompt}],
        "response_format": {"type": "json_object"},
    }
    json_mode_retry = False
    started = time.perf_counter()
    with _client() as cx:
        resp = cx.post(url, headers=headers, json=payload)
        if resp.status_code == 400:
            # Some providers/models reject response_format; retry once without it.
            json_mode_retry = True
            payload.pop("response_format", None)
            resp = cx.post(url, headers=headers, json=payload)
    latency_s = max(0.0, time.perf_counter() - started)

    if not (200 <= resp.status_code < 300):
        raise LLMError(f"LLM HTTP {resp.status_code}: {resp.text[:200]}", reason="http_error")

    try:
        body = resp.json()
        content = body["choices"][0]["message"]["content"]
    except (ValueError, KeyError, IndexError, TypeError) as exc:
        raise LLMError(
            f"LLM {resp.status_code} unexpected response: {resp.text[:200]}",
            reason="bad_json",
        ) from exc

    if not isinstance(content, str):
        raise LLMError(
            f"LLM {resp.status_code} missing content: {resp.text[:200]}",
            reason="empty_reply",
        )

    try:
        parsed = json.loads(_strip_fences(content))
    except ValueError as exc:
        raise LLMError(
            f"LLM {resp.status_code} invalid JSON: {content[:200]}",
            reason="bad_json",
        ) from exc

    if not isinstance(parsed, dict):
        raise LLMError(
            f"LLM {resp.status_code} non-object JSON: {content[:200]}",
            reason="bad_json",
        )

    usage = body.get("usage") if isinstance(body, dict) else None
    prompt_tokens = _int_or_none(usage.get("prompt_tokens")) if isinstance(usage, dict) else None
    completion_tokens = _int_or_none(usage.get("completion_tokens")) if isinstance(usage, dict) else None
    model = body.get("model") if isinstance(body, dict) and isinstance(body.get("model"), str) else cfg.model
    model = model.strip() or cfg.model

    return LLMResult(
        data=parsed,
        content=content,
        model=model,
        prompt_tokens=prompt_tokens,
        completion_tokens=completion_tokens,
        latency_s=latency_s,
        json_mode_retry=json_mode_retry,
    )


def complete_json(cfg: AIConfig, prompt: str) -> dict:
    """Send one user prompt and parse the assistant's JSON object reply."""
    return complete(cfg, prompt).data
