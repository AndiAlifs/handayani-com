# Observability (AI agent + platform) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A live public Grafana with AI-agent and platform metrics, plus owner-only Langfuse (full AI conversations), Tempo (request traces) and Loki (logs), in Kubernetes and in a compose profile.

**Architecture:** Both services expose PII-free Prometheus metrics on a separate port 9091 and send content-free OpenTelemetry traces to Grafana Alloy, which forwards them to Tempo and tails pod logs into Loki. The AI service also records every model call in self-hosted Langfuse through an isolated tracer. Two Grafana instances: a public one (anonymous, Prometheus only) and an owner one (login; every data source).

**Tech Stack:** Go 1.24 (Gin, GORM, `prometheus/client_golang`, OpenTelemetry Go + `otelgin`/`otelhttp`, `gorm.io/plugin/opentelemetry`) · Python (FastAPI, `prometheus-client`, OpenTelemetry SDK + FastAPI/httpx/psycopg instrumentation, `langfuse` v3) · Helm charts: kube-prometheus-stack, grafana, loki, tempo, alloy, langfuse · CloudNativePG · Kustomize · docker compose.

**Spec:** `docs/superpowers/specs/2026-11-30-observability-design.md`

## Deviations from the spec (decided while planning; flag them to the owner)

1. **Two Grafana instances instead of two orgs in one Grafana.** Grafana cannot provision organisations from files, and creating them by API at runtime makes dashboards and data sources race the org's existence. A separate public Grafana whose only data source is Prometheus enforces the same rule ("public sees only Prometheus") with plain file provisioning. Public: `grafana.<domain>`. Owner: `ops.<domain>`.
2. **Alerts as `PrometheusRule` + Alertmanager**, not Grafana-managed alerts. They are versioned, testable with `promtool test rules`, and routed to a `null` receiver until the owner adds one. Same rules, same thresholds.
3. **`json_mode_retry` is its own counter** (`ai_llm_json_mode_retries_total{feature}`), not a fallback reason. A retry that then succeeds is not a fallback. A transport failure gets the fallback reason `network`.
4. **Cost comes from a price table only** (env `AI_PRICES_USD_PER_MTOK`). Asking OpenRouter for its own cost needs an extra request field that other providers may reject.

## Global Constraints

- `core/go.mod` keeps `go 1.24.3`. After every `go get`, `grep '^go ' core/go.mod` must print `go 1.24.3`. Pick older module versions until it does.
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
- Retention: Prometheus 15 d / 20 Gi; Loki 7 d / 10 Gi; Tempo 3 d / 10 Gi; Langfuse kept indefinitely (ClickHouse 50 Gi, MinIO 20 Gi), with volume alerts at 75 % and 90 %.
- Hostnames: `grafana.<domain>` (public), `ops.<domain>` (owner Grafana), `langfuse.<domain>`.
- Namespaces: `observability`, `langfuse`. Monitored app namespaces: `handayani`, `handayani-staging`.
- Commits: no `Co-Authored-By` / "Generated with" trailers (user policy).

## Review Focus

1. **A visitor queries the public Grafana API directly** (`/api/ds/query` with any PromQL, `/api/datasources`). Expected: only the Prometheus data source exists, and no series carries a phone number, name or student token. Pinned by Task 11's data-source assertion and Task 6's route-label test.
2. **Customer text inside spans.** The chat body, prompt or reply must never appear in a Tempo span attribute, even when an auto-instrumentation records request bodies. Pinned by Task 4's in-memory exporter test, and by the Alloy redaction processor in Task 9.
3. **Observability backends down.** With Alloy, Tempo, Loki or Langfuse unreachable, a WhatsApp message still gets its reply within the gateway's 30 s window. Pinned by Task 3 (Langfuse unreachable) and Task 7 (OTLP endpoint unreachable).
4. **Langfuse's spans landing in Tempo.** The Langfuse SDK must not register on the global tracer provider. Pinned by Task 3's isolation test.
5. **Staging with no AI key.** Every chat is a fallback (`reason="no_key"`) and every analysis a stub. Dashboards must show that as the expected state, not empty panels. Pinned by Task 2's `no_key` outcome test and Task 11's check that the Yani dashboard shows a `no_key` fallback with the namespace selector switched.

---

### Task 1: Prerequisite: `AI_*` env rename and commit the Kubernetes work

The configurable provider (commits `82ffa32`, `9c42d26`) reads `AI_BASE_URL`, `AI_API_KEY`, `AI_MODEL`. Compose and `deploy/k8s` still pass `GEMINI_*`. The Kubernetes readiness work is uncommitted in the working tree.

**Files:**
- Modify: `compose.yml` (core + ai env, header comment), `deploy/k8s/base/config.yaml` (`GEMINI_MODEL` → `AI_MODEL: openai/gpt-4o-mini`, add `AI_BASE_URL: https://openrouter.ai/api/v1`), `deploy/k8s/base/core.yaml` and `deploy/k8s/base/ai.yaml` (secret key `GEMINI_API_KEY` → `AI_API_KEY`), `deploy/k8s/README.md` (secret creation command), `core/.env.example`, `README.md`, `DOCKER.md`.

- [ ] **Step 1:** `grep -rn GEMINI compose.yml deploy core/.env.example backend/.env.example README.md DOCKER.md CLAUDE.md` and replace each with the `AI_*` names (prose: "Gemini" → "the AI provider").
- [ ] **Step 2: Verify.** `docker compose config >/dev/null`; `kubectl kustomize deploy/k8s/overlays/prod | ~/go/bin/kubeconform -strict -summary -ignore-missing-schemas -schema-location default -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'` → `Invalid: 0, Errors: 0`; the grep from step 1 finds nothing.
- [ ] **Step 3: Commit only the Kubernetes-readiness files** (everything in `git status` except `docs/planned/2026-11-29-code-review-fix-plan.md`, which belongs to another session), plus this rename and the spec, as `feat(deploy): Kubernetes readiness: single-pod workers, prod seeding, images, manifests, CI`.

---

### Task 2: AI service: call result and outcome metrics

**Files:**
- Modify: `backend/app/llm.py`, `backend/app/ai.py`, `backend/app/wa_ai.py`, `backend/requirements.txt` (`prometheus-client`)
- Create: `backend/app/ai_metrics.py`, `backend/tests/test_ai_metrics.py`
- Test: `backend/tests/test_llm.py` (extend)

**Interfaces:**
- Produces (llm.py):
  - `@dataclass class LLMResult: data: dict; content: str; model: str; prompt_tokens: int | None; completion_tokens: int | None; latency_s: float; json_mode_retry: bool`
  - `complete(cfg: AIConfig, prompt: str) -> LLMResult`
  - `complete_json(cfg, prompt) -> dict` stays and returns `complete(...).data`.
  - `LLMError` gains `reason: str`, one of `"http_error"`, `"bad_json"`, `"empty_reply"`.
- Produces (ai_metrics.py):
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
  - `price_per_mtok(model: str) -> tuple[float, float] | None`, read from the `AI_PRICES_USD_PER_MTOK` JSON (`{"openai/gpt-4o-mini": [0.15, 0.60]}`, input/output per million tokens). Invalid JSON is treated as empty.
  - `record_llm(feature: str, cfg: AIConfig, result: LLMResult) -> None`
  - `record_outcome(feature: str, outcome: str, reason: str | None = None) -> None`, with outcome in `ok | fallback | stub | error`
  - `record_citations(citations: list[str]) -> None`: source type = the text before the first `-` of each id (`kursus-3` → `kursus`)
  - `provider_host(base_url: str) -> str`
- Callers:
  - `ai.py::analyze_session_notes` records `stub` + `no_key` when `not cfg.usable`, `ok` on success, and `stub` + `fallback_reason(exc)` in the except branch.
  - `wa_ai.py::chat_reply` records `fallback` + `no_key` / `empty_message` / `fallback_reason(exc)` / `empty_reply` (from `_parse_reply`'s empty branch), or `ok`, then citations.
  - Both set `ai_kb_size_bytes` to `len(kb_markdown.encode())` for chat.

- [ ] **Step 1: Failing tests** in `test_llm.py`:
  - `test_complete_returns_usage_and_latency`: the fake response carries `"usage": {"prompt_tokens": 120, "completion_tokens": 30}`, giving `prompt_tokens == 120`, `completion_tokens == 30`, `latency_s >= 0`, `json_mode_retry is False`.
  - `test_complete_flags_json_mode_retry`: a 400 then a 200 gives `json_mode_retry is True`.
  - `test_llm_error_reasons`: a 500 gives `reason == "http_error"`, content `"not json"` gives `"bad_json"`, content `"[]"` gives `"bad_json"`.
- [ ] **Step 2: Failing tests** in `test_ai_metrics.py`. Read values with `REGISTRY.get_sample_value(name, labels)`, as before/after deltas:
  - `test_chat_without_key_counts_fallback_no_key`: `chat_reply("halo", "kb", cfg_without_key)` increments `ai_requests_total{feature="chat",outcome="fallback"}` and `ai_fallbacks_total{feature="chat",reason="no_key"}` by 1.
  - `test_analysis_without_key_counts_stub_no_key`.
  - `test_chat_ok_records_tokens_cost_and_citations`:
    - with `AI_PRICES_USD_PER_MTOK='{"m":[1.0,2.0]}'`, model `m`, usage 1000/500 and reply citations `["kursus-3","mekanisme-1","kursus-9"]`
    - tokens prompt +1000 and completion +500
    - cost +`0.002`
    - `ai_chat_citations_total{source_type="kursus"}` +2
  - `test_chat_timeout_reason`: the fake transport raises `httpx.ReadTimeout`, giving reason `"timeout"`.
  - `test_unknown_model_costs_nothing`: cost unchanged.
  - `test_no_label_value_contains_message_text`: after `chat_reply("NOMOR 6281234567890 halo", ...)`, no sample label value in `REGISTRY.collect()` contains `6281234567890` or `halo`.
- [ ] **Step 3: Run** `python -m pytest backend/tests -q -p no:faulthandler`. Expected: the new tests FAIL.
- [ ] **Step 4: Implement** `LLMResult`/`complete` (time with `time.perf_counter()`; read `usage` defensively), `ai_metrics.py`, and the caller bookkeeping.
- [ ] **Step 5: Run** the whole Python suite. Expected: PASS (153 existing + new).
- [ ] **Step 6: Commit** `feat(ai): count every AI outcome, fallback reason, token and cost`.

---

### Task 3: AI service: Langfuse traces (owner-only content)

**Files:**
- Create: `backend/app/ai_trace.py`, `backend/tests/test_ai_trace.py`
- Modify: `backend/app/models.py` (`ChatRequest.conversationId: Optional[str] = None`), `backend/app/routers/whatsapp_ai.py`, `backend/app/routers/sessions.py`, `backend/app/wa_ai.py`, `backend/app/ai.py`, `backend/requirements.txt` (`langfuse` 3.x, pinned)

**Interfaces:**
- Produces:
  - `langfuse_client() -> Langfuse | None`: cached; `None` unless `LANGFUSE_HOST`, `LANGFUSE_PUBLIC_KEY` and `LANGFUSE_SECRET_KEY` are all set. It is constructed with **its own** `opentelemetry.sdk.trace.TracerProvider()` (the SDK's `tracer_provider=` argument), never the global one, with `environment=os.getenv("DEPLOY_ENV", "local")`.
  - Context manager `ai_trace(name: str, *, session_id: str | None, input: dict) -> AITrace`. Names are `"yani.chat"` or `"session.analysis"`.
  - `AITrace.generation(cfg: AIConfig, prompt: str, result: LLMResult | None, error: BaseException | None) -> None`
  - `AITrace.finish(output: dict, outcome: str, reason: str | None) -> None`
  - With no client, every method is a no-op. Any exception inside them is swallowed and logged once.
  - The trace metadata carries `otel_trace_id`: the current OpenTelemetry span's trace id as hex, or absent.
- `chat_reply(message, kb_markdown, cfg=None, conversation_id: str | None = None)`. The router passes `body.conversationId`.

- [ ] **Step 1: Failing tests:**
  - `test_disabled_without_env`: with no `LANGFUSE_*` env, `langfuse_client() is None`, and `chat_reply` behaves exactly as before.
  - `test_client_uses_isolated_tracer_provider`: set the env (host `http://127.0.0.1:9`) and install a global `TracerProvider` with an `InMemorySpanExporter`. Then:
    - `langfuse_client()._otel_tracer` (or the SDK's equivalent accessor; read the installed version) is not from `trace.get_tracer_provider()`
    - after a traced `chat_reply` with a fake LLM and a force flush, the global in-memory exporter holds **no** span whose attributes contain the prompt text.
  - `test_trace_survives_unreachable_langfuse`: with the host `http://127.0.0.1:9`, `chat_reply` with a fake LLM returns the model's reply within 2 s and raises nothing.
  - `test_chat_passes_conversation_id_as_session`: with the client replaced by a recording fake, `session_id == "abc123"` and `input == {"message": "halo"}`. The generation's `usage` carries 120/30 and the `model`.
  - `test_fallback_trace_has_reason`: no key gives `finish(outcome="fallback", reason="no_key")`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** `ai_trace.py`, then wrap `chat_reply` and `analyze_session_notes` (input for analysis: `{"session_id": session.id, "notes": raw_notes}`).
- [ ] **Step 4: Run** the whole suite. Expected: PASS.
- [ ] **Step 5: Commit** `feat(ai): trace every model call in Langfuse with an isolated tracer`.

---

### Task 4: AI service: OpenTelemetry tracing, metrics server, log correlation

**Files:**
- Create: `backend/app/telemetry.py`, `backend/tests/test_telemetry.py`
- Modify: `backend/app/main.py`, `backend/requirements.txt`:
  - `opentelemetry-sdk`
  - `opentelemetry-exporter-otlp-proto-http`
  - `opentelemetry-instrumentation-fastapi`
  - `opentelemetry-instrumentation-httpx`
  - `opentelemetry-instrumentation-psycopg`
  - `opentelemetry-instrumentation-logging`
  - all pinned to one compatible release set

**Interfaces:**
- Produces:
  - `setup_telemetry(app: FastAPI) -> None`, called once in `main.py`. It:
    - starts `prometheus_client.start_http_server(int(METRICS_PORT or 9091))` unless `METRICS_PORT=0` (tests)
    - adds HTTP metrics `http_requests_total{method,route,status}` and `http_request_duration_seconds{method,route}`, where route = the matched route's `path` template
    - when `OTEL_EXPORTER_OTLP_ENDPOINT` is set: sets the **global** `TracerProvider` with resource `service.name`=`OTEL_SERVICE_NAME` or `ai` and `deployment.environment`=`DEPLOY_ENV`, a `BatchSpanProcessor(OTLPSpanExporter())`, and instruments FastAPI (`excluded_urls="/api/health"`), httpx and psycopg (`enable_commenter=False`, no parameters)
    - enables log correlation (`trace_id`/`span_id` in the log format)
  - `CONTENT_ATTRIBUTE_DENYLIST: tuple[str, ...]`: `http.request.body`, `http.response.body`, `db.statement.parameters`, `gen_ai.prompt`, `gen_ai.completion`.

- [ ] **Step 1: Failing tests:**
  - `test_tracing_off_without_endpoint`: the global provider stays the default no-op.
  - `test_spans_carry_no_customer_text`: with an in-memory exporter installed via a test hook `setup_telemetry(app, span_exporter=...)`, POST `/api/wa/chat` with `{"message": "NOMOR 6281234567890 halo", "conversationId": "c1"}` and a fake LLM. No span attribute or event value contains `6281234567890` or `halo`; a span named for `POST /api/wa/chat` exists, plus an httpx client span to the fake provider.
  - `test_http_metrics_use_route_template`: GET `/api/rag/knowledge-sync` gives the label `route="/api/rag/knowledge-sync"`. An analyze call on `/api/sessions/7/analyze` gives `route="/api/sessions/{session_id}/analyze"`.
  - `test_unreachable_endpoint_does_not_fail_requests`: with `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:9`, a chat request still returns 200.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** `telemetry.py`; call it from `main.py`.
- [ ] **Step 4: Run** the whole suite. Expected: PASS.
- [ ] **Step 5: Commit** `feat(ai): OpenTelemetry traces without content, metrics on :9091`.

---

### Task 5: Gateway: metrics server, HTTP and runtime metrics

**Files:**
- Create: `core/observability/metrics.go`, `core/observability/metrics_test.go`
- Modify: `core/main.go` (start the server, add the middleware), `core/go.mod`/`go.sum` (`github.com/prometheus/client_golang`)

**Interfaces:**
- Produces (package `observability`):
  - `var Registry = prometheus.NewRegistry()`, with the Go and process collectors
  - `func RegisterDBStats(db *sql.DB)` (`collectors.NewDBStatsCollector(db, "handayani")`)
  - `func StartMetricsServer(ctx context.Context, addr string) *http.Server`: serves `/metrics` from `Registry` on `addr` (`":" + METRICS_PORT or 9091`); shut down when ctx ends
  - `func GinMiddleware() gin.HandlerFunc`: records `http_requests_total{method,route,status}` and `http_request_duration_seconds{method,route}`, with route = `c.FullPath()`, or `"unmatched"` when empty
- In `main.go`: call `RegisterDBStats` after `database.Connect()`; start the server before serving; `r.Use(observability.GinMiddleware())` first in `newRouter`.

- [ ] **Step 1: Failing tests:**
  - `TestMiddlewareLabelsRouteTemplate`: on a gin engine with `GET /s/:token`, request `/s/abc123SECRET`. `testutil.CollectAndCount`/gather finds a series with `route="/s/:token"`, and no label value contains `abc123SECRET`.
  - `TestUnmatchedRoute`: `/nope` gives `route="unmatched"`, `status="404"`.
  - `TestMetricsServerServesRegistry`: `StartMetricsServer(ctx, "127.0.0.1:0")`. Get the listener address from the returned server, or make the function take a `net.Listener` for tests. `GET /metrics` returns 200 and contains `go_goroutines`.
- [ ] **Step 2: Run** `cd core && go test ./observability`. Expected: FAIL.
- [ ] **Step 3: Implement**, then check `grep '^go ' go.mod` prints `go 1.24.3`.
- [ ] **Step 4: Run** `go build ./... && go vet ./... && go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(core): Prometheus metrics on :9091 with route-template labels`.

---

### Task 6: Gateway: WhatsApp, chatbot and AI-proxy metrics; conversation id

**Files:**
- Create: `core/observability/domain.go`, `core/observability/domain_test.go`, `core/handlers/conversationid.go`, `core/handlers/conversationid_test.go`
- Modify:
  - `core/handlers/wasend.go` (`enqueue`, `markFailed`)
  - `core/handlers/waqueue.go` (`markQueuedSent`, `retryOrFail`)
  - `core/handlers/whatsapp.go` (`syncSession`)
  - `core/handlers/chatbot.go` (`replyToChatbotMessage`, `sendKeywordAck`)
  - `core/handlers/aiclient.go`: `chatRequest.ConversationID string \`json:"conversationId,omitempty"\``; the signature becomes `callChatbotAI(message, conversationID string)`, and Task 7 adds a leading `ctx`
  - `core/handlers/aiproxy.go` (proxy `ErrorHandler` counts)

**Interfaces:**
- Produces (package `observability`):
  - `func WhatsAppMessage(context, status string)`: `handayani_whatsapp_messages_total{context,status}`; status ∈ `queued|blocked|sent|failed`
  - `func SetWAHAStatus(status string)`: `handayani_waha_session_status{status}`, 1 for the current status and 0 for every status seen before
  - `func ChatbotReply(outcome string)`: `handayani_chatbot_replies_total{outcome}`; outcome ∈ `ai|fallback|text_only_notice|keyword_ack`
  - `func AIProxyError(route string)`: `handayani_ai_proxy_errors_total{route}`
  - `func RegisterQueueDepth(fn func() float64)`: `handayani_whatsapp_queue_depth`, a GaugeFunc; the handlers pass a `COUNT(*)` of `status = 'queued'` rows
- Produces (handlers): `func conversationID(chatID string) string`: hex of `HMAC-SHA256(CHAT_ID_SALT, chatID)`, first 32 chars; `""` when the salt is unset.

- [ ] **Step 1: Failing tests:**
  - `TestConversationIDIsSaltedAndStable`:
    - with the salt `s1`, the same chat id gives the same 32-character hex twice
    - a different id gives a different value
    - the result does not contain the digits of the number
    - with the salt `s2` the value differs
    - with no salt it is `""`
  - `TestEnqueueCountsByContext` (`newTestDB`): `SendAndLog("6281@c.us", "x", "lead_welcome", nil)` increments `{context="lead_welcome",status="queued"}`. An opted-out number increments `status="blocked"`.
  - `TestSendOutcomesCounted`: `markQueuedSent` adds `status="sent"`; a final `retryOrFail` adds `status="failed"`.
  - `TestChatbotOutcomes`:
    - an AI reply counts `ai`
    - a failing AI client counts `fallback`
    - an empty body counts `text_only_notice`
    - the chatbot request carries `conversationId` when the salt is set
    - use the existing `chatbotDispatch`/`aiServiceURL` test seams with an `httptest` AI server
  - `TestWAHAStatusGaugeSwitches`: `SetWAHAStatus("SCAN_QR_CODE")` then `SetWAHAStatus("WORKING")` leaves WORKING at 1 and SCAN_QR_CODE at 0.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** the counters at the named call sites. Register the queue-depth GaugeFunc in `main.go` after the database is set up.
- [ ] **Step 4: Run** `go build ./... && go vet ./... && go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(core): WhatsApp pipeline, chatbot and AI-proxy metrics; salted conversation id`.

---

### Task 7: Gateway: OpenTelemetry traces end to end

**Files:**
- Create: `core/observability/tracing.go`, `core/observability/tracing_test.go`
- Modify:
  - `core/main.go`
  - `core/handlers/whatsapp_webhook.go` (pass `c.Request.Context()` on)
  - `core/handlers/chatbot.go`: `chatbotDispatch` becomes `func(ctx context.Context, p whatsapp.MessagePayload)`; detach with `context.WithoutCancel(ctx)` before the goroutine
  - `core/handlers/aiclient.go` (`callChatbotAI(ctx context.Context, message, conversationID string)`, `http.NewRequestWithContext`)
  - `core/handlers/aiproxy.go` (`proxy.Transport = otelhttp.NewTransport(http.DefaultTransport)`)
  - the WAHA client constructor (`core/waha`), whose transport becomes `otelhttp.NewTransport(...)`
  - `core/database/db.go` (GORM tracing plugin with `tracing.WithoutQueryVariables()`, only when tracing is on)
- Go modules: OTel SDK, `otlptracehttp`, `otelgin`, `otelhttp`, `gorm.io/plugin/opentelemetry` (versions that keep `go 1.24.3`)

**Interfaces:**
- Produces:
  - `func SetupTracing(ctx context.Context) (shutdown func(context.Context) error)`:
    - with `OTEL_EXPORTER_OTLP_ENDPOINT` unset, returns a no-op and leaves the global provider untouched
    - otherwise sets the global provider (resource `service.name`=`core`, `deployment.environment`=`DEPLOY_ENV`, batch exporter) and the W3C propagator
  - `func TracingEnabled() bool`
  - In `newRouter`: `r.Use(otelgin.Middleware("core", otelgin.WithFilter(skip /api/health, /api/ready)))`.
  - The Gin access log line gains `trace_id=<hex>`; replace `gin.Default()` with `gin.New()` + `gin.Recovery()` + a `gin.LoggerWithFormatter` that prints it.

- [ ] **Step 1: Failing tests:**
  - `TestTracingOffWithoutEndpoint`: `SetupTracing` returns a shutdown that returns nil, and `TracingEnabled()` is false.
  - `TestChatbotRequestCarriesTraceparent`:
    - set a global provider with an in-memory exporter (test hook `setupTracingWith(exporter)`)
    - invoke the webhook handler for an inbound text message against an `httptest` AI server that records headers
    - the AI request has a `traceparent` header whose trace id equals the webhook span's
  - `TestNoMessageTextInSpans`: in the same run, no span attribute value contains the message body or the phone number.
  - `TestUnreachableCollectorDoesNotBlock`: with the endpoint `http://127.0.0.1:9`, a handler request completes in under 1 s.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement**, calling `SetupTracing` in `main()` before the router and the shutdown after `srv.Shutdown`.
- [ ] **Step 4: Run** `go build ./... && go vet ./... && go test ./...`. Expected: PASS; `grep '^go ' go.mod` prints `go 1.24.3`.
- [ ] **Step 5: Commit** `feat(core): OpenTelemetry traces from webhook through the AI call`.

---

### Task 8: Dashboards and alert rules as code

**Files:**
- Create:
  - `deploy/observability/dashboards/public/yani-ai-agent.json`
  - `deploy/observability/dashboards/public/platform.json`
  - `deploy/observability/dashboards/public/whatsapp-pipeline.json`
  - `deploy/observability/dashboards/owner/business.json` (Postgres data source, uid `postgres-${env}`)
  - `deploy/observability/dashboards/owner/logs-traces.json`
  - `deploy/observability/rules/handayani.rules.yaml` (PrometheusRule)
  - `deploy/observability/rules/handayani.rules.test.yaml` (promtool unit tests)

**Interfaces:**
- Every public dashboard:
  - uses data source uid `prometheus`
  - has a `namespace` variable (values `handayani`, `handayani-staging`, `local`; default `handayani`)
  - uses only the metric names from Tasks 2, 4, 5, 6 and the standard exporters
- The Yani dashboard has, at minimum:
  - requests by outcome
  - fallback rate % and fallbacks by reason
  - p50/p95 model latency
  - tokens per minute (prompt/completion)
  - cost per day (USD)
  - citations by source type
  - knowledge-base size
  - analysis vs chat volume
- Alerts:
  - `AIFallbackRateHigh`: > 20 % over 15 m, per namespace
  - `AIModelErrors`: rate of `ai_fallbacks_total{reason=~"http_error|network|timeout"}` > 0 for 10 m
  - `WAHANotWorking`: `handayani_waha_session_status{status="WORKING"} == 0` for 10 m
  - `WhatsAppBacklogGrowing`: `deriv(handayani_whatsapp_queue_depth[15m]) > 0` and depth > 20
  - `PostgresDown`: CNPG `cnpg_collector_up == 0` for 5 m
  - `PodRestartLoop`: kube-state restarts > 3 in 15 m
  - `Gateway5xx`: > 5 % for 10 m
  - `ObservabilityVolumeFilling`: `kubelet_volume_stats_used_bytes / capacity` > 0.75 (warning) and > 0.90 (critical), for PVCs in `observability` and `langfuse`

- [ ] **Step 1: Failing test:** write `handayani.rules.test.yaml` with one series-driven case per alert (fires and does not fire). Run `docker run --rm -v "$PWD/deploy/observability/rules:/r" prom/prometheus:v2.55.1 promtool test rules /r/handayani.rules.test.yaml`. Expected: FAIL (no rules).
- [ ] **Step 2: Implement** the rules, then run promtool. Expected: `SUCCESS`.
- [ ] **Step 3: Build the dashboards.** Validate each with `python -c "import json,sys; [json.load(open(f)) for f in sys.argv[1:]]" deploy/observability/dashboards/*/*.json`. Check that every `expr` mentions a metric that exists:
  - `grep -o '[a-z_]*_total\|ai_[a-z_]*\|handayani_[a-z_]*' ... | sort -u`, compared against the names in Tasks 2/4/5/6
  - full check in Task 11 with live data
- [ ] **Step 4: Commit** `feat(observability): dashboards and alert rules as code`.

---

### Task 9: Cluster stack: `deploy/observability`

**Files (create):**
- `deploy/observability/README.md`
- `deploy/observability/install.sh`
- `deploy/observability/namespaces.yaml`
- `deploy/observability/kustomization.yaml`: configMapGenerator for the dashboards, labelled `grafana_dashboard: "public"` or `"owner"`; the rules; netpols; the Langfuse CNPG cluster; ingresses not created by charts
- `deploy/observability/values/kube-prometheus-stack.yaml`:
  - its Grafana = **owner**: host `ops.<domain>`; admin from the Secret `grafana-owner-admin`; sidecar loads both label values
  - data sources: Prometheus (uid `prometheus`), Loki, Tempo (trace↔logs links), and Postgres per environment (read-only user, from the Secret `grafana-postgres-<env>`)
  - Prometheus retention `15d`, 20 Gi
  - `serviceMonitorSelectorNilUsesHelmValues: false`
  - Alertmanager with a `null` receiver
- `deploy/observability/values/grafana-public.yaml` (grafana chart):
  - `auth.anonymous.enabled: true`, role Viewer
  - `auth.disable_login_form: true`
  - `users.allow_sign_up: false`
  - only the Prometheus data source (uid `prometheus`)
  - sidecar `labelValue: "public"`
  - host `grafana.<domain>`
  - home dashboard = Yani
- `deploy/observability/values/loki.yaml`: single binary, filesystem, retention `168h`, 10 Gi
- `deploy/observability/values/tempo.yaml`: monolithic, retention `72h`, 10 Gi, OTLP receivers
- `deploy/observability/values/alloy.yaml` + `deploy/observability/alloy/config.alloy`:
  - pod logs from `handayani`, `handayani-staging`, `observability`, `langfuse` → Loki
  - an OTLP receiver (4317/4318) → an attributes processor that deletes the keys in `CONTENT_ATTRIBUTE_DENYLIST` (Task 4) → a transform that replaces any attribute value matching `\b(\+?62|0)8\d{7,12}\b` with `[redacted]` → Tempo
- `deploy/observability/values/langfuse.yaml`:
  - web + worker
  - external Postgres = CNPG `langfuse-postgres-rw`
  - bundled ClickHouse (50 Gi), Redis, MinIO (20 Gi); image overrides if the Bitnami defaults are unavailable
  - `AUTH_DISABLE_SIGNUP=true`
  - headless init (`LANGFUSE_INIT_*`) of org `handayani` and project `prod` with keys from the Secret `langfuse-init`
  - host `langfuse.<domain>`
- `deploy/observability/langfuse-postgres.yaml` (CNPG Cluster, 1 instance, 10 Gi)
- `deploy/observability/networkpolicies.yaml`:
  - observability: default deny ingress; Prometheus ← both Grafanas; Loki/Tempo ← owner Grafana + Alloy; Alloy OTLP ← `handayani`, `handayani-staging`; Grafanas ← ingress-nginx
  - langfuse: default deny; web ← ingress-nginx, `handayani`, `handayani-staging`; ClickHouse/Redis/MinIO/Postgres ← Langfuse pods (+ `cnpg-system` → 8000)

**Files (modify, app side):**
- `deploy/k8s/base/core.yaml`, `deploy/k8s/base/ai.yaml`: container port `metrics` 9091; env `METRICS_PORT=9091`, `OTEL_EXPORTER_OTLP_ENDPOINT=http://alloy.observability:4318`, `OTEL_SERVICE_NAME`, `DEPLOY_ENV` (from the ConfigMap)
  - ai only: `LANGFUSE_HOST=http://langfuse-web.langfuse:3000` and the keys from the Secret `handayani-langfuse` (optional)
  - core only: `CHAT_ID_SALT` from `handayani-secrets` (optional)
- `deploy/k8s/base/config.yaml`: `DEPLOY_ENV: prod`; the staging overlay patches it to `staging`; `AI_PRICES_USD_PER_MTOK: '{"openai/gpt-4o-mini":[0.15,0.60]}'`
- Create `deploy/k8s/base/monitoring.yaml`: ServiceMonitors for core and ai (port `metrics`) and a PodMonitor for CNPG (or `spec.monitoring.enablePodMonitor: true` in `postgres.yaml`)
- `deploy/k8s/base/networkpolicies.yaml`: add `observability` namespace → core/ai `:9091` and → postgres `:9187`
- Platform metrics outside these charts: the README tells the operator to enable ingress-nginx's metrics and ServiceMonitor (`controller.metrics.enabled=true`, `controller.metrics.serviceMonitor.enabled=true`, label selector matching kube-prometheus-stack). The CNPG operator's own metrics need its `monitoring.podMonitorEnabled=true`.
- `.github/workflows/images.yml`: render `deploy/observability` (kustomize + `helm template` for each values file, with `azure/setup-helm`) through kubeconform; run the promtool rule tests

- [ ] **Step 1: Write** the files above, with chart versions pinned in `install.sh` and listed in the README.
- [ ] **Step 2: Verify rendering**, expecting `Invalid: 0, Errors: 0` everywhere:
  - `kubectl kustomize deploy/observability | kubeconform -strict ...`
  - `docker run --rm -v "$PWD:/w" -w /w alpine/helm:3.16.3 template <release> <chart> --version <pinned> -f deploy/observability/values/<x>.yaml | kubeconform -strict -ignore-missing-schemas ...` for each chart
  - `kubectl kustomize deploy/k8s/overlays/{staging,prod} | kubeconform ...`
- [ ] **Step 3: Write the README:**
  - prerequisites (the `deploy/k8s` ones, plus the secrets `grafana-owner-admin`, `grafana-postgres-<env>` with the read-only SQL user creation statement, `langfuse-init`, `handayani-langfuse`, `CHAT_ID_SALT`)
  - install order
  - creating the staging Langfuse project by hand
  - **"Customer conversations are kept indefinitely"** and how to delete traces (Langfuse UI/API) or a whole project
  - the alert contact-point setup
- [ ] **Step 4: Commit** `feat(deploy): observability stack: public/owner Grafana, Prometheus, Loki, Tempo, Alloy, Langfuse`.

---

### Task 10: Compose profile `observability`

**Files:**
- Modify: `compose.yml`
- Create: `deploy/observability/compose/prometheus.yml`, `deploy/observability/compose/grafana-public/` and `grafana-owner/` provisioning (data sources + dashboard providers pointing at `deploy/observability/dashboards/{public,owner}`), `deploy/observability/compose/config.alloy` (Docker log discovery instead of pods; same OTLP pipeline), `deploy/observability/compose/loki.yaml`, `deploy/observability/compose/tempo.yaml`

**Interfaces:**
- Services under `profiles: [observability]`:
  - `prometheus` (scrapes `core:9091` and `ai:9091` with the static label `namespace="local"`), `loki`, `tempo`, `alloy` (Docker socket mounted read-only)
  - `grafana-public` on `:3001`
  - `grafana-owner` on `:3002`, admin password from `GRAFANA_ADMIN_PASSWORD`, default `admin`
  - `langfuse-web` on `:3003` and `langfuse-worker`
  - `langfuse-clickhouse`, `langfuse-redis`, `langfuse-minio`, `langfuse-db` (postgres 16)
  - image tags pinned, same versions as the charts
- `core` and `ai` gain `METRICS_PORT=9091`, `DEPLOY_ENV=local`, and `OTEL_EXPORTER_OTLP_ENDPOINT=${OTEL_EXPORTER_OTLP_ENDPOINT:-}`. The profile's README line says to set it to `http://alloy:4318`. `ai` gains the `LANGFUSE_*` variables, empty by default. `core` gains `CHAT_ID_SALT` (default `local-dev-salt`).
- The default `docker compose up` is unchanged: no observability containers start without `--profile observability`.

- [ ] **Step 1: Write** the files; run `docker compose config >/dev/null` and `docker compose --profile observability config >/dev/null`.
- [ ] **Step 2: Commit** `feat(compose): observability profile mirroring the cluster stack`.

---

### Task 11: End-to-end verification (local)

**Files:**
- Create `scripts/send-test-webhook.sh <phone> <text>`. It posts a WAHA `message` event to `http://localhost:8080/api/webhooks/whatsapp`, signed with `WAHA_HMAC_KEY` (default `waha-hmac-secret`) the way `core/handlers/whatsapp_webhook.go` verifies it, using `openssl dgst -sha512 -hmac`. Use the header name and algorithm that handler checks.

- [ ] **Step 1:** `OTEL_EXPORTER_OTLP_ENDPOINT=http://alloy:4318 docker compose --profile observability up --build -d`. Create the Langfuse project and keys in `http://localhost:3003`, put them in `.env`, then `docker compose up -d ai`.
- [ ] **Step 2: Exercise the app.**
  - Log in at `:4200`.
  - Run a session analysis (expected outcome `stub`, `no_key`, when no AI key is set).
  - Post a WAHA-shaped webhook to core, signed with the compose HMAC key (helper: `scripts/send-test-webhook.sh`), with body `"halo, NOMOR 6281234567890"`.
- [ ] **Step 3: Check, recording each result:**
  - `curl -s localhost:9090/api/v1/targets`: `core` and `ai` up.
  - `curl -s 'localhost:3001/api/datasources'` (anonymous) lists only Prometheus. `curl -s 'localhost:3001/api/ds/query' ...` against `loki` fails.
  - `curl -s localhost:9090/api/v1/label/__name__/values` contains every metric name from Tasks 2/5/6.
  - Every label value in `curl -s 'localhost:9090/api/v1/query?query={__name__=~"ai_.*|handayani_.*|http_.*"}'` is free of `6281234567890` and `halo`.
  - Tempo (via the owner Grafana's Explore, or `curl localhost:3200/api/search`) shows one trace spanning core → ai for the webhook, and a search for `6281234567890` finds nothing.
  - Langfuse shows a `yani.chat` trace with the message text, `session_id` = the conversation hash, and `otel_trace_id` matching Tempo's.
  - The Loki query `{service="core"} |= "chatbot"` returns lines with `trace_id=`.
  - The public Grafana at `:3001` opens the Yani dashboard without login, showing a fallback with reason `no_key`. The `namespace` selector works.
  - Stop `tempo` and `langfuse-web`, send another webhook: the reply is still enqueued within 30 s.
- [ ] **Step 4:** Run the full test suites (`go test ./...`, `python -m pytest backend/tests -q -p no:faulthandler`). Fix anything found, with a test, in the owning task's files. Commit `test: end-to-end observability verification fixes` if anything changed.

---

### Task 12: Docs

**Files:** `CLAUDE.md`, `README.md`, `DOCKER.md`, `deploy/k8s/README.md` (link to `deploy/observability/README.md`)

- [ ] **Step 1:** Document in CLAUDE.md:
  - the metric naming and no-PII rule
  - where to add a metric (`core/observability`, `backend/app/ai_metrics.py`)
  - that a new background loop or a new AI feature must go through `ai_trace` + `record_outcome`
  - the env vars
  - the compose profile
- [ ] **Step 2:** README: an architecture paragraph, links to the live public Grafana (`grafana.<domain>`), and screenshots placeholders for the portfolio.
- [ ] **Step 3: Commit** `docs: observability`.
