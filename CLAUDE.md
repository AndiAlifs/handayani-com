# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Knowledge Base web app for YPA Handayani (a driving/skills course provider). A public Angular landing page plus an authenticated dashboard, backed by two services over a shared MySQL database. The work is organized around PRD Epics 2–5 (see `docs/archived/prd.md`, `docs/archived/wbs.md`); endpoints and components reference these epics in comments.

The repo is split into three apps:

- `frontend/` — Angular 18 standalone-component SPA
- `core/` — Go (Gin + GORM) "NYAMPE" service (module `handayani-core`). The **public API gateway** on port 8080: serves auth, attendance, and CRUD for courses/mechanisms/CRM/sessions, and reverse-proxies the AI endpoints to the FastAPI service.
- `backend/` — Python 3.10+ / FastAPI **internal AI service** on port 8081: Gemini session analysis + RAG knowledge-sync. Reached only through the Go gateway's reverse proxy.

## Commands

### Frontend (`cd frontend`)
- `npm install` — install deps
- `npm start` / `ng serve` — dev server at http://localhost:4200
- `npm run build` / `ng build` — production build to `frontend/dist/`
- `npm test` / `ng test` — Karma + Jasmine unit tests (Chrome launcher)
- Single spec: `ng test --include='**/api.service.spec.ts'` (specs are `*.spec.ts` next to source)

### Go gateway (`cd core`) — the front door
- Config: `cp .env.example .env` (DB_*, `JWT_SECRET`, `PORT=8080`, `AI_SERVICE_URL=http://localhost:8081`)
- Run: `go run .` — **port 8080 is required**, the Angular `environment.ts` points there. Auto-migrates + seeds its own tables (users, attendances, students, ...).
- Build/vet/test: `go build ./...` · `go vet ./...` · `go test ./...`. Coverage: `go test ./... -coverprofile=c.out && go tool cover -func=c.out`. **Handler tests use `newTestDB(t)`** (`handlers/testdb_test.go`): in-memory sqlite with every model migrated, the student/lesson/session tables included — plain sqlite can't create them (`type:enum(...)` columns), so a test-only dialector maps those types to TEXT. It sets `database.DB` for the test; drive handlers with `callHandler(t, h, method, route, path, body, asUser{ID, Role})`. MySQL-only SQL (`FOR UPDATE`, `DATE_FORMAT`, `information_schema`) can't run there: the instructor lock skips itself off MySQL, and anything needing real MySQL is an opt-in test gated on `HANDAYANI_TEST_MYSQL_DSN` (see `handlers/lessonclash_mysql_test.go`). Keep decision logic in pure functions (see `handlers/sessionrules.go`) so it is testable without a request. Note `gofmt -l` flags almost every file — the working tree is CRLF via git autocrlf, so it is not a usable signal; rely on build/vet.

### FastAPI AI service (`cd backend`) — internal, behind the gateway
- DB setup (content tables, shared DB): `mysql -u root -p < schema.sql && mysql -u root -p < seed.sql` (load before the Go gateway serves traffic)
- Then `python -m venv .venv`, activate, `pip install -r requirements.txt`, `copy .env.example .env`
- Run: `uvicorn app.main:app --reload --port 8081`. Docs: http://localhost:8081/docs. Health: `GET /api/health`
- Both services must share the same `JWT_SECRET`.
- Tests: `python -m pytest backend/tests -q` (hermetic: fake DB cursor, `httpx.MockTransport` for the gateway, a fake Gemini). Coverage without extra packages: `python backend/tests/measure_coverage.py` (stdlib tracer, per-file table with missing lines). The app needs Python 3.10+; on an older interpreter `tests/_py39_compat.py` imports it with postponed annotations, and `tests/_pyjwt_fallback.py` stands in only when the installed `jwt` module is not real PyJWT. Add `-p no:faulthandler` if a broken bcrypt DLL prints a Windows fatal-exception dump.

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
- `models/knowledge.go` — GORM structs for the migrated content tables (Course, Mechanism, StudentCrm, Session) with camelCase `json` + explicit `gorm:"column:..."` tags. **Deliberately NOT added to AutoMigrate** — `backend/schema.sql`/`seed.sql` own those tables' DDL (shared DB).
- `handlers/{courses,mechanisms,crm,sessions}.go` — bare-body CRUD (no `gin.H{"data":...}` envelope, unlike the attendance handlers). **The four `sessions.ai_*` columns are owned by the Python `/analyze` endpoint; Go never writes them** — create leaves them NULL, update uses a column-scoped map. On read they surface as a nested `aiAnalysis` object.
- `handlers/aiproxy.go` — `httputil.ReverseProxy` to the AI service; returns 502 when it's down.

### FastAPI AI service structure (`backend/`)
- `app/main.py` — FastAPI app (no CORS — internal, reached only via the gateway), registers the `rag` + `sessions` routers + `/api/health`.
- `app/database.py` — **raw PyMySQL**, not an ORM. `get_db` yields a connection that commits on success / rolls back on exception. Reads courses/mechanisms and reads/writes `sessions.ai_*` on the shared DB.
- `app/routers/sessions.py` — only `POST /api/sessions/{id}/analyze` (Gemini analysis via `app/ai.py`, with a deterministic offline stub).
- **RAG sync** (`app/routers/rag.py`, `GET /api/rag/knowledge-sync[.json]`): returns `text/markdown` (or JSON chunks) — a single flattened KB document the chat bot polls on an interval (no webhooks, PRD §4.2). Fetches the instructor list from the Go gateway (`GO_BACKEND_URL`) with a manager service account.
