# Code review — whole codebase, eighteenth pass (2026-12-07)

**Scope:** the whole repository at `6f8f417`. This pass covered:
- the AI assistant settings (`core/handlers/aiconfig.go`);
- the study schedule, attendance report and employee screens;
- the lead sign-up rules, comparing the two copies that must stay identical;
- the HTTP observability code in both services;
- the web image's nginx config.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Web (nginx) | The student page's QR image is a 404 when the SPA is served through the web image | ✅ Fixed |
| 2 | pre-existing | Access logs | Student page tokens are written to the access log, which is shipped to Loki | ✅ Fixed |
| 3 | pre-existing | Metrics | The HTTP `method` label takes any token a client sends, so made-up methods mint unbounded series | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- `backend/`: pytest passes 221 tests.
- Run against the old code, with stubs for the two new Go helpers, both new Go tests and the new Python test fail.
- **Not verified live:**
  - The nginx change was not run, because the `nginx-unprivileged` image is not on this machine and pulling it needs approval. The fix relies on nginx's documented location order: an exact `=` match first, then the longest prefix (which stops the search if it has `^~`), then regex locations, then the longest prefix.
  - Worth one check after the next `docker compose up --build web`: open a student page and confirm the QR shows.

---

## 1. The QR image never reaches the gateway through nginx

- **File:** [frontend/nginx/default.conf.template](../frontend/nginx/default.conf.template)
- **Problem:**
  - `location /api/` was a plain prefix.
  - The long-cache rule `location ~* \.(?:js|css|png|…)$` is a regex, and nginx prefers a matching regex over a plain prefix.
  - So `GET /api/public/students/<token>/qr.png`, which the student page loads into its `<img>`, was handled as a static file. `try_files … =404` then answered it without ever proxying it.
- **Failure scenario:** in compose, or whenever the web pod serves `/api` itself, every student page shows a broken QR where the instructor is meant to scan it. The Kubernetes Ingress sends `/api` straight to the gateway, so production on the Ingress is not affected.
- **Fix:** `location ^~ /api/`, so no regex is consulted for `/api`.

## 2. Student page tokens in the logs

- **Files:**
  - [core/observability/tracing.go](../core/observability/tracing.go) (`GinAccessLogger`, new `redactLogPath`)
  - [frontend/nginx/default.conf.template](../frontend/nginx/default.conf.template) (new `location /s/`)
- **Problem:**
  - The gateway's access log printed the raw path, so `/api/public/students/<token>/…` landed in every line.
  - The web container's nginx logged `/s/<token>` the same way.
  - Alloy ships both containers' logs to Loki.
- **Failure scenario:** anyone with log access can collect every student's link. The link is the first half of the student's credential; the second half is only the last four digits of a phone number.
- **Fix:**
  - The gateway logs `/api/public/students/:token/…`.
  - nginx does not log `/s/` page loads.
- **Test:** `TestPass18AccessLogHidesTheStudentToken`

## 3. Unbounded `method` label

- **Files:**
  - [core/observability/metrics.go](../core/observability/metrics.go) (`GinMiddleware`, new `metricMethod`)
  - [backend/app/telemetry.py](../backend/app/telemetry.py) (`_metric_method`)
- **Problem:** the label was the raw request method. An unmatched route still records a sample, so `FOO1`, `FOO2` and so on each created a series. That costs memory in the gateway and in Prometheus, and it can be done with anonymous requests.
- **Fix:** any method other than the nine standard ones is labelled `OTHER`.
- **Tests:**
  - `TestPass18MethodLabelIsBounded`
  - `test_http_metrics_bound_the_method_label`

---

## Reviewed with no finding

- AI settings:
  - A stored key is used only with the address it was saved for.
  - Changing the address without a new key is refused.
  - The assistant cannot be switched on without a key.
- The two copies of the lead sign-up rules (`lead-signup.ts` and `validateLeadInput`) agree: the name pattern, the 60-character limit, phone normalisation and the `628…` pattern.
- The study schedule, attendance report and employee screens:
  - stale answers are dropped;
  - CSV cells are protected against formula injection;
  - dates are compared as local day keys;
  - update payloads send only the fields that changed.
- Noted, not changed: `GET /api/admin/records` returns every attendance row ever recorded, and the report filters in the browser. It is correct today, but it will slow down as the table grows.
