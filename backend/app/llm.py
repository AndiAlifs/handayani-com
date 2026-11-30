"""Single OpenAI-compatible HTTP client for all model calls.

Both CRM session analysis and Yani's WhatsApp replies go through
``complete_json``. Any provider that speaks ``POST {base_url}/chat/completions``
with a Bearer key works (OpenRouter, OpenAI, Groq, local Ollama/vLLM, etc.).
"""
import json
import re

import httpx

from .ai_config import AIConfig

# Below the Go gateway's 30 s chatbot wait so a slow provider degrades cleanly
# to the fallback instead of hanging the webhook.
TIMEOUT_SECONDS = 25.0


class LLMError(Exception):
    """Raised when the provider answers with a non-2xx status or unusable body."""


def _client() -> httpx.Client:
    """Module-level seam replaced by tests with an httpx.MockTransport."""
    return httpx.Client(timeout=TIMEOUT_SECONDS)


def _strip_fences(text: str) -> str:
    s = text.strip()
    if s.startswith("```"):
        s = re.sub(r"^```[a-zA-Z]*\s*", "", s)
        s = re.sub(r"\s*```$", "", s)
    return s.strip()


def complete_json(cfg: AIConfig, prompt: str) -> dict:
    """Send one user prompt and parse the assistant's JSON object reply."""
    url = f"{cfg.base_url}/chat/completions"
    headers = {"Authorization": f"Bearer {cfg.api_key}"}
    payload = {
        "model": cfg.model,
        "messages": [{"role": "user", "content": prompt}],
        "response_format": {"type": "json_object"},
    }
    with _client() as cx:
        resp = cx.post(url, headers=headers, json=payload)
        if resp.status_code == 400:
            # Some providers/models reject response_format; retry once without it.
            payload.pop("response_format", None)
            resp = cx.post(url, headers=headers, json=payload)

    if not (200 <= resp.status_code < 300):
        raise LLMError(f"LLM HTTP {resp.status_code}: {resp.text[:200]}")

    try:
        body = resp.json()
        content = body["choices"][0]["message"]["content"]
    except (ValueError, KeyError, IndexError, TypeError) as exc:
        raise LLMError(f"LLM {resp.status_code} unexpected response: {resp.text[:200]}") from exc

    if not isinstance(content, str):
        raise LLMError(f"LLM {resp.status_code} missing content: {resp.text[:200]}")

    try:
        parsed = json.loads(_strip_fences(content))
    except ValueError as exc:
        raise LLMError(f"LLM {resp.status_code} invalid JSON: {content[:200]}") from exc

    if not isinstance(parsed, dict):
        raise LLMError(f"LLM {resp.status_code} non-object JSON: {content[:200]}")

    return parsed
