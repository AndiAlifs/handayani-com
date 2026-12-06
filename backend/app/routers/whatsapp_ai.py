"""WhatsApp chatbot reply endpoint (internal AI service, Phase 3).

POST /api/wa/chat — the Go gateway calls this server-side from the WAHA webhook
to get a grounded, Indonesian reply for an inbound WhatsApp message. Requires an
authenticated NYAMPE token (the gateway mints a short-lived internal one, since
the webhook path has no user token to forward). The grounding is the same
knowledge base /knowledge-sync serves, reused via rag._build_kb."""
from contextlib import contextmanager

from fastapi import APIRouter, Depends

from ..ai_config import load as load_ai_config
from ..auth import require_auth
from ..database import get_db
from ..models import ChatReply, ChatRequest
from ..wa_ai import chat_reply
from .rag import _build_kb

router = APIRouter(prefix="/api/wa", tags=["whatsapp-ai"])


# The connection lives only as long as the reads. As a route dependency it
# stayed open, inside a transaction, for the whole model call (up to 25 s, or
# 50 s with the JSON-mode retry), and this service opens one connection per
# request with no pool: the gateway answers every inbound WhatsApp message in
# its own goroutine, so a burst of customers held as many Postgres connections
# as there were messages, out of the same max_connections the gateway needs.
_reading = contextmanager(get_db)


# require_auth runs first, so an unauthenticated request is rejected without
# ever opening a DB connection.
@router.post("/chat", response_model=ChatReply)
def chat(body: ChatRequest, _: object = Depends(require_auth)):
    with _reading() as db:
        kb_markdown, _chunks = _build_kb(db)
        cfg = load_ai_config(db)
    return chat_reply(
        body.message,
        kb_markdown,
        cfg,
        conversation_id=body.conversationId,
    )
