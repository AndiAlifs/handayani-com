# Observability (AI agent + platform) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A live public Grafana with AI-agent and platform metrics, plus owner-only Langfuse (full AI conversations), Tempo (request traces) and Loki (logs), in Kubernetes and in a compose profile.

**Architecture:** Both services expose PII-free Prometheus metrics on a separate port 9091 and send content-free OpenTelemetry traces to Grafana Alloy, which forwards them to Tempo and tails pod logs into Loki. The AI service also records every model call in self-hosted Langfuse through an isolated tracer. Two Grafana instances: a public one (anonymous, Prometheus only) and an owner one (login; every data source).

**Tech Stack:** Go 1.24 (Gin, GORM, `prometheus/client_golang`, OpenTelemetry Go + `otelgin`/`otelhttp`, `gorm.io/plugin/opentelemetry`) · Python (FastAPI, `prometheus-client`, OpenTelemetry SDK + FastAPI/httpx/psycopg instrumentation, `langfuse` v3) · Helm charts: kube-prometheus-stack, grafana, loki, tempo, alloy, langfuse · CloudNativePG · standalone ClickHouse StatefulSet · Kustomize · docker compose.

**Spec:** `docs/superpowers/specs/2026-11-30-observability-design.md`

## Deviations from the spec (decided while planning and review; approved by owner)

1. **Two Grafana instances instead of two orgs in one Grafana.** Grafana cannot provision organisations from files, and creating them by API at runtime makes dashboards and data sources race the org's existence. A separate public Grafana whose only data source is Prometheus enforces the same rule ("public sees only Prometheus") with plain file provisioning. Public: `grafana.<domain>`. Owner: `ops.<domain>`.
2. **Alerts as `PrometheusRule` + Alertmanager**, not Grafana-managed alerts. They are versioned, testable with `promtool test rules`, and routed to a `null` receiver until the owner adds one. Same rules, same thresholds.
3. **`json_mode_retry` is its own counter** (`ai_llm_json_mode_retries_total{feature}`), not a fallback reason. A retry that then succeeds is not a fallback. A transport failure gets the fallback reason `network`.
4. **Cost comes from a price table only** (env `AI_PRICES_USD_PER_MTOK`), seeded with common OpenRouter models (`openai/gpt-4o-mini`, `openai/gpt-4o`, `google/gemini-2.5-flash`, `google/gemini-2.0-flash-001`, `anthropic/claude-3.5-haiku`, `deepseek/deepseek-chat`) so dynamic model switches in `/dashboard/notifikasi/asisten-ai` keep reporting cost. Asking OpenRouter for its own cost needs an extra request field that other providers may reject.
5. **Notifications sent by kind are carried by `handayani_whatsapp_messages_total{context,status}`** rather than a separate counter, because every notification in `core` already passes its catalogue type (`lead_welcome`, `welcome`, `student_link`, `session_reminder`, `session_started`, `session_done`, `feedback_request`, `feedback_received`, `quota_low`, `daily_schedule`) as `context` in `SendAndLog`.

## Global Constraints

- `core/go.mod` keeps `go 1.24.3` with no `toolchain` directive. After every `go get`, check `^go |^toolchain ` in `core/go.mod`. Pin Go 1.24-compatible versions (`client_golang v1.22.0`, `otel`/`sdk`/`otlptracehttp v1.35.0`, `otelgin`/`otelhttp v0.60.0`, `gorm.io/plugin/opentelemetry v0.1.12`).
- **Python 3.9 (host) + 3.12 (Docker/CI) compatibility:** pin `prometheus-client==0.21.1`, `langfuse==3.7.0`, `opentelemetry-sdk==1.33.1`, `opentelemetry-exporter-otlp-proto-http==1.33.1`, `opentelemetry-instrumentation-{fastapi,httpx,psycopg,logging}==0.54b1`. Use `Optional[...]` in Pydantic `models.py` and `from __future__ import annotations` in new test files.
- **No personal data in any Prometheus label or any OTel span attribute or event:** no message, prompt or reply text, phone number, chat id, name or student token. HTTP routes are labelled with the route template (`/s/:token`), never the raw path. SQL is recorded without parameter values.
- Business *volume* counts are public: the WhatsApp `context` label carries the message type (`lead_welcome`, `welcome`, `student_link`, `session_started`, `session_done`, …).
- **Telemetry never fails or slows a request.** An unset or unreachable OTLP endpoint, Langfuse or Prometheus means a no-op or a dropped export, never an error to the caller.
- Metrics are served on port **9091** (`METRICS_PORT`) in both services, never on the app port and never through an Ingress.
- Environment variables (both services unless noted):
  - `OTEL_EXPORTER_OTLP_ENDPOINT`: unset means tracing off.
  - `OTEL_SERVICE_NAME`: `core` / `ai`.
  - `DEPLOY_ENV`: `prod` / `staging` / `local`.
  - `METRICS_PORT`.
  - Python only: `LANGFUSE_HOST`, `LANGFUSE_PUBLIC_KEY`, `LANGFUSE_SECRET_KEY` (all three set means Langfuse on), `AI_PRICES_USD_PER_MTOK`.
  - Go only: `CHAT_ID_SALT` (unset means no conversation id is sent).
- Retention: Prometheus 15 d / 20 Gi; Loki 7 d / 10 Gi; Tempo 3 d / 10 Gi; Langfuse kept indefinitely (ClickHouse 50 Gi, MinIO 20 Gi), with volume alerts at 75 % and 90 %. Memory budget across observability components ≤ 5 GB.
- Hostnames: `grafana.<domain>` (public), `ops.<domain>` (owner Grafana), `langfuse.<domain>`.
- Namespaces: `observability`, `langfuse`. Monitored app namespaces: `handayani`, `handayani-staging`.
- Commits: no `Co-Authored-By` / "Generated with" trailers (user policy). Stage explicit pathspecs.

## Review Focus

1. **A visitor queries the public Grafana API directly** (`/api/ds/query` with any PromQL, `/api/datasources`). Expected: only the Prometheus data source exists, Explore is disabled on `grafana-public` (`[explore] enabled = false`), Prometheus enforces query limits (`--query.timeout=15s`, `--query.max-samples`, `--query.max-concurrency`), `kube-state-metrics` drops `kube_secret_info`, `kube_configmap_info`, and `kube_ingress_*` via `metricRelabelings`, and no series carries a phone number, name or student token. Pinned by Task 11's data-source assertion and Task 5/6's route-label tests.
2. **Customer text inside spans.** The chat body, prompt or reply must never appear in a Tempo span attribute, even when an auto-instrumentation records request bodies. Pinned by Task 4's in-memory exporter test, in-process denylist stripping, and the Alloy redaction processor in Task 9.
3. **Observability backends down.** With Alloy, Tempo, Loki or Langfuse unreachable, a WhatsApp message still gets its reply within the gateway's 30 s window. Pinned by Task 3 (Langfuse unreachable) and Task 7 (OTLP endpoint unreachable).
4. **Langfuse's spans landing in Tempo or corrupting Tempo trace context.** The Langfuse SDK must not register on the global tracer provider and must not overwrite Python's active `opentelemetry.context` (`contextvars`). Pinned by Task 3's isolation/context test and Task 4's combined Langfuse + OTel trace-continuity test.
5. **Staging with no AI key.** `aiconfig.go` keeps `chat_enabled=false` when `AI_API_KEY` is empty, so inbound WAHA webhooks record `handayani_chatbot_replies_total{outcome="disabled"}` on `core`, while CRM session analyses record `stub` (`reason="no_key"`) and admin `POST /api/admin/ai/config/test` probes record `fallback` (`reason="no_key"`) in `ai`. Dashboards display all three cleanly without empty panels. Pinned by Task 2's `no_key` outcome tests, Task 6's `disabled` webhook test, and Task 11's two-phase E2E check.

---

### Task 1: Prerequisite: `AI_*` env rename in Kubernetes manifests

The configurable provider (`82ffa32`, `9c42d26`) and Kubernetes readiness manifests (`1e1fae0`) are already committed, and `compose.yml`, `core/`, and `backend/` already use `AI_BASE_URL`, `AI_API_KEY`, `AI_MODEL`. `deploy/k8s` still passes `GEMINI_*`.

**Files:**
- Modify: `deploy/k8s/base/config.yaml` (`GEMINI_MODEL` → `AI_MODEL: openai/gpt-4o-mini`, add `AI_BASE_URL: https://openrouter.ai/api/v1`), `deploy/k8s/base/core.yaml` and `deploy/k8s/base/ai.yaml` (secret key `GEMINI_API_KEY` → `AI_API_KEY`), `deploy/k8s/base/networkpolicies.yaml` (comment), `deploy/k8s/README.md` (secret creation command and prose).

- [ ] **Step 1:** Check for `GEMINI` across `compose.yml`, `deploy/k8s/`, `core/.env.example`, `backend/.env.example`, `README.md`, `DOCKER.md`, `CLAUDE.md` and replace remaining `GEMINI_*` references with `AI_*` (prose: "Gemini" → "the AI provider").
- [ ] **Step 2: Verify.** `docker compose config >/dev/null`; `kubectl kustomize deploy/k8s/overlays/{staging,prod} | kubeconform -strict -summary -ignore-missing-schemas -schema-location default -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'` → `Invalid: 0, Errors: 0`; grep for `GEMINI` finds nothing.
- [ ] **Step 3: Commit** explicit `deploy/k8s/` pathspecs as `refactor(deploy): rename GEMINI_* env vars to AI_* in Kubernetes manifests`.

---

### Task 2: AI service: call result and outcome metrics

**Files:**
- Modify: `backend/app/llm.py`, `backend/app/ai.py`, `backend/app/wa_ai.py`, `backend/app/models.py` (`ChatReply.fallback: bool = False`), `backend/app/routers/rag.py` (`set_kb_size`), `backend/requirements.txt` (`prometheus-client==0.21.1`), `backend/tests/conftest.py` (new env vars in `_SERVICE_ENV`, `METRICS_PORT=0`)
- Create: `backend/app/ai_metrics.py`, `backend/tests/test_ai_metrics.py`
- Test: `backend/tests/test_llm.py` (extend)

**Interfaces:**
- Produces (`llm.py`):
  - `@dataclass class LLMResult: data: dict; content: str; model: str; prompt_tokens: int | None; completion_tokens: int | None; latency_s: float; json_mode_retry: bool`
  - `complete(cfg: AIConfig, prompt: str) -> LLMResult`
  - `complete_json(cfg, prompt) -> dict` stays and returns `complete(...).data`.
  - `LLMError` gains `reason: str`, one of `"http_error"` (non-2xx), `"empty_reply"` (missing/null `choices[0].message.content`), `"bad_json"` (unparseable response body, empty choices, invalid JSON content, or non-object JSON).
- Produces (`models.py`): `ChatReply.fallback: bool = False` (`True` from `wa_ai._fallback`, `False` on real model replies) so the gateway distinguishes Python fallbacks from AI replies.
- Produces (`ai_metrics.py`):
  - Prometheus objects with exactly these names and labels:
    - `ai_requests_total{feature,outcome}`
    - `ai_fallbacks_total{feature,reason}`
    - `ai_llm_duration_seconds{feature,model,provider_host}`, histogram with buckets `0.25,0.5,1,2,4,8,15,25`
    - `ai_llm_tokens_total{feature,model,kind}`
    - `ai_llm_cost_usd_total{feature,model}`
    - `ai_llm_json_mode_retries_total{feature}`
    - `ai_chat_citations_total{source_type}`
    - `ai_kb_size_bytes`
  - `fallback_reason(exc: BaseException) -> str`: `httpx.TimeoutException` → `"timeout"`; other `httpx.HTTPError` → `"network"`; `LLMError` → its `.reason`; anything else → `"error"`.
  - `price_per_mtok(model: str) -> tuple[float, float] | None`, read from `AI_PRICES_USD_PER_MTOK` JSON (`{"openai/gpt-4o-mini": [0.15, 0.60]}`, input/output per million tokens). Invalid JSON is treated as empty.
  - `record_llm(feature: str, cfg: AIConfig, result: LLMResult) -> None`
  - `record_outcome(feature: str, outcome: str, reason: str | None = None) -> None`, with outcome in `ok | fallback | stub | error`
  - `record_citations(citations: list[str]) -> None`: source type = the text before the first `-` of each id (`kursus-3` → `kursus`)
  - `set_kb_size(kb_markdown: str) -> None`
  - `provider_host(base_url: str) -> str`
- Callers:
  - `ai.py::analyze_session_notes` records `stub` + `no_key` when `not cfg.usable`; calls `complete()` then immediately calls `record_llm("analysis", cfg, res)` so spent tokens/cost are recorded even if `_as_list(...)` subsequently raises `TypeError`; records `ok` on success or `stub` + `fallback_reason(exc)` in the except branch (never double-counting outcome).
  - `wa_ai.py::chat_reply` calls `set_kb_size(kb_markdown)`, records `fallback` + `no_key` / `empty_message` / `fallback_reason(exc)` / `empty_reply` (from `_parse_reply`'s empty branch), or `ok` + `record_citations`.
  - `rag.py::_build_kb` also calls `set_kb_size(markdown)` so the gauge populates on RAG syncs before the first WhatsApp chat arrives.

- [ ] **Step 1: Failing tests** in `test_llm.py` and `test_ai_metrics.py` (`from __future__ import annotations`), covering usage/latency, `json_mode_retry`, error reasons (`http_error`, `bad_json`, `empty_reply`), `no_key` fallback/stub + `reply.fallback`, tokens/cost/citations/kb_size, schema `TypeError` still counting LLM tokens, timeout/network reasons, unknown model `$0`, and no PII in any sample label value.
- [ ] **Step 2: Run** `python -m pytest backend/tests -q -p no:faulthandler`. Expected: new tests FAIL.
- [ ] **Step 3: Implement** `LLMResult`/`complete`, `ai_metrics.py`, `ChatReply.fallback`, and caller bookkeeping.
- [ ] **Step 4: Run** the whole Python suite. Expected: PASS.
- [ ] **Step 5: Commit** `feat(ai): count every AI outcome, fallback reason, token and cost`.

---

### Task 3: AI service: Langfuse traces (owner-only content)

**Files:**
- Create: `backend/app/ai_trace.py`, `backend/tests/test_ai_trace.py`
- Modify: `backend/app/models.py` (`ChatRequest.conversationId: Optional[str] = None`), `backend/app/routers/whatsapp_ai.py`, `backend/app/wa_ai.py`, `backend/app/ai.py`, `backend/tests/conftest.py` (reset/shutdown cached client on teardown), `backend/requirements.txt` (`langfuse==3.7.0`, `opentelemetry-sdk==1.33.1`)

**Interfaces:**
- Produces:
  - `langfuse_client() -> Langfuse | None` + `reset_langfuse_client() -> None`: cached; `None` unless `LANGFUSE_HOST`, `LANGFUSE_PUBLIC_KEY` and `LANGFUSE_SECRET_KEY` are all set. Constructed with **its own** `opentelemetry.sdk.trace.TracerProvider()` (`tracer_provider=`), never the global one, with `environment=os.getenv("DEPLOY_ENV", "local")`.
  - Context manager `ai_trace(name: str, *, session_id: str | None, input: dict) -> AITrace`. Names are `"yani.chat"` or `"session.analysis"`.
    - Captures `otel_trace_id` from `trace.get_current_span()` **before** creating any Langfuse observation.
    - Uses Langfuse's non-current imperative span/generation API inside a temporary blank `otel_context.attach(otel_context.Context())` / `detach` so Langfuse never mutates Python's active `opentelemetry.context` (`contextvars`) during `llm.complete()`.
  - `AITrace.generation(cfg: AIConfig, prompt: str, result: LLMResult | None, error: BaseException | None) -> None`
  - `AITrace.finish(output: dict, outcome: str, reason: str | None) -> None`
  - With no client, every method is a no-op. Any exception inside them is swallowed and logged once.
- `chat_reply(message, kb_markdown, cfg=None, conversation_id: str | None = None)`. The router passes `body.conversationId`.

- [ ] **Step 1: Failing tests** in `test_ai_trace.py`: disabled without env, isolated `TracerProvider`, does not clobber active OTel span context (`otel_trace_id` matches outer span), survives unreachable host `< 2 s`, passes `conversationId` as `session_id` with usage/model, fallback trace records `outcome` & `reason`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** `ai_trace.py`, wrap `chat_reply` and `analyze_session_notes`, reset cache in `conftest.py`.
- [ ] **Step 4: Run** the whole suite. Expected: PASS.
- [ ] **Step 5: Commit** `feat(ai): trace every model call in Langfuse with an isolated tracer`.

---

### Task 4: AI service: OpenTelemetry tracing, metrics server, log correlation

**Files:**
- Create: `backend/app/telemetry.py`, `backend/tests/test_telemetry.py`
- Modify: `backend/app/main.py`, `backend/requirements.txt`:
  - `opentelemetry-exporter-otlp-proto-http==1.33.1`
  - `opentelemetry-instrumentation-fastapi==0.54b1`
  - `opentelemetry-instrumentation-httpx==0.54b1`
  - `opentelemetry-instrumentation-psycopg==0.54b1`
  - `opentelemetry-instrumentation-logging==0.54b1`

**Interfaces:**
- Produces:
  - `setup_telemetry(app: FastAPI, *, span_exporter=None) -> None`, called once in `main.py`:
    - starts `prometheus_client.start_http_server(int(METRICS_PORT or 9091))` inside FastAPI's **`lifespan`** (skipped when `METRICS_PORT=0`, never at module import time)
    - adds HTTP metrics `http_requests_total{method,route,status}` and `http_request_duration_seconds{method,route}`, where route = matched route's `path` template (or `"unmatched"`)
    - when `OTEL_EXPORTER_OTLP_ENDPOINT` is set (or `span_exporter` is provided): sets the **global** `TracerProvider` (`service.name`, `deployment.environment`), wraps export in a sanitizing/filtering processor that strips `CONTENT_ATTRIBUTE_DENYLIST` keys and drops Langfuse background exporter spans (`/api/public/otel`), and instruments FastAPI (`excluded_urls="/api/health"`), httpx, psycopg (`enable_commenter=False`), and logging (`trace_id`/`span_id`)
  - `CONTENT_ATTRIBUTE_DENYLIST: tuple[str, ...]`: `http.request.body`, `http.response.body`, `db.statement.parameters`, `gen_ai.prompt`, `gen_ai.completion`.

- [ ] **Step 1: Failing tests** in `test_telemetry.py`: tracing off without endpoint; POST `/api/wa/chat` with **both** global `InMemorySpanExporter` and Langfuse enabled produces no customer text in spans, no `/api/public/otel` spans, and FastAPI + httpx spans share the exact same `trace_id` matching Langfuse's `otel_trace_id`; HTTP route-template labels (`/api/sessions/{session_id}/analyze`); unreachable OTLP endpoint still returns 200. Cleanly uninstrument on teardown.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** `telemetry.py` and wire `lifespan` + `setup_telemetry` in `main.py`.
- [ ] **Step 4: Run** the whole suite + `measure_coverage.py`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(ai): OpenTelemetry traces without content, metrics on :9091`.

---

### Task 5: Gateway: metrics server, HTTP and runtime metrics

**Files:**
- Create: `core/observability/metrics.go`, `core/observability/metrics_test.go`
- Modify: `core/main.go`, `core/go.mod`/`go.sum` (`github.com/prometheus/client_golang@v1.22.0`)

**Interfaces:**
- Produces (package `observability`):
  - `var Registry = prometheus.NewRegistry()`, with Go and process collectors
  - `func RegisterDBStats(db *sql.DB)` (`sync.Once` guarded `collectors.NewDBStatsCollector(db, "handayani")`)
  - `func StartMetricsServer(ctx context.Context, addr string) (*http.Server, net.Listener, error)`: serves `/metrics` from `Registry` on `addr` (`":" + METRICS_PORT or 9091`); shuts down when `ctx` ends
  - `func GinMiddleware() gin.HandlerFunc`: records `http_requests_total{method,route,status}` and `http_request_duration_seconds{method,route}`, with route = `c.FullPath()`, or `"unmatched"` when empty. **Re-entry guarded** via a Gin context flag so prefix aliases (`/api/auth/*rest`, `/api/attendance/*rest`) calling `r.HandleContext(c)` record **once** with the resolved target route (e.g. `/api/login`).
- In `main.go`: call `RegisterDBStats` after `database.Connect()`; start the metrics server before serving; `r.Use(observability.GinMiddleware())` first in `newRouter`.

- [ ] **Step 1: Failing tests** in `metrics_test.go`: `TestMiddlewareLabelsRouteTemplate`, `TestUnmatchedRoute`, `TestMiddlewareDoesNotDoubleCountAliasRoute`, `TestMetricsServerServesRegistry`.
- [ ] **Step 2: Run** `cd core; go test ./observability`. Expected: FAIL.
- [ ] **Step 3: Implement**, then check `core/go.mod` strictly prints `go 1.24.3` with no `toolchain` line.
- [ ] **Step 4: Run** `go build ./...`, `go vet ./...`, `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(core): Prometheus metrics on :9091 with route-template labels`.

---

### Task 6: Gateway: WhatsApp, chatbot and AI-proxy metrics; conversation id

**Files:**
- Create: `core/observability/domain.go`, `core/observability/domain_test.go`, `core/handlers/conversationid.go`, `core/handlers/conversationid_test.go`
- Modify:
  - `core/handlers/wasend.go` (`enqueue`, `markFailed`)
  - `core/handlers/waqueue.go` (`markQueuedSent`; `retryOrFail` delegates final failure to `markFailed`)
  - `core/handlers/whatsappevents.go` (`publishWAStatus`) and `core/handlers/whatsapp.go` (`GetWhatsAppStatus` error fallback + `InitWAHAMetrics`)
  - `core/handlers/whatsapp_webhook.go` (`disabled` outcome when `!AIChatEnabled()`)
  - `core/handlers/chatbot.go` (`replyToChatbotMessage` checking `reply.Fallback`, `sendKeywordAck`)
  - `core/handlers/aiclient.go` (`chatReply.Fallback bool`, `chatRequest.ConversationID`, `callChatbotAI(message, conversationID string)`)
  - `core/handlers/aiconfig.go` (`TestAIConfig` calls `callChatbotAI(msg, "")`)
  - `core/handlers/aiproxy.go` (`ProxyToAI` stashes `c.FullPath()` in request context; `ErrorHandler` records it)
  - `core/main.go` (call `handlers.InitWAHAMetrics()`)

**Interfaces:**
- Produces (package `observability`):
  - `func WhatsAppMessage(context, status string)`: `handayani_whatsapp_messages_total{context,status}`; status ∈ `queued|blocked|sent|failed`
  - `func SetWAHAStatus(status string)`: `handayani_waha_session_status{status}`, **pre-initialized to `0` for `WORKING`, `STARTING`, `SCAN_QR_CODE`, `STOPPED`, `FAILED` at startup**, setting `1` for current and `0` for all others
  - `func ChatbotReply(outcome string)`: `handayani_chatbot_replies_total{outcome}`; outcome ∈ `ai|fallback|text_only_notice|keyword_ack|disabled`
  - `func AIProxyError(route string)`: `handayani_ai_proxy_errors_total{route}`
  - `func RegisterQueueDepth(fn func() float64)` (`sync.Once` GaugeFunc `handayani_whatsapp_queue_depth` counting `direction = 'outbound' AND status = 'queued'` with 2 s timeout)
  - `func RegisterSendPaused(fn func() float64)` (`sync.Once` GaugeFunc `handayani_whatsapp_send_paused`: `1` when policy `Paused` or inside active quiet hours, else `0`)
- Produces (handlers): `func conversationID(chatID string) string`: hex of `HMAC-SHA256(CHAT_ID_SALT, chatID)`, first 32 chars; `""` when salt unset.

- [ ] **Step 1: Failing tests** covering conversation ID, pre-initialized WAHA gauge transitions, enqueue/blocked/sent/failed counters, chatbot outcomes (`ai`, `fallback` on error and on `fallback: true`, `text_only_notice`, `keyword_ack`, `disabled`), `conversationId` forwarding, and `AIProxyError` route template.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** counters, call sites, and `InitWAHAMetrics()` in `main.go`.
- [ ] **Step 4: Run** `go build ./...`, `go vet ./...`, `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(core): WhatsApp pipeline, chatbot and AI-proxy metrics; salted conversation id`.

---

### Task 7: Gateway: OpenTelemetry traces end to end

**Files:**
- Create: `core/observability/tracing.go`, `core/observability/tracing_test.go`
- Modify:
  - `core/main.go`
  - `core/handlers/whatsapp_webhook.go` (use `database.DB.WithContext(c.Request.Context())`; pass `context.WithoutCancel(c.Request.Context())` to goroutines)
  - `core/handlers/chatbot.go`: `chatbotDispatch` becomes `func(ctx context.Context, p whatsapp.MessagePayload)`; include `observability.TraceLogPrefix(ctx)` in `[chatbot]` logs; call `SendAndLogCtx(ctx, ...)`
  - `core/handlers/wasend.go` (`SendAndLogCtx` using `database.DB.WithContext(ctx)`)
  - `core/handlers/aiclient.go` (`callChatbotAI(ctx context.Context, message, conversationID string)`, `http.NewRequestWithContext`, `otelhttp.NewTransport`)
  - `core/handlers/aiconfig.go` (`TestAIConfig` passes `c.Request.Context()`)
  - `core/handlers/aiproxy.go` (`proxy.Transport = otelhttp.NewTransport(http.DefaultTransport)`)
  - `core/waha/client.go` (`otelhttp.NewTransport(http.DefaultTransport)`)
  - `core/database/db.go` (`EnableTracing()` installing `gorm.io/plugin/opentelemetry` with `tracing.WithoutQueryVariables()`, `tracing.WithoutMetrics()`)
- Go modules (Go 1.24.3 pinned): `otel@v1.35.0`, `otel/sdk@v1.35.0`, `otlptracehttp@v1.35.0`, `otelgin@v0.60.0`, `otelhttp@v0.60.0`, `gorm.io/plugin/opentelemetry@v0.1.12`.

**Interfaces:**
- Produces:
  - `func SetupTracing(ctx context.Context) (shutdown func(context.Context) error)`: no-op when `OTEL_EXPORTER_OTLP_ENDPOINT` unset; otherwise configures OTLP HTTP exporter, resource, W3C propagator, and a `SpanProcessor` filter that **drops rootless GORM spans** (scope containing `gorm` with `!span.Parent().IsValid()`) so background workers don't spam Tempo.
  - `func TracingEnabled() bool`, `func TraceID(ctx context.Context) string`, `func TraceLogPrefix(ctx context.Context) string`
  - `otelgin` middleware + custom Gin access logger (`trace_id=<hex>`), both guarded against `r.HandleContext` double-execution on `/api/auth/*` and `/api/attendance/*`.

- [ ] **Step 1: Failing tests:** `TestTracingOffWithoutEndpoint`, `TestChatbotRequestCarriesTraceparentAndLogsTraceID`, `TestNoMessageTextInSpans`, `TestRootlessGORMSpansAreDropped`, `TestAliasRouteDoesNotCreateDuplicateServerSpan`, `TestUnreachableCollectorDoesNotBlock`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** and wire in `main.go` (call `SetupTracing`, `database.EnableTracing()`, shutdown after `srv.Shutdown`).
- [ ] **Step 4: Run** `go build ./...`, `go vet ./...`, `go test ./...`; verify `core/go.mod` is `go 1.24.3` with no `toolchain`; verify `docker build ./core` succeeds.
- [ ] **Step 5: Commit** `feat(core): OpenTelemetry traces from webhook through the AI call`.

---

### Task 8: Dashboards and alert rules as code

**Files:**
- Create:
  - `deploy/observability/dashboards/public/yani-ai-agent.json`
  - `deploy/observability/dashboards/public/platform.json`
  - `deploy/observability/dashboards/public/whatsapp-pipeline.json`
  - `deploy/observability/dashboards/owner/business.json`
  - `deploy/observability/dashboards/owner/logs-traces.json`
  - `deploy/observability/rules/handayani.promrules.yaml` (plain Prometheus `groups:` for `promtool` + Compose)
  - `deploy/observability/rules/handayani.rules.yaml` (K8s `PrometheusRule` wrapping the exact same groups)
  - `deploy/observability/rules/handayani.rules.test.yaml` (promtool unit tests)

**Interfaces:**
- Every public dashboard uses datasource uid `prometheus`, `namespace` variable (`handayani`, `handayani-staging`, `local`; default `handayani`), and only metric names from Tasks 2/4/5/6 and standard exporters.
- Alerts (with review guards):
  - `AIFallbackRateHigh`: `namespace="handayani"`, fallback+stub rate > 20 % over 15 m AND `increase(ai_requests_total[15m]) >= 5`
  - `AIModelErrors`: rate of `ai_fallbacks_total{reason=~"http_error|network|timeout"}` > 0 for 10 m
  - `WAHANotWorking`: `(handayani_waha_session_status{namespace="handayani",status="WORKING"} == 0) or absent(handayani_waha_session_status{namespace="handayani",status="WORKING"})` for 10 m
  - `WhatsAppBacklogGrowing`: `deriv(handayani_whatsapp_queue_depth[15m]) > 0` and depth > 20 and `handayani_whatsapp_send_paused == 0` for 15 m
  - `PostgresDown`: `cnpg_collector_up == 0` for 5 m
  - `PodRestartLoop`: restarts > 3 in 15 m
  - `Gateway5xx`: > 5 % for 10 m AND `increase(http_requests_total[10m]) >= 20`
  - `ObservabilityVolumeFilling`: > 0.75 (warning) and > 0.90 (critical) for PVCs in `observability` and `langfuse`

- [ ] **Step 1: Failing test:** write `handayani.rules.test.yaml` and run `promtool test rules` via `prom/prometheus:v2.55.1`. Expected: FAIL.
- [ ] **Step 2: Implement** `handayani.promrules.yaml` and `handayani.rules.yaml`, then run `promtool test rules`. Expected: `SUCCESS`.
- [ ] **Step 3: Build and validate** all 5 dashboard JSONs and verify all referenced custom metric names exist.
- [ ] **Step 4: Commit** `feat(observability): dashboards and alert rules as code`.

---

### Task 9: Cluster stack: `deploy/observability`

**Files (create):**
- `.gitattributes` (`*.sh text eol=lf`)
- `deploy/observability/README.md` (with ≤ 5 GB RAM budget table, all secrets including Langfuse v3 `NEXTAUTH_SECRET`/`SALT`/`ENCRYPTION_KEY`/`NEXTAUTH_URL`, read-only Postgres user SQL, install order, staging project creation, indefinite retention & manual trace deletion)
- `deploy/observability/install.sh` (LF, pinned chart versions)
- `deploy/observability/namespaces.yaml`
- `deploy/observability/langfuse-postgres.yaml` (CNPG Cluster, 1 instance, 10 Gi)
- `deploy/observability/langfuse-clickhouse.yaml` (standalone `StatefulSet` + `Service` + low-RAM `ConfigMap`, `clickhouse/clickhouse-server:24.8-alpine`, 50 Gi PVC, `<max_server_memory_usage>` ~900 MiB, disabled `*_log` system tables)
- `deploy/observability/kustomization.yaml`
- `deploy/observability/values/kube-prometheus-stack.yaml` (Owner Grafana `ops.<domain>`, Prometheus 15 d / 20 Gi with `--query.timeout=15s`, `--query.max-samples=20000000`, `--query.max-concurrency=10`, `kube-state-metrics` `metricRelabelings` dropping `kube_secret_info|kube_configmap_info|kube_ingress_.*`, Alertmanager `null` receiver)
- `deploy/observability/values/grafana-public.yaml` (anonymous Viewer, login disabled, `explore.enabled: false`, Prometheus only, `grafana.<domain>`, home dashboard = Yani)
- `deploy/observability/values/loki.yaml` (single binary, filesystem, 168 h, 10 Gi)
- `deploy/observability/values/tempo.yaml` (monolithic, 72 h, 10 Gi, OTLP)
- `deploy/observability/values/alloy.yaml` + `deploy/observability/alloy/config.alloy` (pod logs relabelled to `service` + `namespace` → Loki; OTLP → delete denylist attributes → replace `(?:\+62|\b62|\b0)8\d{7,12}\b` with `[redacted]` → Tempo)
- `deploy/observability/values/langfuse.yaml` (`postgresql.deploy: false`, `clickhouse.deploy: false`, Redis + MinIO 20 Gi, `AUTH_DISABLE_SIGNUP=true`, `NEXTAUTH_URL`/`NEXTAUTH_SECRET`/`SALT`/`ENCRYPTION_KEY`, `LANGFUSE_INIT_*`)
- `deploy/observability/networkpolicies.yaml`

**Files (modify, app side):**
- `deploy/k8s/base/core.yaml`, `deploy/k8s/base/ai.yaml`, `deploy/k8s/base/config.yaml`, `deploy/k8s/overlays/staging/kustomization.yaml`, `deploy/k8s/base/postgres.yaml`, `deploy/k8s/base/monitoring.yaml` (new), `deploy/k8s/base/kustomization.yaml`
- `deploy/k8s/base/networkpolicies.yaml`: add `observability` → `core`/`ai` `:9091`, `observability` → `postgres` `:9187`, and **Owner Grafana pod only** (`observability` + `podSelector`) → `postgres` `:5432`
- `.github/workflows/images.yml`: validate `deploy/observability` Kustomize + `helm template` + `kubeconform` + `promtool test rules`

- [ ] **Step 1: Inspect real chart schemas** (`helm show values`) and write all files with pinned versions.
- [ ] **Step 2: Verify rendering** through `kubectl kustomize`, `alpine/helm:3.16.3 template`, and `kubeconform` (`Invalid: 0, Errors: 0`).
- [ ] **Step 3: Commit** `feat(deploy): observability stack: public/owner Grafana, Prometheus, Loki, Tempo, Alloy, Langfuse`.

---

### Task 10: Compose profile `observability`

**Files:**
- Modify: `compose.yml`
- Create: `deploy/observability/compose/{prometheus.yml,config.alloy,loki.yaml,tempo.yaml,clickhouse-low-mem.xml}`, `deploy/observability/compose/grafana-public/` and `grafana-owner/` provisioning

**Interfaces:**
- Services under `profiles: [observability]`: `prometheus` (`127.0.0.1:9090:9090`, scraping `core:9091`/`ai:9091` with `namespace="local"`, `service="core"/"ai"`), `loki`, `tempo` (`127.0.0.1:3200:3200`), `alloy` (relabeling `com.docker.compose.service` → `service`, `namespace="local"`), `grafana-public` (`:3001`), `grafana-owner` (`:3002`), `langfuse-web` (`:3003`, headless init keys for local dev), `langfuse-worker`, `langfuse-clickhouse` (low-RAM XML), `langfuse-redis`, `langfuse-minio`, `langfuse-db`.
- Default `docker compose up` remains unchanged.

- [ ] **Step 1: Write** the files and verify `docker compose config` and `docker compose --profile observability config`.
- [ ] **Step 2: Commit** `feat(compose): observability profile mirroring the cluster stack`.

---

### Task 11: End-to-end verification (local)

**Files:**
- Create `scripts/send-test-webhook.sh` (LF, unique `payload.id`, `HMAC-SHA512` `X-Webhook-Hmac`).

- [ ] **Step 1:** Bring up `OTEL_EXPORTER_OTLP_ENDPOINT=http://alloy:4318 docker compose --profile observability up --build -d` with Langfuse init keys wired to `ai`.
- [ ] **Step 2: Phase A (Keyless):** Run session analysis (`stub`, `no_key`), `POST /api/admin/ai/config/test` (`fallback`, `no_key`), and signed webhook (`handayani_chatbot_replies_total{outcome="disabled"}`). Verify `:3001` anonymous datasources (Prometheus only), `loki` query failure, PII-free labels, and Yani dashboard `no_key` metrics.
- [ ] **Step 3: Phase B (Webhook end-to-end trace):** Restart `core`/`ai` with `AI_API_KEY=dummy-key` and `AI_BASE_URL=http://127.0.0.1:9/v1`, enable `chatEnabled: true`, send signed webhook `"halo, NOMOR 6281234567890"`. Verify Tempo `core → ai` trace (no PII), Langfuse `yani.chat` trace (`sessionId` hash + matching `otel_trace_id`), Loki `{service="core"} |= "chatbot"` lines with `trace_id=`, and graceful resilience with `tempo` and `langfuse-web` stopped.
- [ ] **Step 4:** Tear down compose stack cleanly, run full Go and Python suites, commit `test(observability): add webhook test helper and verify end-to-end stack`.

---

### Task 12: Docs

**Files:** `CLAUDE.md`, `README.md`, `DOCKER.md`, `deploy/k8s/README.md`

- [ ] **Step 1:** Document observability conventions, metric/tracing locations, env vars, and Compose profile in `CLAUDE.md`; update `README.md`, `DOCKER.md`, and `deploy/k8s/README.md`.
- [ ] **Step 2: Commit** `docs: observability`.
