# Running the full stack with Docker

One command brings up Postgres, the Go gateway, the FastAPI AI service, and the
Angular SPA:

```bash
docker compose up --build
```

| Service | URL / port            | Notes                                                          |
|---------|-----------------------|----------------------------------------------------------------|
| `web`   | http://localhost:4200 | Angular SPA (nginx-served production build)                    |
| `core`  | http://localhost:8080 | NYAMPE Go gateway — auth + attendance + content CRUD + AI proxy |
| `ai`    | (internal `:8081`)    | FastAPI AI service — `/analyze` + RAG; not published by default |
| `db`    | localhost:5432        | Postgres 16, single `handayani` database (`handayani`/`password`) |

Open **http://localhost:4200** and log in with a NYAMPE-seeded account (created by
the Go service's seeder on first boot).

## How it fits together

- The browser calls the API at `http://localhost:8080` (the Go gateway, baked into
  the Angular build) and the SPA at `http://localhost:4200`.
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
- The SPA build bakes `apiBaseUrl=http://localhost:8080`. If you host the API
  elsewhere, change `frontend/src/environments/environment.ts` and rebuild the
  `web` image.
