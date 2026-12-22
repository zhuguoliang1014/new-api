"""Verified, atomic online backups of the standalone SQLite ledger, including WAL records."""

import os
import sqlite3
from contextlib import closing
from datetime import UTC, datetime, timedelta
from pathlib import Path

os.umask(0o077)
folder = Path("/var/backups/aiproxy-hub")
folder.mkdir(mode=0o700, parents=True, exist_ok=True)
now = datetime.now(UTC)
target = folder / now.strftime("ledger-%Y%m%d-%H.sqlite3")
temp = folder / (".partial-" + str(os.getpid()))
try:
    with (
        closing(sqlite3.connect("file:/var/lib/aiproxy-hub/hub.sqlite3?mode=ro", uri=True)) as source,
        closing(sqlite3.connect(temp)) as dest,
    ):
        source.backup(dest, pages=256)
        if dest.execute("pragma quick_check").fetchall() != [("ok",)]:
            raise RuntimeError("Hub backup check failed")
        print("Ledger rows", dest.execute("select count(*) from hub_ledger").fetchone()[0])
    os.replace(temp, target)
finally:
    temp.unlink(missing_ok=True)
for path in folder.glob("ledger-????????-??.sqlite3"):
    stamp = datetime.strptime(path.name, "ledger-%Y%m%d-%H.sqlite3").replace(tzinfo=UTC)
    if now - stamp > timedelta(days=32 if stamp.hour == 0 else 2):
        path.unlink()
