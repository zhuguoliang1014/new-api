"""Cash receipts, legacy imports and manual bookkeeping. No balance or entitlement writes."""

import hashlib
import json
import re
import time
from datetime import date, datetime
from decimal import Decimal

from sqlalchemy import select
from sqlalchemy.exc import IntegrityError

from .accounting import CN, display, exact_value, number, today
from .storage import Entry, Snapshot, audit, pack, save_snapshot, writing


class Conflict(ValueError):
    pass


def identity(source, reference):
    return source + ":" + hashlib.sha256(reference.encode()).hexdigest()


def money(value, *, zero=False):
    if not re.fullmatch(r"\d{1,10}(?:\.\d{1,2})?", str(value)):
        raise ValueError("Invalid money")
    amount = int(number(value) * 100)
    if not (0 if zero else 1) <= amount <= 100_000_000_000:
        raise ValueError("Out of range")
    return amount


def check_day(day):
    if (
        not isinstance(day, str)
        or len(day) != 10
        or date.fromisoformat(day).isoformat() != day
        or date.fromisoformat(day) > today()
    ):
        raise ValueError("Invalid day")
    return day


def metadata(session):
    config = session.get(Snapshot, ("legacy", "-"))
    return json.loads(config.body) if config else {"locked": [], "fees": [], "categories": {}}


def assert_open(session, day):
    if day[:7] in metadata(session)["locked"]:
        raise Conflict("Closed period")


def check_amount(body, event):
    if (
        body["currency"] != event["currency"]
        or body["amount_cents"] != event["amount_cents"]
        or number(body.get("wallet_amount") or 0) != number(event.get("wallet_amount") or 0)
        or body["business"] != event["business"]
        or body["day"] != datetime.fromtimestamp(event["paid_at"], CN).date().isoformat()
        or (body["uid"] and body["uid"] != event["user_id"])
    ):
        raise Conflict("Receipt differs from ledger")


def import_legacy(engine, rows):
    """Copy old ledger by immutable source reference, retaining reconciled fees, voids and month-only dates."""
    config = {
        "locked": [r["month"] for r in rows if r["record"] == "period"],
        "fees": [r for r in rows if r["record"] == "fee"],
        "categories": {r["code"]: r["name"] for r in rows if r["record"] == "category"},
    }
    added = 0
    with writing(engine) as session:
        for r in rows:
            if r["record"] != "ledger":
                continue
            ref = r["source_ref"] or ""
            source, key = "legacy", "legacy:" + str(r["id"])
            if r["source"] == "payment":
                source = "sub2" if ref.startswith("sub2api:") else "newapi"
                if source == "sub2":
                    ref = ref.removeprefix("sub2api:")
                if not ref:
                    raise Conflict("Missing historical order number")
                key = identity(source, ref)
            day = r["day"] or r["month"]
            if day[:7] != r["month"]:
                raise Conflict("Inconsistent accounting period")
            body = dict(
                source=source,
                ref=ref,
                day=day,
                legacy_id=r["id"],
                legacy_version=r["version"],
                uid=r["user_id"] or 0,
                **{
                    k: r[k]
                    for k in (
                        "kind",
                        "amount_cents",
                        "fee_cents",
                        "fee_confirmed",
                        "wallet_amount",
                        "currency",
                        "method",
                        "business",
                        "category",
                        "payer",
                        "note",
                        "counterparty",
                        "voided",
                        "related_id",
                    )
                },
            )
            item = session.get(Entry, key)
            if item:
                old = json.loads(item.body)
                if old.get("legacy_id") and old["legacy_id"] != r["id"]:
                    raise Conflict("Duplicate legacy reference")
                if old.get("legacy_version", 0) >= r["version"]:
                    continue
                if item.receipt:
                    check_amount(body, json.loads(item.receipt))
                if old.get("edited"):
                    raise Conflict("Legacy entry requires manual review")
                item.day, item.body = day, pack(body)
                audit(session, key, "import", "refresh", previous=old)
            else:
                session.add(Entry(key=key, day=day, body=pack(body)))
                added += 1
        save_snapshot(session, "legacy", "-", config, int(time.time()))
        if added:
            audit(session, "legacy", "import", "import", added=added)
    return added


def validate_payment(source, payload):
    if not isinstance(payload, dict) or source not in ("newapi", "sub2"):
        raise ValueError("Invalid source")
    allowed = {
        "order_id",
        "user_id",
        "provider_trade_no",
        "business",
        "amount_cents",
        "paid_at",
        "method",
        "currency",
        "wallet_amount",
        "review",
    }
    if payload.keys() - allowed:
        raise ValueError("Unexpected payment fields")
    order, trade = payload.get("order_id"), payload.get("provider_trade_no")
    if not all(
        isinstance(v, str) and re.fullmatch(r"[A-Za-z0-9_.:-]{1,180}", v) for v in (order, trade)
    ):
        raise ValueError("Invalid reference")
    if payload.get("business") not in ("topup", "subscription"):
        raise ValueError("Invalid business")
    uid, paid_at, amount = (
        payload.get("user_id"),
        payload.get("paid_at"),
        payload.get("amount_cents", 0),
    )
    if (
        any(type(v) is not int for v in (uid, paid_at, amount))
        or not 0 < uid < 2**63
        or not 0 < paid_at <= time.time() + 300
    ):
        raise ValueError("Invalid payment metadata")
    if source == "newapi" and (not uid or paid_at < int(datetime(2026, 11, 1, tzinfo=CN).timestamp())):
        raise ValueError("Before legacy cutoff or missing user")
    method, currency = payload.get("method"), payload.get("currency")
    if (
        not isinstance(method, str)
        or not re.fullmatch("[a-zA-Z0-9_.-]{1,50}", method)
        or method.lower() in ("balance", "telegram_access")
    ):
        raise ValueError("Invalid payment method")
    wallet = payload.get("wallet_amount", "")
    if currency in ("USDT", "USDC"):
        if (
            amount
            or not isinstance(wallet, str)
            or not re.fullmatch(r"\d{1,10}(?:\.\d{1,18})?", wallet)
            or not number(wallet)
        ):
            raise ValueError("Invalid original unit")
        wallet = format(number(wallet).normalize(), "f")
    elif currency not in ("CNY", "USD", "EUR") or not 0 < amount <= 100_000_000_000 or wallet:
        raise ValueError("Invalid payment amount")
    if type(payload.get("review", False)) is not bool:
        raise ValueError("Invalid review state")
    return dict(
        order_id=order,
        provider_trade_no=trade,
        business=payload["business"],
        paid_at=paid_at,
        user_id=uid,
        method=method,
        currency=currency,
        amount_cents=amount,
        wallet_amount=wallet,
        review=payload.get("review", False),
    )


def accept_payment(engine, source, payload, origin="callback"):
    event = validate_payment(source, payload)
    key = identity(source, event["order_id"])
    provider = identity(source, event["provider_trade_no"])
    day = datetime.fromtimestamp(event["paid_at"], CN).date().isoformat()
    for attempt in range(2):
        try:
            with writing(engine) as session:
                item = session.get(Entry, key, with_for_update=True)
                if item:
                    old = json.loads(item.body)
                    if item.receipt:
                        previous = json.loads(item.receipt)
                        if any(
                            previous[k] != event[k] for k in previous if k not in ("user_id", "review")
                        ):
                            raise Conflict("Payment payload changed")
                        if (
                            previous["user_id"]
                            and event["user_id"]
                            and previous["user_id"] != event["user_id"]
                        ):
                            raise Conflict("Payment user changed")
                        if event["review"] and not previous["review"]:
                            previous["review"] = True
                            item.receipt = pack(previous)
                            audit(session, key, origin, "flagged")
                        if not previous["user_id"] and event["user_id"]:
                            previous["user_id"] = event["user_id"]
                            item.receipt = pack(previous)
                        return False
                    check_amount(old, event)
                    item.provider_ref, item.receipt = provider, pack(event)
                    audit(session, key, origin, "matched")
                    return False
                assert_open(session, day)
                # Only a settlement statement or a manual confirmation can establish the fee.
                fee = None
                body = dict(
                    source=source,
                    ref=event["order_id"],
                    day=day,
                    uid=event["user_id"],
                    kind="income",
                    fee_cents=fee,
                    fee_confirmed=False,
                    voided=False,
                    category="",
                    payer="",
                    note="",
                    counterparty="",
                    **{
                        k: event[k]
                        for k in ("amount_cents", "method", "business", "currency", "wallet_amount")
                    },
                )
                session.add(
                    Entry(key=key, day=day, provider_ref=provider, receipt=pack(event), body=pack(body))
                )
                audit(session, key, origin, "received")
                return True
        except IntegrityError:
            if attempt:
                raise Conflict("Duplicate provider transaction") from None
    raise Conflict("Concurrent payment")


def related_refunds(session, parent, original):
    # Caller locks the original entry, serializing refunds for the same payment.
    for row in session.scalars(select(Entry).where(Entry.day >= original["day"])):
        entry = json.loads(row.body)
        if not entry["voided"] and (
            entry.get("related_key") == parent
            or (entry.get("related_id") and entry["related_id"] == original.get("legacy_id"))
        ):
            yield entry


def validate_refund(session, key, kind, amount, day):
    original = session.get(Entry, key, with_for_update=True) if key else None
    if not original:
        raise Conflict("Missing original payment")
    body = json.loads(original.body)
    expected = ("expense",) if kind == "supplier_refund" else ("income", "historical_income")
    if (
        body["voided"]
        or body["kind"] not in expected
        or body["currency"] != "CNY"
        or day < original.day
    ):
        raise Conflict("Invalid original payment")
    limit = body["amount_cents"]
    if kind == "fee_refund":
        if not body["fee_confirmed"] or body["fee_cents"] is None:
            raise Conflict("Fee unconfirmed")
        limit = body["fee_cents"]
    refunded = sum(r["amount_cents"] for r in related_refunds(session, key, body) if r["kind"] == kind)
    if amount + refunded > limit:
        raise Conflict("Excessive refund")


def book(session, data, actor):
    day = check_day(data["day"])
    kind = data["kind"]
    if kind not in ("income", "expense", "customer_refund", "supplier_refund", "fee_refund"):
        raise ValueError("Invalid type")
    if not re.fullmatch("[a-f0-9-]{36}", data["id"]):
        raise ValueError("Invalid idempotency key")
    key = "manual:" + data["id"]
    currency = data.get("currency", "CNY")
    wallet = ""
    if currency in ("USDT", "USDC") and kind in ("income", "expense"):
        if not re.fullmatch(r"\d{1,10}(?:\.\d{1,18})?", data["amount"]) or not number(data["amount"]):
            raise ValueError("Invalid original currency amount")
        amount = 0
        wallet = format(number(data["amount"]).normalize(), "f")
    elif currency == "CNY":
        amount = money(data["amount"])
    else:
        raise ValueError("Invalid currency")
    fee = money(data["fee"], zero=True) if kind == "income" and not wallet else 0
    if fee > amount:
        raise ValueError("Excessive fee")
    fields = {
        k: data.get(k, "").strip() for k in ("method", "category", "payer", "note", "counterparty")
    }
    if (
        not fields["note"]
        or any(len(v) > 250 for v in fields.values())
        or fields["payer"] not in ("", "国良", "西强")
    ):
        raise ValueError("Invalid fields")
    if kind == "expense" and (not fields["category"] or not fields["payer"]):
        raise ValueError("Missing expense details")
    body = pack(
        dict(
            source="manual",
            day=day,
            uid=0,
            kind=kind,
            amount_cents=amount,
            fee_cents=fee,
            fee_confirmed=True,
            currency=currency,
            wallet_amount=wallet,
            related_key=data.get("related_key", "") if kind.endswith("_refund") else "",
            ref="",
            business="",
            voided=False,
            **fields,
        )
    )
    old = session.get(Entry, key)
    if old:
        if old.body == body:
            return key
        raise Conflict("Entry changed")
    assert_open(session, day)
    if kind.endswith("_refund"):
        validate_refund(session, data.get("related_key"), kind, amount, day)
    session.add(Entry(key=key, day=day, body=body))
    audit(session, key, actor, "created")
    return key


def adjust(session, key, data, actor):
    reason = data["reason"].strip()
    item = session.get(Entry, key, with_for_update=True)
    if not item or item.revision != data["revision"] or not 1 <= len(reason) <= 250:
        raise Conflict("Missing revision or reason")
    body = json.loads(item.body)
    assert_open(session, item.day)
    if body["voided"]:
        raise Conflict("Already voided")
    if data["action"] == "void" and body["source"] == "manual":
        if any(related_refunds(session, key, body)):
            raise Conflict("Payment has a refund")
        body["voided"] = True
    elif data["action"] in ("confirm_receipt", "revoke_receipt"):
        event = json.loads(item.receipt or "{}")
        if (
            body["source"] != "newapi"
            or body["business"] != "subscription"
            or body["currency"] != "CNY"
            or not event.get("review")
        ):
            raise Conflict("Ineligible order")
        if data["action"] == "confirm_receipt":
            reference = data["statement_ref"].strip()
            if (
                body.get("statement_ref")
                or not re.fullmatch(r"[a-zA-Z0-9._:-]{6,100}", reference)
                or reference == body["ref"]
                or money(data["amount"]) != event["amount_cents"]
            ):
                raise Conflict("Statement does not match")
            body["statement_ref"] = reference
        elif not body.pop("statement_ref", None):
            raise Conflict("No confirmation to withdraw")
    elif data["action"] == "reconcile" and body["kind"] == "income" and body["currency"] == "CNY":
        fee = money(data["fee"], zero=True)
        if fee > body["amount_cents"]:
            raise ValueError("Excessive fee")
        if fee < sum(
            r["amount_cents"] for r in related_refunds(session, key, body) if r["kind"] == "fee_refund"
        ):
            raise Conflict("Fee is below refunds")
        body.update(fee_cents=fee, fee_confirmed=True)
    else:
        raise Conflict("Protected source")
    audit(session, key, actor, data["action"], reason=reason, previous=json.loads(item.body))
    body["edited"] = True
    item.body = pack(body)


def cash(entries):
    v = dict(
        gross=0,
        fees=0,
        net=0,
        expenses=0,
        refunds=0,
        balance=0,
        unresolved=0,
        pendingFees=0,
        receipts=0,
    )
    coins = {}
    for row in entries:
        if row["voided"]:
            continue
        a, k, fee = row["amount_cents"], row["kind"], row["fee_cents"]
        if row["currency"] != "CNY":
            code = row["currency"]
            amount = number(row["wallet_amount"]) if row.get("wallet_amount") else Decimal(a) / 100
            if k in ("income", "expense"):
                wallet = coins.setdefault(code, {"income": Decimal(0), "expense": Decimal(0)})
                wallet[k] += amount
            continue
        if k == "income":
            v["gross"] += a
            v["receipts"] += 1
            if fee is None:
                v["unresolved"] += 1
                continue
            if not row["fee_confirmed"]:
                v["pendingFees"] += 1
                continue
            v["fees"] += fee
            v["net"] += a - fee
        elif k == "historical_income":
            v["net"] += a
        elif k == "expense":
            v["expenses"] += a
        elif k == "customer_refund":
            v["refunds"] += a
        elif k in ("supplier_refund", "fee_refund"):
            v["refunds"] -= a
    v["balance"] = v["net"] - v["expenses"] - v["refunds"]
    if v["pendingFees"] or v["unresolved"]:
        v["net"] = v["balance"] = None
    v["coins"] = {code: {k: format(a, "f") for k, a in w.items()} for code, w in coins.items()}
    return v


def ledger(session, start, end):
    # Month-only amounts are never allocated to a day. Return them separately even for partial months.
    records = session.scalars(
        select(Entry).where(Entry.day.between(start[:7], end)).order_by(Entry.day.desc(), Entry.key)
    )
    rows = []
    for record in records:
        if len(record.day) == 10 and record.day < start:
            continue
        body = json.loads(record.body)
        event = json.loads(record.receipt or "{}")
        body["uid"] = event.get("user_id") or body["uid"]
        body.update(
            key=record.key,
            revision=record.revision,
            paid_at=event.get("paid_at"),
            review=event.get("review", False) and not body.get("statement_ref"),
        )
        rows.append(body)
    return rows


def apply_statements(session, snapshots, orders):
    """Apply operator evidence only to a uniquely associated historical order with no original fee field."""
    pending = {}
    if orders:
        for issue in orders.get("issues", []):
            if issue.get("review") and issue["source"] == "newapi":
                pending[issue["order"]] = []
    for (source, _), (data, _) in snapshots.items():
        if source == "newapi":
            for row in data["rows"]:
                if row.get("pending_order"):
                    pending.setdefault(row["pending_order"], []).append(row)
    confirmed = set()
    for ref, rows in pending.items():
        item = session.get(Entry, identity("newapi", ref))
        if not item:
            continue
        body = json.loads(item.body)
        event = json.loads(item.receipt or "{}")
        if (
            not body.get("statement_ref")
            or not event.get("review")
            or body["voided"]
            or event["business"] != "subscription"
            or event["currency"] != "CNY"
        ):
            continue
        confirmed.add(ref)
        for row in rows:
            if row["uid"] == event["user_id"] and row.get("reason") == "provider_amount":
                row.update(
                    price=str(Decimal(event["amount_cents"]) / 100), quality="exact", proof="statement"
                )
                row["amount"] = display(exact_value(row, None))
    if orders and confirmed:
        orders["issues"] = [
            issue
            for issue in orders.get("issues", [])
            if not (issue.get("review") and issue["source"] == "newapi" and issue["order"] in confirmed)
        ]
        orders["review"] = len(orders["issues"])
