"""WhatsApp chatbot reply endpoint (internal AI service, Phase 3).

POST /api/wa/chat — the Go gateway calls this server-side from the WAHA webhook
to get a grounded, Indonesian reply for an inbound WhatsApp message. Requires an
authenticated NYAMPE token (the gateway mints a short-lived internal one, since
the webhook path has no user token to forward). The grounding is the same
knowledge base /knowledge-sync serves, reused via rag._build_kb."""
from fastapi import APIRouter, Depends
from psycopg import Connection

from ..ai_config import load as load_ai_config
from ..auth import require_auth
from ..database import get_db
from ..models import ChatReply, ChatRequest
from ..wa_ai import chat_reply
from .rag import _build_kb

router = APIRouter(prefix="/api/wa", tags=["whatsapp-ai"])


# require_auth is declared before get_db so an unauthenticated request is
# rejected without ever opening a DB connection.
@router.post("/chat", response_model=ChatReply)
def chat(body: ChatRequest, _: object = Depends(require_auth), db: Connection = Depends(get_db)):
    kb_markdown, _chunks = _build_kb(db)
    return chat_reply(
        body.message,
        kb_markdown,
        load_ai_config(db),
        conversation_id=body.conversationId,
    )
