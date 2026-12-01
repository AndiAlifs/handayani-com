# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Knowledge Base web app for YPA Handayani (a driving/skills course provider). A public Angular landing page plus an authenticated dashboard, backed by two services over a shared Postgres database. The work is organized around PRD Epics 2–5 (see `docs/archived/prd.md`, `docs/archived/wbs.md`); endpoints and components reference these epics in comments.

The repo is split into three apps:

- `frontend/` — Angular 18 standalone-component SPA
- `core/` — Go (Gin + GORM) "NYAMPE" service (module `handayani-core`). The **public API gateway** on port 8080: serves auth, attendance, and CRUD for courses/mechanisms/CRM/sessions, and reverse-proxies the AI endpoints to the FastAPI service.
- `backend/` — Python 3.10+ / FastAPI **internal AI service** on port 8081: LLM session analysis (any OpenAI-compatible API) + RAG knowledge-sync. Reached only through the Go gateway's reverse proxy.

## Commands

### Frontend (`cd frontend`)
- `npm install` — install deps
- `npm start` / `ng serve` — dev server at http://localhost:4200
- `npm run build` / `ng build` — production build to `frontend/dist/`
- `npm test` / `ng test` — Karma + Jasmine unit tests (Chrome launcher)
- Single spec: `ng test --include='**/api.service.spec.ts'` (specs are `*.spec.ts` next to source)

### Go gateway (`cd core`) — the front door
- Config: `cp .env.example .env` (DB_*, `JWT_SECRET`, `PORT=8080`, `AI_SERVICE_URL=http://localhost:8081`)
- Database: `docker compose up db` (Postgres 16, `handayani`/`password`/`handayani` on :5432; the `.env.example` defaults point at it).
- Run: `go run .` — **port 8080 is required**, the Angular `environment.ts` points there. On boot it migrates and seeds (below) unless `RUN_MIGRATIONS=false`; `go run . migrate` does only that and exits (the Kubernetes init container). SIGTERM drains requests for up to 20 s. `/api/health` = liveness, `/api/ready` = database ping.
- Build/vet/test: `go build ./...` · `go vet ./...` · `go test ./...`. Coverage: `go test ./... -coverprofile=c.out && go tool cover -func=c.out`. **Handler tests use `newTestDB(t)`** (`handlers/testdb_test.go`): in-memory sqlite with every model migrated, the content tables included. It sets `database.DB` for the test; drive handlers with `callHandler(t, h, method, route, path, body, asUser{ID, Role})`. Postgres-only SQL can't run there: the instructor lock skips its `FOR UPDATE` off Postgres, `to_char` is registered as a sqlite function by the tests that read it (`stuRegisterToChar`), and sqlite has no `ILIKE` — case-insensitive search is written `LOWER(col) LIKE LOWER(?)`. Anything needing a real database is an opt-in test gated on `HANDAYANI_TEST_PG_DSN` (`handlers/lessonclash_pg_test.go`, `database/migrations_test.go`). Keep decision logic in pure functions (see `handlers/sessionrules.go`) so it is testable without a request. Note `gofmt -l` flags almost every file — the working tree is CRLF via git autocrlf, so it is not a usable signal; rely on build/vet.

### FastAPI AI service (`cd backend`) — internal, behind the gateway
- DB: the shared Postgres; the Go gateway creates every table, so start it once before this service serves traffic.
- `python -m venv .venv`, activate, `pip install -r requirements.txt`, `copy .env.example .env`
- Run: `uvicorn app.main:app --reload --port 8081`. Docs: http://localhost:8081/docs. Health: `GET /api/health`
- Both services must share the same `JWT_SECRET`.
- Tests: `python -m pytest backend/tests -q` (hermetic: fake DB cursor, `httpx.MockTransport` for the gateway, a fake OpenAI-compatible provider (`install_fake_llm`)). Coverage without extra packages: `python backend/tests/measure_coverage.py` (stdlib tracer, per-file table with missing lines). The app needs Python 3.10+; on an older interpreter `tests/_py39_compat.py` imports it with postponed annotations, and `tests/_pyjwt_fallback.py` stands in only when the installed `jwt` module is not real PyJWT. Add `-p no:faulthandler` if a broken bcrypt DLL prints a Windows fatal-exception dump.

## Architecture

### Frontend ↔ backend contract
- `ApiService` (`frontend/src/app/core/services/api.service.ts`) is the single HTTP boundary. Base URL comes from `environment.ts` (`apiBaseUrl: http://localhost:8080`) — the Go gateway. Auth/attendance use `/api/auth/*` and `/api/attendance/*` prefixes that the gateway rewrites to its native `/api/*` routes.
- **Graceful degradation applies to content reads only:** reads fall back via `catchError` to bundled mock data in `core/services/mock-data.ts`, so the landing page renders with the backend down — keep this for new public/content reads. **Dashboard writes do NOT echo** (courses, categories, mechanisms, instructors, CRM, sessions, uploads): an echoed payload made a failed save look successful and then vanish on reload, so writes return the raw `HttpClient` observable and each screen shows `e.error.error`. Admin screens whose rows are edit/delete targets read without a fallback too (`getInstructorSchedules`, `getCourseCategoriesForAdmin`) — the mock ids would otherwise point those writes at real records.
- **JSON is camelCase everywhere.** The Go gateway's content structs (`core/models/knowledge.go`) and the FastAPI Pydantic models (`backend/app/models.py`) use camelCase field names (e.g. `programType`) so the wire format matches the Angular TypeScript models in `frontend/src/app/core/models/`. When adding a field, change the Go struct (json + gorm tags), its handler, and the Angular model.

### Frontend structure
- Bootstrapped via `app.config.ts` (no NgModules — standalone components, `provideRouter`, `provideHttpClient`, ngx-translate).
- Routes (`app.routes.ts`): `/` landing page (eager), everything else lazy-loaded. `/dashboard/*` is guarded by `authGuard` and uses `DashboardLayoutComponent` as a shell with child routes (overview, kursus, instruktur, mekanisme, crm, sesi). Dashboard route paths are in Indonesian.
- **Auth is real JWT** (`core/services/auth.service.ts` + `core/interceptors/auth.interceptor.ts`): the SPA POSTs to `/api/auth/login`, the Go gateway issues an HS256 token, stored in `localStorage` and attached as `Authorization: Bearer` on every request; a 401 clears it and redirects to `/login`. Roles: `employee` | `manager` | `instructor` (`manager` is the admin-equivalent).
- i18n via `@ngx-translate` v17. Default language `id` (Indonesian); also `en`. Translation files: `frontend/public/i18n/{id,en}.json`, keys in `SCREAMING_SNAKE_CASE`. Much UI text and domain vocabulary is Indonesian.
- `index.html` must keep `<base href="/">`. Angular emits relative asset paths, so without it a hard load of any nested route (`/s/<token>`, `/dashboard/kursus`) resolves them against that path and 404s, and the app never boots.
- **Public student page** (`/s/:token`, `app/public/student-page/`): unauthenticated, outside `authGuard` and the dashboard shell. Carries the student's QR, remaining quota, next lesson and session history, gated by the last 4 digits of their WhatsApp number, with a `localStorage` cache for offline. Uses `PublicStudentService`, **not `ApiService`** — the mock-data fallback must never show a student fabricated quota numbers. `authInterceptor` skips `/api/public/*` entirely (a staff JWT must not reach it, and its 401 must not redirect a student to the staff login).
- **Landing sign-up form** (`landing-page/signup-form/`): name + WhatsApp + course → `POST /api/public/leads` (`core/handlers/publicleads.go`) → a CRM lead with `source='website'`, plus Yani's `lead_welcome` WhatsApp greeting when a manager has enabled it in Notifikasi. One open lead per number (a repeat sign-up appends a note and does not greet again). The name/number rules exist twice — `lead-signup.ts` and `validateLeadInput` — keep them identical; their test cases mirror each other. `LandingCatalogService` (provided by `LandingPageComponent`) holds the one copy of the catalogue the pricing tabs and the form's course picker share, and carries a pricing card's "Daftar Sekarang" choice to the form.
- **Instructor session screen** (`/dashboard/sesi-murid`): scan a student's QR to open a quota session. Distinct from `/dashboard/sesi`, which is the CRM/AI `sessions` screen — two unrelated concepts share the word "session", including in the routes (`/api/sessions` vs `/api/instructor/session/*`).

### Go gateway structure (`core/`)
- `main.go` — Gin engine, CORS, route groups. Public auth + `/api/health` + courses/mechanisms **reads** (GET); `AuthMiddleware`-gated attendance, CRM (manager-only), sessions (GET any-auth, writes manager-only), and courses/mechanisms **writes** (manager-only). Reverse-proxies `/api/sessions/{id}/analyze` and `/api/rag/knowledge-sync[.json]` to `AI_SERVICE_URL`, and aliases `/api/auth/*` + `/api/attendance/*` to native `/api/*` via `r.HandleContext`.
- **Schema** (`database/migrations.go`, `database.Migrate`): under one Postgres advisory lock, (1) `CREATE EXTENSION citext`, (2) AutoMigrate of every Go model, (3) the versioned SQL in `database/migrations/NNNN_name.sql`, each applied once and recorded in `schema_migrations`. A failure stops startup. **New Go column → just the struct (AutoMigrate adds it). Anything AutoMigrate can't express (partial/expression indexes, triggers, data fixes, the content tables' DDL) → a new numbered SQL file; never edit a shipped one.** Models must stay dialect-neutral: no DB enums — use `type:varchar(n);check:chk_table_col,col IN (...)`. `users.username` is `citext` (case-insensitive, as MySQL's collation was). The session runs in `Asia/Makassar` (`database.TimeZone`, added to any DSN without one); `uniq_attendance_per_day` hard-codes the same zone.
- **Seeding** (`main.setupDatabase` → `database.Setup`, i.e. under the same migration lock): `seed.RunAll(demo)` then `database.BackfillStudentTokens`. Always: the catalogue (`seed/content_catalog.sql`, only while empty), settings, categories, and one super admin `admin` — with `SEED_DEMO` off its password **must** come from `SEED_ADMIN_PASSWORD` or startup fails. `SEED_DEMO=true` (compose, staging) adds the demo dataset: more managers, instructors/students/lessons, offices, employees/attendance, and `seed/content_demo.sql` (CRM, sessions).
- **Background workers** (WhatsApp queue drainer, notification dispatcher) start via `database.StartWorkers`: only the process holding a Postgres advisory lock (`workerLockKey`) runs them, so extra pods or a rolling update never double-send. Losing that lock's connection exits the process. Never start a new background loop outside `StartWorkers` if it must run once.
- **Deployment**: `deploy/k8s/` (Kustomize base + staging/prod overlays, CNPG Postgres, see its README). Images run as non-root (core/ai uid 10001, web = `nginx-unprivileged` on :8080). The SPA production build uses `environment.prod.ts` (`apiBaseUrl: ''`, same origin); `web`'s nginx forwards `/api` to `API_UPSTREAM` (compose), the Ingress routes `/api` to `core` (k8s).
- `models/knowledge.go` — GORM structs for the content tables (Course, Mechanism, StudentCrm, Session) with camelCase `json` + explicit `gorm:"column:..."` tags. **Deliberately NOT added to AutoMigrate** — `database/migrations/0001_baseline.sql` owns those tables' DDL (the AI service reads them by column name).
- `handlers/{courses,mechanisms,crm,sessions}.go` — bare-body CRUD (no `gin.H{"data":...}` envelope, unlike the attendance handlers). **The four `sessions.ai_*` columns are owned by the Python `/analyze` endpoint; Go never writes them** — create leaves them NULL, update uses a column-scoped map. On read they surface as a nested `aiAnalysis` object.
- `handlers/aiproxy.go` — `httputil.ReverseProxy` to the AI service; returns 502 when it's down.

### FastAPI AI service structure (`backend/`)
- `app/main.py` — FastAPI app (no CORS — internal, reached only via the gateway), registers the `rag` + `sessions` routers + `/api/health`.
- `app/database.py` — **raw psycopg 3** (`dict_row`, session TimeZone `Asia/Makassar`), not an ORM. `get_db` yields a connection that commits on success / rolls back on exception. Postgres-specific: a failed statement aborts the transaction, so code that catches a DB error and carries on must `rollback()` first (see `ai_config.load`); camelCase column aliases must be double-quoted (`AS "studentId"`) or Postgres lowercases them. Reads courses/mechanisms and reads/writes `sessions.ai_*` on the shared DB.
- `app/llm.py` — the only model call: `POST {base_url}/chat/completions` (httpx, 25 s timeout, JSON mode with one retry without it). Base URL, key and model come from the Asisten AI settings, else `AI_BASE_URL` / `AI_API_KEY` / `AI_MODEL`; a stored key is only used with the base URL it was saved for.
- `app/routers/sessions.py` — only `POST /api/sessions/{id}/analyze` (LLM analysis via `app/ai.py`, with a deterministic offline stub).
- **RAG sync** (`app/routers/rag.py`, `GET /api/rag/knowledge-sync[.json]`): returns `text/markdown` (or JSON chunks) — a single flattened KB document the chat bot polls on an interval (no webhooks, PRD §4.2). Fetches the instructor list from the Go gateway (`GO_BACKEND_URL`) with a manager service account.

### Observability (`core/observability/`, `backend/app/{ai_metrics,ai_trace,telemetry}.py`, `deploy/observability/`)
- **Strict no-PII boundary:** Never put customer message text, prompts, replies, phone numbers, chat IDs, names, or student tokens into any Prometheus label or any OpenTelemetry span attribute/event. Label HTTP metrics with route templates (`/s/:token`, `/api/sessions/{session_id}/analyze`), never raw paths. SQL spans run without bound variables and rootless GORM background-worker spans are dropped.
- **Where to add instrumentation:**
  - Go gateway metrics & tracing live in `core/observability/` (`metrics.go`, `domain.go`, `tracing.go`), served on dedicated `METRICS_PORT` (`:9091`, never on `:8080` or through an Ingress). Gin middlewares (`GinMiddleware`, `OtelGinMiddleware`, `GinAccessLogger`) guard against re-entry via `c.Request.Context()` because `/api/auth/*` and `/api/attendance/*` call `r.HandleContext(c)`.
  - Python AI metrics live in `backend/app/ai_metrics.py`, isolated Langfuse tracing in `backend/app/ai_trace.py` (dedicated `TracerProvider()`, never touching the global OTel `contextvars`), and OTel/HTTP metrics/`:9091` server (started in FastAPI `lifespan`) in `backend/app/telemetry.py`.
  - **Every new AI feature must go through `ai_trace` + `record_outcome` (and `record_llm`)** so fallbacks and spend never go silent; every new single-runner background loop must still start inside `database.StartWorkers`.
- **Environment variables:** `METRICS_PORT` (default `9091`, `0` disables in tests), `OTEL_EXPORTER_OTLP_ENDPOINT` (unset disables tracing), `OTEL_SERVICE_NAME` (`core`/`ai`), `DEPLOY_ENV` (`prod`/`staging`/`local`), `CHAT_ID_SALT` (Go only; salted HMAC-SHA256 `conversationId`), `AI_PRICES_USD_PER_MTOK` & `LANGFUSE_{HOST,PUBLIC_KEY,SECRET_KEY}` (Python only).
- **Local stack:** `OTEL_EXPORTER_OTLP_ENDPOINT=http://alloy:4318 docker compose --profile observability up --build` mirrors the Kubernetes stack in `deploy/observability/` (public Grafana `:3001`, owner Grafana `:3002`, Langfuse `:3003`, Prometheus `127.0.0.1:9090`, Tempo `127.0.0.1:3200`). Default `docker compose up` is unchanged.
