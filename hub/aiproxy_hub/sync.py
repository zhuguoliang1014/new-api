"""Explicit backfill and periodic usage refresh. Source failures never turn into zero days."""

import json
import time
from datetime import datetime, timedelta

from . import sources
from .accounting import CN, dates, new_days, sub_days, today
from .ledger import accept_payment, import_legacy, money
from .storage import Snapshot, save_snapshot, writing


def store_days(engine, source, days, captured=None):
    stamp = captured or int(time.time())
    needs_retry = False
    with writing(engine) as session:
        for day, data in days.items():
            old = session.get(Snapshot, (source, day), with_for_update=True)
            if old and old.synced_at > stamp:
                continue
            if old and day < str(today()):
                previous = json.loads(old.body)
                if source == "sub2":
                    # A changed current role cannot establish the user's role on a past date.
                    changed = set(previous["admins"]) ^ set(data["admins"])
                    if changed.intersection(r["uid"] for r in previous["rows"] + data["rows"]):
                        data = dict(
                            data,
                            matched=False,
                            role_change=True,
                            admins=previous["admins"],
                            rows=[
                                dict(r, quality="unknown", reason="role_change") for r in data["rows"]
                            ],
                        )
                if previous["rows"] and not data["rows"]:
                    raise ValueError("Source no longer has previous settlements")
            if (
                day < str(today())
                and source == "sub2"
                and not data["matched"]
                and not data.get("role_change")
            ):
                needs_retry = True
            save_snapshot(session, source, day, data, stamp)
    return needs_retry


def sub_order(row):
    if row.get("hub_receipt"):
        receipt = row["hub_receipt"]
        if receipt["order_id"] != row["out_trade_no"] or receipt["user_id"] != row["user_id"]:
            raise ValueError("Receipt identity mismatch")
        return receipt
    # Old admin APIs return a nominal fiat value for crypto. It must not be booked as fiat.
    if (
        row["provider_key"] == "bepusdt"
        or not row["payment_trade_no"]
        or row["currency"] not in ("CNY", "USD", "EUR")
    ):
        raise ValueError("Missing original receipt")
    paid = datetime.fromisoformat(row["paid_at"])
    if paid.tzinfo is None:
        raise ValueError("Payment time zone required")
    return dict(
        order_id=row["out_trade_no"],
        provider_trade_no=row["payment_trade_no"],
        user_id=row["user_id"],
        paid_at=int(paid.timestamp()),
        business="topup" if row["order_type"] == "balance" else row["order_type"],
        currency=row["currency"],
        amount_cents=money(row["pay_amount"]),
        method=row["payment_type"],
        review=row["status"] in ("CANCELLED", "EXPIRED"),
    )


def reconcile(engine, new_records, sub_records, legacy=False, unavailable=()):
    counts = dict(imported=0, matched=0, added=0, review=0)
    issues = []
    if legacy:
        counts["imported"] = import_legacy(engine, new_records)
    for source, records in (("newapi", new_records), ("sub2", sub_records)):
        for row in records:
            if row["record"] != "order":
                continue
            try:
                event = (
                    sub_order(row)
                    if source == "sub2"
                    else {k: v for k, v in row.items() if k != "record"}
                )
                added = accept_payment(engine, source, event, origin="reconciliation")
                counts["added" if added else "matched"] += 1
                if event.get("review"):
                    counts["review"] += 1
                    issues.append(
                        {
                            "source": source,
                            "order": event["order_id"],
                            "review": True,
                            "day": datetime.fromtimestamp(event["paid_at"], CN).date().isoformat(),
                        }
                    )
            except (ValueError, TypeError, KeyError):
                counts["review"] += 1
                issues.append(
                    {"source": source, "order": row.get("order_id") or row.get("out_trade_no") or "—"}
                )
    with writing(engine) as session:
        save_snapshot(
            session,
            "orders",
            "-",
            dict(counts, issues=issues, unavailable=list(unavailable)),
            int(time.time()),
        )
    return counts


def poll_orders(engine):
    records = {}
    unavailable = []
    for source, reader in (("newapi", sources.new_finance), ("sub2", sources.sub2)):
        try:
            records[source] = reader()
        except Exception as exc:
            unavailable.append(source)
            print(source, "orders unavailable", type(exc).__name__, flush=True)
    reconcile(engine, records.get("newapi", []), records.get("sub2", []), unavailable=unavailable)


def refresh(engine, start, end):
    list(dates(start, end))
    failed = []
    while start <= end:
        stop = min(start + timedelta(days=6), end)
        for source in ("newapi", "sub2"):
            try:
                captured = int(time.time())
                if source == "newapi":
                    days = new_days(sources.new_usage(start, stop), start, stop)
                else:
                    days = sub_days(sources.sub2(start, stop, payments=False), start, stop)
                if store_days(engine, source, days, captured):
                    raise RuntimeError("Previous day not reconciled")
                print(source, start, stop, "ok", flush=True)
            except Exception as exc:
                failed.append((source, start, type(exc).__name__))
                print(source, start, stop, "failed", type(exc).__name__, flush=True)
        start = stop + timedelta(days=1)
    if failed:
        raise RuntimeError("Usage refresh incomplete")
