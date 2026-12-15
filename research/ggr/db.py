"""Database access. Reads GLEISGEIST_DATABASE_URL (never hard-code credentials or hosts)."""
import os

import pandas as pd
import psycopg


def connect():
    url = os.environ.get("GLEISGEIST_DATABASE_URL")
    if not url:
        raise SystemExit("GLEISGEIST_DATABASE_URL is not set")
    return psycopg.connect(url)


def frame(sql: str, params=None) -> pd.DataFrame:
    """Run a query and return a DataFrame."""
    with connect() as conn, conn.cursor() as cur:
        cur.execute(sql, params or {})
        cols = [d.name for d in cur.description]
        return pd.DataFrame(cur.fetchall(), columns=cols)
