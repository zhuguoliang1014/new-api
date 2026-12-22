"""A standalone Hub store. Upstream services are never connected as writable databases."""

import json
import os
import time
from contextlib import contextmanager
from pathlib import Path

from sqlalchemy import Column, Integer, String, Text, create_engine, event, select
from sqlalchemy.dialects.mysql import LONGTEXT
from sqlalchemy.orm import DeclarativeBase, Session


class Base(DeclarativeBase):
    pass


class Snapshot(Base):
    __tablename__ = "hub_snapshots"
    source = Column(String(16), primary_key=True)
    day = Column(String(10), primary_key=True)
    body = Column(Text().with_variant(LONGTEXT(), "mysql"), nullable=False)
    synced_at = Column(Integer, nullable=False)


class Entry(Base):
    __tablename__ = "hub_ledger"
    key = Column(String(72), primary_key=True)
    day = Column(String(10), index=True, nullable=False)
    provider_ref = Column(String(72), unique=True)
    receipt = Column(Text)  # immutable callback payload, including original payment date
    body = Column(Text, nullable=False)  # latest upstream ledger fields or manual entry
    revision = Column(Integer, nullable=False, default=1)
    __mapper_args__ = {"version_id_col": revision}


class Change(Base):
    __tablename__ = "hub_audit"
    id = Column(Integer, primary_key=True)
    entry_key = Column(String(72), index=True, nullable=False)
    operator = Column(String(96), nullable=False)
    action = Column(String(32), nullable=False)
    at = Column(Integer, nullable=False)
    detail = Column(Text, nullable=False)


def pack(obj):
    return json.dumps(obj, ensure_ascii=False, separators=(",", ":"), sort_keys=True, allow_nan=False)


def database(url=None):
    url = url or os.getenv("HUB_DATABASE_URL")
    if not url:
        folder = Path(os.getenv("HUB_HOME", Path.home() / ".codex/operations/hub-local")).expanduser()
        folder.mkdir(mode=0o700, parents=True, exist_ok=True)
        url = "sqlite:///" + str(folder / "hub.sqlite3")
    options = {"isolation_level": "READ COMMITTED"} if str(url).startswith("mysql") else {}
    engine = create_engine(url, hide_parameters=True, pool_pre_ping=True, **options)
    if engine.dialect.name == "sqlite":

        @event.listens_for(engine, "connect")
        def configure(connection, _):
            connection.execute("PRAGMA busy_timeout=10000")
            connection.execute("PRAGMA journal_mode=WAL")

    Base.metadata.create_all(engine)
    return engine


@contextmanager
def writing(engine):
    with Session(engine) as session, session.begin():
        if engine.dialect.name == "sqlite":
            session.connection().exec_driver_sql("BEGIN IMMEDIATE")
        yield session


def audit(session, key, actor, action, **fields):
    session.add(
        Change(entry_key=key, operator=actor, action=action, at=int(time.time()), detail=pack(fields))
    )


def save_snapshot(session, source, day, body, stamp):
    session.merge(Snapshot(source=source, day=day, body=pack(body), synced_at=stamp))


def snapshots(session, start, end):
    records = session.scalars(select(Snapshot).where(Snapshot.day.between(start, end)))
    return {(s.source, s.day): (json.loads(s.body), s.synced_at) for s in records}
