# Observability for the AI agent and the platform — design

**Date:** 2026-11-30 · **Size:** project (all three apps, compose, `deploy/k8s`, a new
`deploy/observability`)

## Intent

The project is the owner's portfolio piece *and* a real business with real
customers. The owner wants a **live Grafana, hosted in the Kubernetes cluster**,
that anyone visiting the portfolio can open, showing the whole system working:
the AI agent (Yani, the WhatsApp assistant, and the CRM session analysis) and
the platform under it. Behind a login only the owner has, the same stack
should let them see what the AI actually said, and debug requests end to end.

Chosen approach (owner's pick, "C"): **Prometheus + Grafana** for metrics,
**Langfuse** (self-hosted) for AI traces with full prompt and reply text, and
**Tempo + Loki** for request traces and logs across the services.

## The rule everything follows

**Public visitors see numbers, never content.** Customer WhatsApp messages,
phone numbers, names, and instructors' notes about students appear only in
places that need the owner's login. Concretely:

| Where | Holds | Who can see it |
|---|---|---|
| Prometheus | counters, gauges, histograms with **no personal data in any label** (business volume is allowed, see below) | public, via the Public Grafana org |
| Loki (logs) | service logs, which contain phone numbers today | owner only |
| Tempo (traces) | request spans **without** message text (attributes are policed) | owner only |
| Langfuse | full prompts, replies, citations per AI call | owner only (Langfuse's own login) |
| Grafana Postgres data source (read-only) | business records (who the leads and students are, CRM detail) | owner only |

Anonymous Grafana viewers can run any PromQL against the data sources of their
org through the API, not just the panels shown, so **everything in Prometheus
is effectively public**. That is why no personal data goes into Prometheus.

**Business volume is public by the owner's choice** (2026-12-01): per-type
WhatsApp counts (`lead_welcome` per new website lead, `welcome` and
`student_link` per new student, `session_started`/`session_done` per lesson)
and AI analysis counts may be shown and queried publicly. Counts only. Who
the leads and students are stays owner-only.

## Scope

- **Both environments are monitored and both are public** (owner's choice):
  prod (`handayani`) and staging (`handayani-staging`). Every public dashboard
  has an **environment** selector (the namespace), defaulting to prod. Staging
  runs demo data and often falls back for lack of an AI key, which the
  selector makes clear.
- The app-side pieces (ServiceMonitors, metrics port, OTLP/Langfuse env,
  NetworkPolicy additions) therefore go in `deploy/k8s/base`, so both overlays
  get them.
- Langfuse has **one project per environment** (prod, staging); the services
  get their environment's keys.
- The owner org's read-only Postgres data source exists once per environment.
- My call (unconfirmed): the cluster runs only Handayani, so cluster-wide
  metrics (nodes, kube-state for all namespaces) are fine to show publicly. If
  the cluster is ever shared, scope the public data source to the two
  namespaces first.

## Goals

- A visitor opens `grafana.<domain>` and lands on a live **"Yani — AI agent"**
  dashboard without logging in.
- The owner logs into Grafana and Langfuse and can follow one customer message
  from the WAHA webhook, through the gateway, into the AI service and the model
  call, and see the exact prompt and reply.
- **Fallbacks become visible.** Today both AI features swallow every error and
  quietly return the stub analysis or the "please contact the office" reply.
  Every fallback is counted with its reason.
- The same stack runs locally (compose profile) so the dashboards can be
  developed and shown offline.

## Non-goals

- Frontend real-user monitoring (Grafana Faro).
- Quality scoring of AI answers in Langfuse (prompt management, evaluations,
  user feedback). The traces make it possible later.
- Multi-cluster or long-term metric storage (Thanos, Mimir).
- Paging/on-call. Alerts exist (below) but their destination is a contact point
  the owner configures.

## Anti-goals (failure even if it "works")

- Any customer message, phone number or student name reachable without a login.
- Telemetry that can fail or slow a request. Exporters are asynchronous; when
  the collector, Tempo or Langfuse is down, the app behaves exactly as today.
- Sending customer data to a third-party SaaS. Everything is self-hosted in the
  cluster (Indonesian personal data protection law, UU PDP).

## Constraints

- **Go 1.24 toolchain** for `core/` (the Docker build image); new modules must
  not raise `go.mod`'s `go` line (see the pinning done for pgx).
- **Python AI calls go through one function.** The configurable-provider work
  (`docs/superpowers/specs/2026-11-29-ai-provider-design.md`, in progress) puts
  every model call in `backend/app/llm.py::complete_json(cfg, prompt)`, an httpx
  `POST {base_url}/chat/completions` to any OpenAI-compatible provider. This
  design instruments that function. **It builds on that work being merged.**
- The cluster layout from `deploy/k8s` (CNPG Postgres, ingress-nginx,
  cert-manager, NetworkPolicies, default-deny ingress) stays as is.
- Extra memory budget: about **5 GB** across the observability components
  (owner accepted this with option C).

## Approaches considered

- **A. Prometheus + Grafana + self-hosted Langfuse (login).** The recognisable
  LLM-observability UI, content private by default, ~3–4 GB.
- **B. Prometheus + Grafana + Tempo + Loki only (OpenTelemetry).** One tool and
  lighter (~1–1.5 GB), end-to-end request traces, but no LLM-specific UI, and
  keeping content away from anonymous viewers needs careful setup.
- **C. A + B — picked by the owner.** Langfuse for the AI view, Tempo/Loki for
  end-to-end traces and logs. The strongest showcase, ~5 GB.
- Rejected early: **Langfuse Cloud**. It sends customers' chats to a third party abroad.

## Design

### Topology

```
 visitors ──https──► grafana.<domain> (Public org: anonymous Viewer, Prometheus only)
 owner ────https──► grafana.<domain> (Owner org: login; Prometheus, Loki, Tempo, Postgres)
 owner ────https──► langfuse.<domain> (Langfuse login, sign-up disabled)

 core (Go) ──┐ OTLP (traces, no content)          ┌──► Tempo
 ai (Python)─┼──────────────────────► Alloy ──────┤
             │                         ▲ pod logs  └──► Loki
             │ /metrics :9091          │
             └──────► Prometheus ◄─────┘ (kube-prometheus-stack: node, kube-state,
                                          CNPG, ingress-nginx, Alloy itself)
 ai (Python) ── Langfuse SDK (own tracer, full content) ──► Langfuse (web, worker,
                                                            ClickHouse, Redis, MinIO,
                                                            its own CNPG Postgres)
```

### Namespaces and installation

- `observability`: kube-prometheus-stack (Prometheus Operator, Prometheus,
  Alertmanager, Grafana, node-exporter, kube-state-metrics), Loki
  (single-binary), Tempo (monolithic), Grafana Alloy (DaemonSet for pod logs +
  OTLP receiver).
- `langfuse`: Langfuse (web + worker), ClickHouse, Redis, MinIO, and **its own
  small CNPG cluster** for Langfuse's Postgres, kept apart from the business database.
- Installed with **Helm, pinned chart versions, values files in
  `deploy/observability/`**, plus an install script and a README in the same
  style as `deploy/k8s/README.md`. The app-side pieces (ServiceMonitors, the
  `/metrics` port, the NetworkPolicy additions, OTLP/Langfuse env) live in
  `deploy/k8s/base`. Order: install observability first, since the
  ServiceMonitor CRD comes from it.
- Ingress hostnames `grafana.<domain>` and `langfuse.<domain>`, cert-manager
  TLS, same ingress-nginx as the app.

### Grafana: two organisations

- **Public org.** Anonymous auth on, role Viewer, bound to this org.
  Its only data source is **Prometheus**. Dashboards: *Yani — AI agent*,
  *Platform*, *WhatsApp pipeline* (below). It is the landing page.
- **Owner org.** Login only (admin user from a Secret). Data sources:
  Prometheus, Loki, Tempo (with trace-to-logs and logs-to-trace links), and a
  **read-only Postgres** user on the business database for business
  dashboards. Same dashboards plus *Logs*, *Traces* and *Business*.
- Dashboards and data sources are provisioned as code (JSON in the repo,
  loaded by the Grafana sidecar). No hand-made dashboards.

### Metrics (all PII-free; served on a separate port 9091, not via the Ingress)

**AI service (`ai`, Python, `prometheus_client`):**

| Metric | Labels |
|---|---|
| `ai_requests_total` | `feature` (chat, analysis), `outcome` (ok, fallback, stub, error) |
| `ai_fallbacks_total` | `feature`, `reason` (no_key, empty_message, http_error, timeout, bad_json, empty_reply, json_mode_retry) |
| `ai_llm_duration_seconds` (histogram) | `feature`, `model`, `provider_host` |
| `ai_llm_tokens_total` | `feature`, `model`, `kind` (prompt, completion) |
| `ai_llm_cost_usd_total` | `feature`, `model` (from a configurable price table; 0 when unknown) |
| `ai_chat_citations_total` | `source_type` (kursus, mekanisme, instruktur, …: the prefix of each cited id) |
| `ai_kb_size_bytes` (gauge) | none (size of the knowledge document sent with each chat) |
| HTTP server metrics | `method`, `route` template, `status` |

`provider_host` is the host of the base URL (e.g. `openrouter.ai`). Never the
key, never the full URL.

**Gateway (`core`, Go, `client_golang`):** HTTP requests by `method`, **route
template** (`/s/:token`, never the raw path, which contains student tokens),
and `status`; latency histogram; WhatsApp queue depth, messages
sent/failed/blocked by `context`; notifications sent by `kind`; WAHA session
status as a gauge per state; chatbot replies by `outcome` (ai, fallback,
text_only_notice, keyword_ack); AI proxy upstream errors; DB pool stats; Go
runtime metrics.

**Platform (existing exporters):** CNPG PodMonitor (Postgres), ingress-nginx
metrics, node-exporter, kube-state-metrics.

### Traces (OpenTelemetry → Alloy → Tempo; owner only)

- **Go:** Gin middleware, `otelhttp` on the clients that call the AI service and
  WAHA, GORM tracing plugin. The WAHA webhook → chatbot → AI → send path is one
  trace.
- **Python:** FastAPI, httpx and psycopg instrumentation. `traceparent` from
  the gateway continues the same trace.
- **Content policy for spans:** no message bodies, prompt text, reply text,
  phone numbers, chat IDs or names in span attributes or events. SQL statements
  are recorded **without parameter values**. Alloy runs an attribute-redaction
  processor as a safety net (drops `http.request.body*`, `db.statement`
  parameters, any attribute matching an Indonesian phone-number pattern).

### AI traces (Langfuse; owner only)

- Instrument `llm.complete_json` and the two callers with the Langfuse Python
  SDK. One trace per AI request, named `yani.chat` or `session.analysis`,
  containing a generation with model, provider host, full prompt, raw reply,
  parsed result, token usage, latency, the outcome, and the fallback reason if any.
- **Chat traces carry a conversation id** so Langfuse groups a customer's
  messages into a session. The gateway passes it in the `/api/wa/chat` request
  as a salted hash of the WhatsApp chat ID, never the number itself.
  `ChatRequest` gains an optional `conversationId`.
- **Link to Tempo:** each Langfuse trace stores the OpenTelemetry trace id as
  metadata, so the owner can jump from an AI conversation to the full request
  trace.
- **Isolation:** the Langfuse SDK must use its **own** tracer provider, never
  the global OpenTelemetry one. Otherwise its content-bearing spans would also
  be exported to Tempo.
- Langfuse: sign-up disabled, one owner account, its own Ingress with TLS.

### Logs (Alloy → Loki; owner only)

Alloy tails every pod in the app namespace and the observability namespace.
No change to log content is required for privacy, since Loki is owner-only. The
two services gain a request/trace id in their log lines so logs link to traces.

### Alerts (Grafana alerting, owner org)

AI fallback rate above 20 % over 15 min; model call error rate; WAHA session
not `WORKING` for 10 min; WhatsApp queue backlog growing for 15 min; Postgres
unavailable; pod restart loops; gateway 5xx rate; any observability volume
(Prometheus, Loki, Tempo, ClickHouse, MinIO) above 75 % / 90 % full. Contact point: left to the
owner (configured in Grafana after install). The rules ship disabled-safe, so
they evaluate but notify nowhere until a contact point exists.

### Retention and size

Prometheus 15 days (20 Gi), Loki 7 days (10 Gi), Tempo 3 days (10 Gi),
Langfuse: **kept indefinitely** (owner's choice). Automatic retention is an
Enterprise-only feature for self-hosted Langfuse, and the owner chose not to
build a custom cleanup. So: ClickHouse 50 Gi and MinIO 20 Gi to start, on
expandable storage, with alerts at 75 % and 90 % volume usage. The README states
plainly that customer conversations are kept until deleted, and how to delete a
project's or a customer's traces by hand. Memory requests sized to fit the ~5 GB budget, with
limits set.

### Local (compose)

A compose **profile `observability`**: Prometheus, Grafana (both orgs
provisioned from the same files as the cluster), Loki, Tempo, Alloy and the
Langfuse stack. `docker compose --profile observability up`. The default
`docker compose up` is unchanged.

### Network policies

The default-deny in the app namespace gains: `observability` namespace →
`core:9091`, `ai:9091` (scrape); app pods → Alloy OTLP (egress is open
already). In the `langfuse` namespace: only ingress-nginx → Langfuse web, and
the `handayani` namespace → Langfuse web (SDK ingestion); ClickHouse, Redis,
MinIO and its Postgres reachable only from Langfuse's own pods. Loki and Tempo
are reachable only from Grafana and Alloy.

## Sequencing

This builds on the configurable-provider work. Its Python half
(`backend/app/llm.py`, `wa_ai.py`/`ai.py` moving off the Gemini SDK) is not
merged yet, so implementation starts after that lands. The plan's first
check confirms `complete_json` exists and both features use it. The
`GEMINI_*` → `AI_*` rename in compose and `deploy/k8s` (handed to the
Kubernetes work) also lands first.

## Decisions I made (owner can override)

- Two Grafana orgs (public/owner) rather than Grafana's "public dashboards"
  feature: public dashboards hide the query API, but they are per-dashboard and
  easy to get wrong. A separate org whose only data source is Prometheus can't leak logs.
- Business *records* (names, contacts, CRM detail) stay owner-only, read
  straight from Postgres. Business *volume* counts are public (owner's choice).
- Metrics on a separate port 9091, so `/metrics` is never reachable through the Ingress.
- Grafana Alloy as the single collector (logs + OTLP), not the OpenTelemetry
  Collector plus Promtail.
- A separate CNPG cluster for Langfuse.
- Chat conversation id = salted hash of the chat id (salt in a Secret).
- Full content kept in Langfuse for the owner (not masked). It is the
  owner's own business data and the reason Langfuse exists.

## Left to the builder

- How to delete traces by hand in Langfuse (README section).
- Exact chart versions (pin; record them in the README) and whether the
  Langfuse chart's bundled ClickHouse/Redis/MinIO images are usable as is
  (Bitnami image availability changed in 2025) or need overrides.
- Exact OpenTelemetry Go/Python module versions within the Go 1.24 constraint.
- Dashboard layout and panel choice, within the metric set above.
- The price table format for `ai_llm_cost_usd_total` and where it lives
  (ConfigMap or code default), and whether to use a provider-reported cost when
  present (OpenRouter can return one).
- Histogram buckets, scrape intervals, and resource requests within the budget.
- Test structure: unit tests for the metric/outcome bookkeeping and the hashing;
  a test that no span carries content attributes; kubeconform for all manifests.
