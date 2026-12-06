# Code review — whole codebase, forty-third pass (2026-12-07)

**Scope:** the whole repository at `461c708`. This pass covered `core/observability/`, which no earlier pass had reviewed:
- Prometheus metrics: `metrics.go` and `domain.go`;
- OpenTelemetry tracing and the access logger: `tracing.go`.

The code was checked against CLAUDE.md's no-PII rule.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Tracing | Every server span for the student page records the raw request path, student token included | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `tracing.go`, the new test fails: `http.target` was `/api/public/students/<token>/qr.png`.

---

## 1. Traces carry the student's token

- **File:** [core/observability/tracing.go](../core/observability/tracing.go) (`dropRootlessGORMProcessor.OnStart`)
- **Rule:** CLAUDE.md says never to put "student tokens into any Prometheus label or any OpenTelemetry span attribute/event".
- **Problem:**
  - otelgin records the request path on every server span:
    - as `http.target` under semconv 1.20, the default;
    - as `url.path` under the stable semconv.
  - For `/api/public/students/:token/...`, that path holds the token, which is the student's link.
  - Pass 18 hid the token in the access log, but the span still carried it. The span name and `http.route` were already the template.
- **Failure scenario:**
  1. Anyone who can read traces in Tempo or Grafana searches for `/api/public/students/`.
  2. They get every active student's link.
  3. The page asks only for the last four digits of the student's WhatsApp number, which is the same exposure pass 18 closed in the logs.
- **Fix:**
  - The tracer provider's span processor rewrites `http.target`, `url.path`, `url.full` and `http.url` with the same redaction the access log uses. It does this in `OnStart`, where every span's starting attributes are already set.
  - The request itself is untouched, so the handlers still read the real token.
- **Test:** `TestPass43ServerSpanHidesTheStudentToken`

---

## Reviewed with no finding

- **HTTP metrics:**
  - they are labelled with the route template, never the raw path;
  - the method is folded to `OTHER` outside the standard verbs (pass 18);
  - re-entry through the `/api/auth/*` and `/api/attendance/*` aliases is recorded once, under the final route.
- **The metrics server** listens on its own port, separate from `:8080`, and shuts down with the process.
- **Domain counters** are primed at zero, so the first event after a restart shows in `increase()`. The queue-depth and send-paused gauges are registered once, and their callbacks can be swapped safely.
- **Rootless GORM spans** are dropped. SQL spans run without bound variables.

## Noted, not changed

- Server spans carry the client IP and user agent, which are otelgin's defaults. Neither is in CLAUDE.md's list, but both identify a visitor.
