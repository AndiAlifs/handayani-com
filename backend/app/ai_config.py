"""Effective AI configuration: the dashboard's stored row, else the environment.

The `ai_configs` table is owned by the Go gateway (it is in that service's
AutoMigrate and edited under /api/admin/ai/config); this service only reads it,
as it reads the content tables. Sharing one database is what makes that work
without an internal API.

Precedence matches the Go side exactly — a non-empty stored value wins, then the
environment variable, then the shipped default — so the model named on the
settings screen is the model that actually answers. Any failure to read the row
degrades to the environment alone, because an unreachable settings table must
not take the AI down with it."""
import os
from dataclasses import dataclass

from psycopg import Connection

_ROW_ID = 1

DEFAULT_MODEL = "gemini-2.5-flash"

# Kept in sync with DefaultAIPersona in core/handlers/aiconfig.go. Duplicated
# rather than fetched: this service must be able to answer with no row stored at
# all, and a cross-service call to read a default would be a new failure mode on
# the request path.
DEFAULT_PERSONA = """Anda adalah Yani, asisten AI dari YPA Handayani Kendari.

Gaya bicara:
- Ramah, sopan, dan ringkas. Gunakan Bahasa Indonesia.
- Sapa penanya dengan "Kak" jika namanya tidak diketahui.
- Boleh memakai emoji sesekali, jangan berlebihan.

Anda membantu calon siswa dan siswa aktif soal kursus, harga, jadwal,
instruktur, dan mekanisme pembuatan SIM. Untuk hal di luar itu — keluhan,
permintaan khusus, atau urusan pembayaran — arahkan ke tim kantor."""

DEFAULT_CONTACT = "082191927620 atau 082193234971"


@dataclass(frozen=True)
class AIConfig:
    api_key: str
    model: str
    persona: str
    contact: str
    chat_enabled: bool


def _env(name: str) -> str:
    return (os.getenv(name) or "").strip()


def from_env() -> AIConfig:
    """Configuration with no database involved. Also the fallback path."""
    return AIConfig(
        api_key=_env("GEMINI_API_KEY"),
        model=_env("GEMINI_MODEL") or DEFAULT_MODEL,
        persona=DEFAULT_PERSONA,
        contact=DEFAULT_CONTACT,
        # Enabling the assistant is a dashboard decision with no environment
        # equivalent, so with no stored row there is nothing switched on.
        chat_enabled=False,
    )


def load(db: Connection) -> AIConfig:
    """Read the stored row and lay it over the environment."""
    base = from_env()
    try:
        with db.cursor() as cur:
            cur.execute(
                "SELECT chat_enabled, model, api_key, persona, contact_info "
                "FROM ai_configs WHERE id = %(id)s",
                {"id": _ROW_ID},
            )
            row = cur.fetchone()
    except Exception:
        # The table may not exist yet (the Go service creates it on its first
        # boot, and either service can start first). A failed statement aborts
        # the Postgres transaction, so end it here: the caller goes on to use
        # this connection, and every later statement would fail otherwise.
        try:
            db.rollback()
        except Exception:
            pass  # no usable connection at all: nothing to end
        return base
    if not row:
        return base

    # database.py sets dict_row on every connection, so rows are dicts.
    def pick(key: str, default: str) -> str:
        return (row.get(key) or "").strip() or default

    return AIConfig(
        api_key=pick("api_key", base.api_key),
        model=pick("model", base.model),
        persona=pick("persona", base.persona),
        contact=pick("contact_info", base.contact),
        chat_enabled=bool(row.get("chat_enabled")),
    )
