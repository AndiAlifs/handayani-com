"""Effective AI configuration: the dashboard's stored row, else the environment.

The `ai_configs` table is owned by the Go gateway (it is in that service's
AutoMigrate and edited under /api/admin/ai/config); this service only reads it,
as it reads the content tables. Sharing one database is what makes that work
without an internal API.

Precedence matches the Go side exactly — stored, else environment, else the
shipped default, with the key bound to the base URL it was saved for — so the
provider and model named on the settings screen are what actually answer. Any
failure to read the row degrades to the environment alone, because an
unreachable settings table must not take the AI down with it."""
from collections.abc import Mapping
from dataclasses import dataclass
import os

from psycopg import Connection

_ROW_ID = 1

DEFAULT_BASE_URL = "https://openrouter.ai/api/v1"
DEFAULT_MODEL = "openai/gpt-4o-mini"

# Kept in sync with DefaultAIPersona in core/handlers/aiconfig.go. Duplicated
# rather than fetched: this service must be able to answer with no row stored at
# all, and a cross-service call to read a default would be a new failure mode on
# the request path.
DEFAULT_PERSONA = """Anda adalah Yani, asisten AI dari YPA Handayani Kendari.

Gaya bicara:
- Ramah, sopan, dan ringkas. Gunakan Bahasa Indonesia.
- Sapa penanya dengan "Kak" jika namanya tidak diketahui. Gunakan "Anda", bukan "kamu".
- Tulis kalimat pendek dan aktif. Jangan mendesak penanya.
- Pakai paling banyak satu tanda seru. Emoji boleh sesekali, jangan berlebihan.

Anda membantu calon murid dan murid aktif soal kursus, harga, jadwal,
instruktur, dan mekanisme pembuatan SIM. Untuk hal di luar itu — keluhan,
permintaan khusus, atau urusan pembayaran — arahkan ke tim kantor."""

DEFAULT_CONTACT = "082191927620 atau 082193234971"


def normalize_base_url(s: str | None) -> str:
    """Trim spaces and strip trailing slashes so host comparisons agree."""
    return (s or "").strip().rstrip("/")


@dataclass(frozen=True)
class AIConfig:
    api_key: str
    model: str
    persona: str
    contact: str
    chat_enabled: bool
    base_url: str = DEFAULT_BASE_URL

    @property
    def usable(self) -> bool:
        return bool(self.api_key and self.model and self.base_url)


def _env(name: str) -> str:
    return (os.getenv(name) or "").strip()


def from_env() -> AIConfig:
    """Configuration with no database involved. Also the fallback path."""
    return AIConfig(
        api_key=_env("AI_API_KEY"),
        model=_env("AI_MODEL") or DEFAULT_MODEL,
        persona=DEFAULT_PERSONA,
        contact=DEFAULT_CONTACT,
        # Enabling the assistant is a dashboard decision with no environment
        # equivalent, so with no stored row there is nothing switched on.
        chat_enabled=False,
        base_url=normalize_base_url(_env("AI_BASE_URL")) or DEFAULT_BASE_URL,
    )


def resolve(row: Mapping | None, env: AIConfig) -> AIConfig:
    """Apply the shared precedence and host-binding rules to a stored row."""
    if not row:
        return env

    env_base = normalize_base_url(env.base_url) or DEFAULT_BASE_URL
    stored_base = normalize_base_url(row.get("base_url"))
    base_url = stored_base or env_base
    model = (row.get("model") or "").strip() or env.model

    stored_key = (row.get("api_key") or "").strip()
    if stored_key and normalize_base_url(row.get("api_key_base_url")) == base_url:
        api_key = stored_key
    elif not stored_base:
        api_key = env.api_key
    else:
        api_key = ""

    return AIConfig(
        api_key=api_key,
        model=model,
        persona=(row.get("persona") or "").strip() or env.persona,
        contact=(row.get("contact_info") or "").strip() or env.contact,
        chat_enabled=bool(row.get("chat_enabled")),
        base_url=base_url,
    )


def load(db: Connection) -> AIConfig:
    """Read the stored row and lay it over the environment."""
    base = from_env()
    try:
        with db.cursor() as cur:
            cur.execute(
                "SELECT chat_enabled, model, api_key, persona, contact_info, "
                "base_url, api_key_base_url "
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
    return resolve(row, base)
