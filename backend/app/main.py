"""YPA Handayani internal AI service (FastAPI + Postgres).

A slim internal service behind the Go API gateway. It serves only:
  - POST /api/sessions/{id}/analyze   (LLM session analysis)
  - GET  /api/rag/knowledge-sync[.json]   (RAG knowledge base for the chat bot)
  - POST /api/wa/chat   (Yani WhatsApp reply)
  - GET  /api/health

The Go service (port 8080) is the single public front door and reverse-proxies
these endpoints here (port 8081). The browser never reaches this service
directly, so no CORS middleware is needed — Go terminates the browser request.
Courses / mechanisms / CRM / sessions CRUD moved to the Go gateway.
"""
from fastapi import FastAPI

from .routers import rag, sessions, whatsapp_ai
from .telemetry import setup_telemetry, telemetry_lifespan

app = FastAPI(
    title="YPA Handayani AI Service",
    version="2.0.0",
    description="LLM session analysis + RAG knowledge sync (internal, behind the Go gateway).",
    lifespan=telemetry_lifespan,
)

app.include_router(rag.router)
app.include_router(sessions.router)
app.include_router(whatsapp_ai.router)

setup_telemetry(app)


@app.get("/api/health", tags=["health"])
def health():
    return {"status": "ok"}
