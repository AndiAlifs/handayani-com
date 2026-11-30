"""Owner-only AI conversation and prompt tracing via self-hosted Langfuse.

Langfuse Python SDK v3 is OpenTelemetry-based. To keep customer prompts and
replies completely out of Tempo (and to keep Tempo's request traces intact),
this module:
  1. Builds the Langfuse client with its own isolated ``TracerProvider()``,
     never the global OpenTelemetry provider.
  2. Captures the active Tempo ``trace_id`` *before* creating a Langfuse span
     and stores it in trace metadata (``otel_trace_id``) for cross-linking.
  3. Runs Langfuse's imperative span/generation calls inside a temporary blank
     OpenTelemetry context so Python's active ``contextvars`` keeps the FastAPI
     Tempo span current while ``llm.complete()`` runs.

Any unset configuration or unreachable Langfuse host degrades to a silent no-op.
"""
from contextlib import contextmanager
import logging
import os
from typing import Iterator

from opentelemetry import context as otel_context
from opentelemetry import trace as otel_trace
from opentelemetry.sdk.trace import TracerProvider

from .ai_config import AIConfig
from .ai_metrics import provider_host
from .llm import LLMResult

logger = logging.getLogger(__name__)

_client = None
_client_key: tuple[str, str, str, str] | None = None
_isolated_provider: TracerProvider | None = None
_warned = False


def _warn_once(action: str, exc: BaseException) -> None:
    global _warned
    if not _warned:
        _warned = True
        logger.warning("Langfuse %s failed (further errors suppressed): %s", action, exc)


def _current_otel_trace_id() -> str | None:
    try:
        span = otel_trace.get_current_span()
        sc = span.get_span_context() if span is not None else None
        if sc is not None and sc.is_valid and sc.trace_id:
            return format(sc.trace_id, "032x")
    except Exception:
        return None
    return None


def langfuse_client():
    """Return a cached Langfuse client with an isolated TracerProvider, or None."""
    global _client, _client_key, _isolated_provider
    host = (os.getenv("LANGFUSE_HOST") or "").strip()
    public_key = (os.getenv("LANGFUSE_PUBLIC_KEY") or "").strip()
    secret_key = (os.getenv("LANGFUSE_SECRET_KEY") or "").strip()
    if not (host and public_key and secret_key):
        return None

    env = (os.getenv("DEPLOY_ENV") or "local").strip() or "local"
    key = (host, public_key, secret_key, env)
    if _client is not None and _client_key == key:
        return _client

    try:
        from langfuse import Langfuse

        isolated_provider = TracerProvider()
        _client = Langfuse(
            public_key=public_key,
            secret_key=secret_key,
            host=host,
            environment=env,
            timeout=2,
            tracer_provider=isolated_provider,
        )
        _isolated_provider = isolated_provider
        _client_key = key
        return _client
    except Exception as exc:
        _warn_once("init", exc)
        return None


def reset_langfuse_client() -> None:
    """Shut down and clear the cached Langfuse client (used in test teardown)."""
    global _client, _client_key, _isolated_provider, _warned
    client = _client
    provider = _isolated_provider
    _client = None
    _client_key = None
    _isolated_provider = None
    _warned = False
    if client is not None:
        try:
            client.shutdown()
        except Exception:
            pass
    if provider is not None:
        try:
            provider.shutdown()
        except Exception:
            pass
    try:
        from langfuse._client.resource_manager import LangfuseResourceManager

        LangfuseResourceManager.reset()
    except Exception:
        pass


class AITrace:
    """Handle for one traced AI feature invocation; safe no-op when unconfigured."""

    def __init__(self, span, base_metadata: dict):
        self._span = span
        self._base_metadata = dict(base_metadata)

    def generation(
        self,
        cfg: AIConfig,
        prompt: str,
        result: LLMResult | None,
        error: BaseException | None,
    ) -> None:
        if self._span is None:
            return
        tok = otel_context.attach(otel_context.Context())
        try:
            meta = {
                "provider_host": provider_host(cfg.base_url),
            }
            usage_details = None
            output = None
            model = cfg.model
            level = "DEFAULT"
            status_message = None

            if result is not None:
                model = result.model or cfg.model
                output = {"raw": result.content, "parsed": result.data}
                meta["latency_s"] = round(result.latency_s, 4)
                meta["json_mode_retry"] = result.json_mode_retry
                usage = {}
                if result.prompt_tokens is not None:
                    usage["input"] = result.prompt_tokens
                if result.completion_tokens is not None:
                    usage["output"] = result.completion_tokens
                if usage:
                    usage_details = usage

            if error is not None:
                level = "ERROR"
                status_message = str(error)[:300]
                meta["error_type"] = type(error).__name__

            gen_kwargs = dict(
                name="llm.complete",
                model=model,
                input=prompt,
                output=output,
                usage_details=usage_details,
                metadata=meta,
                level=level,
                status_message=status_message,
            )
            if hasattr(self._span, "start_observation"):
                gen = self._span.start_observation(as_type="generation", **gen_kwargs)
            else:
                gen = self._span.start_generation(**gen_kwargs)
            gen.end()
        except Exception as exc:
            _warn_once("generation", exc)
        finally:
            otel_context.detach(tok)

    def finish(self, output: dict, outcome: str, reason: str | None = None) -> None:
        if self._span is None:
            return
        tok = otel_context.attach(otel_context.Context())
        try:
            meta = {**self._base_metadata, "outcome": outcome}
            if reason:
                meta["reason"] = reason
            self._span.update(output=output, metadata=meta)
            self._span.update_trace(output=output, metadata=meta)
        except Exception as exc:
            _warn_once("finish", exc)
        finally:
            otel_context.detach(tok)

    def close(self) -> None:
        if self._span is None:
            return
        tok = otel_context.attach(otel_context.Context())
        try:
            self._span.end()
        except Exception as exc:
            _warn_once("end", exc)
        finally:
            otel_context.detach(tok)


@contextmanager
def ai_trace(name: str, *, session_id: str | None, input: dict) -> Iterator[AITrace]:
    """Open an isolated Langfuse trace for one AI feature call."""
    client = langfuse_client()
    if client is None:
        yield AITrace(None, {})
        return

    otel_trace_id = _current_otel_trace_id()
    base_meta = {"otel_trace_id": otel_trace_id} if otel_trace_id else {}
    span = None
    tok = otel_context.attach(otel_context.Context())
    try:
        span = client.start_span(name=name, input=input, metadata=base_meta or None)
        trace_kwargs = {"name": name, "input": input}
        if session_id:
            trace_kwargs["session_id"] = session_id
        if base_meta:
            trace_kwargs["metadata"] = base_meta
        span.update_trace(**trace_kwargs)
    except Exception as exc:
        _warn_once("start", exc)
        span = None
    finally:
        otel_context.detach(tok)

    handle = AITrace(span, base_meta)
    try:
        yield handle
    finally:
        handle.close()
