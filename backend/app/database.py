"""Postgres connectivity via psycopg 3.

Connection details come from the environment; defaults target the local
development database from compose.yml (handayani / password / handayani).
DATABASE_URL, when set, replaces the individual DB_* variables.
"""
import os

import psycopg
from dotenv import load_dotenv
from psycopg.rows import dict_row

load_dotenv()

# The session time zone, matching the Go gateway's (core/database/db.go):
# timestamptz values come back as WITA wall-clock times, so a course's
# updated_at lands on the right calendar day in the RAG sync.
TIME_ZONE = "Asia/Makassar"


def _config() -> dict:
    # Rows are dicts and writes are explicit transactions, whatever the env says.
    fixed = {
        "options": f"-c TimeZone={TIME_ZONE}",
        "row_factory": dict_row,
        "autocommit": False,
    }
    url = os.getenv("DATABASE_URL", "")
    if url:
        return {"conninfo": url, **fixed}
    return {
        "host": os.getenv("DB_HOST", "127.0.0.1"),
        "port": int(os.getenv("DB_PORT", "5432")),
        "user": os.getenv("DB_USER", "handayani"),
        "password": os.getenv("DB_PASSWORD", "password"),
        "dbname": os.getenv("DB_NAME", "handayani"),
        "sslmode": os.getenv("DB_SSLMODE", "disable"),
        **fixed,
    }


def get_connection() -> psycopg.Connection:
    return psycopg.connect(**_config())


def get_db():
    """FastAPI dependency: a connection that commits on success, rolls back on error."""
    conn = get_connection()
    try:
        yield conn
        conn.commit()
    except Exception:
        conn.rollback()
        raise
    finally:
        conn.close()
