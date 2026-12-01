# Running the full stack with Docker

One command brings up Postgres, the Go gateway, the FastAPI AI service, and the
Angular SPA:

```bash
docker compose up --build
```

| Service | URL / port            | Notes                                                          |
|---------|-----------------------|----------------------------------------------------------------|
| `web`   | http://localhost:4200 | Angular SPA (unprivileged nginx); also forwards `/api` to `core` |
| `core`  | http://localhost:8080 | NYAMPE Go gateway — auth + attendance + content CRUD + AI proxy |
| `ai`    | (internal `:8081`)    | FastAPI AI service — `/analyze` + RAG; not published by default |
| `db`    | localhost:5432        | Postgres 16, single `handayani` database (`handayani`/`password`) |

Open **http://localhost:4200** and log in with a NYAMPE-seeded account (created by
the Go service's seeder on first boot).

## How it fits together

- The browser uses one origin, `http://localhost:4200`: the production build calls
  `/api` on its own origin and `web`'s nginx forwards it to `core` — the same
  shape as the Kubernetes Ingress. `core` is also published on `:8080` for API
  tools and `ng serve`.
- `core` serves auth, attendance, and CRUD for courses/mechanisms/CRM/sessions
  natively, and reverse-proxies the AI endpoints (`/api/sessions/{id}/analyze`,
  `/api/rag/knowledge-sync`) to `ai` via `AI_SERVICE_URL=http://ai:8081`.
- `ai` reads courses/mechanisms and the `sessions.ai_*` columns directly, and
  fetches the instructor list back from `core` (`GO_BACKEND_URL=http://core:8080`).
- Both backends share one Postgres database `handayani`. The Go service owns the
  whole schema: on every boot it migrates (its models, then
  `core/database/migrations/*.sql`, which create the content tables `courses`,
  `mechanisms`, `students_crm`, `sessions` that `ai` reads) and seeds whatever is
  still empty, the catalogue and demo content included (`core/seed/*.sql`).
- `core` and `ai` share the same `JWT_SECRET`, so the AI service can validate the
  token `core` forwards on `/analyze`.

## Configuration

Defaults work out of the box. Override via environment before `up`:

```bash
# Any OpenAI-compatible /chat/completions provider (leave AI_API_KEY unset for offline fallbacks):
export AI_API_KEY=your_key_here
# Optionally override the base URL (default https://openrouter.ai/api/v1),
# model (default openai/gpt-4o-mini), or signing secret. Managers can also
# switch provider and model in the dashboard under Notifikasi → Asisten AI.
export AI_BASE_URL=https://openrouter.ai/api/v1
export AI_MODEL=openai/gpt-4o-mini
export JWT_SECRET=some-long-random-string

docker compose up --build
```

## Common commands

```bash
docker compose up --build -d     # run detached
docker compose logs -f core      # tail one service (or `ai`, `db`, `web`)
docker compose down              # stop (keeps the db volume)
docker compose down -v           # stop and wipe the database (re-seeds next up)
```

## Notes

- Re-seeding: the seeders fill only empty tables. To start from scratch,
  `docker compose down -v` then `up` again.
- Coming from the MySQL stack: the database volume is now `pg-data`; the old
  `db-data` (MySQL files) is left untouched and can be removed with
  `docker volume rm handayani-com_db-data` once nothing in it is needed.
- Demo data: compose sets `SEED_DEMO=true`, so a fresh volume gets the demo
  dataset and its documented passwords. Run with `SEED_DEMO=false
  SEED_ADMIN_PASSWORD=...` to see what production seeds (catalogue, settings,
  categories, one `admin`).
- The `core` and `ai` images run as uid 10001. An uploads volume created by an
  older (root) image keeps root-owned files; if uploads fail with a permission
  error, `docker compose run --rm --user root --entrypoint chown core -R 10001:10001 /data/uploads`.
- Kubernetes: see [`deploy/k8s/README.md`](deploy/k8s/README.md).

## Observability profile (optional)

Default `docker compose up` starts only the five application containers. Add `--profile observability`
to bring up a local mirror of the Kubernetes observability stack (Prometheus, Loki, Tempo, Alloy,
public + owner Grafana, and self-hosted Langfuse):

```bash
OTEL_EXPORTER_OTLP_ENDPOINT=http://alloy:4318 \
LANGFUSE_HOST=http://langfuse-web:3000 \
LANGFUSE_PUBLIC_KEY=pk-lf-local-dev \
LANGFUSE_SECRET_KEY=sk-lf-local-dev \
docker compose --profile observability up --build
```

| Service | URL | Notes |
|---|---|---|
| `grafana-public` | http://localhost:3001 | Anonymous Viewer, Prometheus only, opens **Yani — AI Agent** (`namespace=local`) |
| `grafana-owner` | http://localhost:3002 | Login `admin` / `GRAFANA_ADMIN_PASSWORD` (default `admin`); Prometheus, Loki, Tempo, local Postgres |
| `langfuse-web` | http://localhost:3003 | Bootstrapped login `owner@handayani.local` / `localadmin123`, keys `pk-lf-local-dev` / `sk-lf-local-dev` |
| `prometheus` | http://127.0.0.1:9090 | Scrapes `core:9091` and `ai:9091` with `namespace="local"` |
| `tempo` | http://127.0.0.1:3200 | Local trace search API behind Alloy's OTLP redaction pipeline |

Use `./scripts/send-test-webhook.sh 6281234567890 "halo"` to send a signed WAHA webhook to `core`
locally. See [`deploy/observability/README.md`](deploy/observability/README.md) for the cluster stack.
