"""PII-free Prometheus metrics for the internal AI service.

All labels here are low-cardinality technical enums or model/host identifiers;
customer messages, prompts, replies, phone numbers, and student names must
never enter any label value.
"""
import json
import os
from urllib.parse import urlparse

import httpx
from prometheus_client import Counter, Gauge, Histogram

from .ai_config import AIConfig
from .llm import LLMError, LLMResult

AI_REQUESTS_TOTAL = Counter(
    "ai_requests_total",
    "Total AI feature invocations by outcome.",
    ("feature", "outcome"),
)

AI_FALLBACKS_TOTAL = Counter(
    "ai_fallbacks_total",
    "Total AI fallback or stub outcomes by reason.",
    ("feature", "reason"),
)

AI_LLM_DURATION_SECONDS = Histogram(
    "ai_llm_duration_seconds",
    "Latency of upstream OpenAI-compatible model calls in seconds.",
    ("feature", "model", "provider_host"),
    buckets=(0.25, 0.5, 1.0, 2.0, 4.0, 8.0, 15.0, 25.0),
)

AI_LLM_TOKENS_TOTAL = Counter(
    "ai_llm_tokens_total",
    "Total LLM tokens consumed by kind (prompt or completion).",
    ("feature", "model", "kind"),
)

AI_LLM_COST_USD_TOTAL = Counter(
    "ai_llm_cost_usd_total",
    "Estimated LLM spend in USD calculated from AI_PRICES_USD_PER_MTOK.",
    ("feature", "model"),
)

AI_LLM_JSON_MODE_RETRIES_TOTAL = Counter(
    "ai_llm_json_mode_retries_total",
    "Total LLM calls retried without response_format after HTTP 400.",
    ("feature",),
)

AI_CHAT_CITATIONS_TOTAL = Counter(
    "ai_chat_citations_total",
    "Total knowledge-base citations returned by Yani, grouped by source type.",
    ("source_type",),
)

AI_KB_SIZE_BYTES = Gauge(
    "ai_kb_size_bytes",
    "Size in bytes of the flattened Markdown knowledge base.",
)


def fallback_reason(exc: BaseException) -> str:
    """Map an exception from an AI invocation to a bounded reason label."""
    if isinstance(exc, httpx.TimeoutException):
        return "timeout"
    if isinstance(exc, httpx.HTTPError):
        return "network"
    if isinstance(exc, LLMError):
        return exc.reason or "bad_json"
    return "error"


def provider_host(base_url: str) -> str:
    """Extract only the host from base_url — never credentials, path, or query."""
    try:
        parsed = urlparse((base_url or "").strip())
        return (parsed.hostname or "unknown").lower()
    except ValueError:
        return "unknown"


def price_per_mtok(model: str) -> tuple[float, float] | None:
    """Return (input_usd_per_mtok, output_usd_per_mtok) for model, or None."""
    raw = (os.getenv("AI_PRICES_USD_PER_MTOK") or "").strip()
    if not raw:
        return None
    try:
        table = json.loads(raw)
    except ValueError:
        return None
    if not isinstance(table, dict):
        return None
    entry = table.get(model)
    if not isinstance(entry, (list, tuple)) or len(entry) != 2:
        return None
    try:
        inp, out = float(entry[0]), float(entry[1])
    except (TypeError, ValueError):
        return None
    if inp < 0 or out < 0:
        return None
    return inp, out


def record_llm(feature: str, cfg: AIConfig, result: LLMResult) -> None:
    """Record latency, retry, token usage, and estimated USD cost for one LLM call."""
    model = result.model or cfg.model or "unknown"
    host = provider_host(cfg.base_url)
    AI_LLM_DURATION_SECONDS.labels(feature=feature, model=model, provider_host=host).observe(
        max(0.0, float(result.latency_s))
    )
    if result.json_mode_retry:
        AI_LLM_JSON_MODE_RETRIES_TOTAL.labels(feature=feature).inc()

    if result.prompt_tokens is not None and result.prompt_tokens > 0:
        AI_LLM_TOKENS_TOTAL.labels(feature=feature, model=model, kind="prompt").inc(result.prompt_tokens)
    if result.completion_tokens is not None and result.completion_tokens > 0:
        AI_LLM_TOKENS_TOTAL.labels(feature=feature, model=model, kind="completion").inc(result.completion_tokens)

    prices = price_per_mtok(model) or price_per_mtok(cfg.model)
    if prices is not None:
        in_price, out_price = prices
        pt = result.prompt_tokens or 0
        ct = result.completion_tokens or 0
        cost = (pt * in_price + ct * out_price) / 1_000_000.0
        if cost > 0:
            AI_LLM_COST_USD_TOTAL.labels(feature=feature, model=model).inc(cost)


def record_outcome(feature: str, outcome: str, reason: str | None = None) -> None:
    """Record one AI feature invocation outcome and optional fallback reason."""
    AI_REQUESTS_TOTAL.labels(feature=feature, outcome=outcome).inc()
    if reason:
        AI_FALLBACKS_TOTAL.labels(feature=feature, reason=reason).inc()


def record_citations(citations: list[str]) -> None:
    """Count citations by source prefix (e.g. 'kursus-3' -> 'kursus').

    The citations come from the model, which can put anything there, a piece
    of the customer's message included. Only the knowledge base's own source
    types become a label value; everything else is counted as "other".
    """
    for raw in citations:
        text = str(raw).strip().lstrip("#")
        if not text:
            continue
        prefix = text.split("-", 1)[0].strip().lower()
        if prefix:
            if prefix not in CITATION_SOURCE_TYPES:
                prefix = "other"
            AI_CHAT_CITATIONS_TOTAL.labels(source_type=prefix).inc()


# Every label value the code can emit, so prime_metrics can create each series
# at zero. Prometheus computes increase() from the difference between two
# samples: a counter series that first appears already at 1 contributes 0, so
# without priming the first event after every restart is lost from the
# dashboards (and on a quiet day the 24 h totals read zero).
FEATURE_OUTCOMES = {"analysis": ("ok", "stub"), "chat": ("ok", "fallback")}
FALLBACK_REASONS = {
    "analysis": ("no_key", "timeout", "network", "http_error", "bad_json", "empty_reply", "error"),
    "chat": ("no_key", "empty_message", "empty_reply", "timeout", "network", "http_error", "bad_json", "error"),
}
# The source-id prefixes routers/rag.py writes into the knowledge base.
CITATION_SOURCE_TYPES = ("kursus", "mekanisme", "instruktur")


def _known_models() -> set[str]:
    """Models named in AI_MODEL or AI_PRICES_USD_PER_MTOK: the ones worth priming."""
    models = set()
    env_model = (os.getenv("AI_MODEL") or "").strip()
    if env_model:
        models.add(env_model)
    try:
        table = json.loads((os.getenv("AI_PRICES_USD_PER_MTOK") or "").strip() or "{}")
    except ValueError:
        table = {}
    if isinstance(table, dict):
        models.update(str(m) for m in table if str(m).strip())
    return models


def prime_metrics() -> None:
    """Create every known counter series at zero (idempotent).

    Model-labelled series can only be primed for the models configured in the
    environment; one chosen later on the dashboard still loses its first call.
    """
    for feature, outcomes in FEATURE_OUTCOMES.items():
        for outcome in outcomes:
            AI_REQUESTS_TOTAL.labels(feature=feature, outcome=outcome)
        for reason in FALLBACK_REASONS[feature]:
            AI_FALLBACKS_TOTAL.labels(feature=feature, reason=reason)
        AI_LLM_JSON_MODE_RETRIES_TOTAL.labels(feature=feature)
        for model in _known_models():
            for kind in ("prompt", "completion"):
                AI_LLM_TOKENS_TOTAL.labels(feature=feature, model=model, kind=kind)
            AI_LLM_COST_USD_TOTAL.labels(feature=feature, model=model)
    for source_type in (*CITATION_SOURCE_TYPES, "other"):
        AI_CHAT_CITATIONS_TOTAL.labels(source_type=source_type)


def set_kb_size(kb_markdown: str) -> None:
    """Update the knowledge-base size gauge in UTF-8 bytes."""
    AI_KB_SIZE_BYTES.set(len((kb_markdown or "").encode("utf-8")))


prime_metrics()
