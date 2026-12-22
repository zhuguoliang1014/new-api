"""Business rules for the two usage feeds. Quota ratios are exact fractions and currency amounts are decimal."""

from collections import defaultdict
from datetime import date, datetime, timedelta
from decimal import ROUND_HALF_UP, Decimal, localcontext
from fractions import Fraction
from zoneinfo import ZoneInfo

CN = ZoneInfo("Asia/Shanghai")
ZERO = Decimal(0)


def today():
    return datetime.now(CN).date()


def dates(start: date, end: date):
    if start > end or (end - start).days >= 366 or end > today():
        raise ValueError("Invalid reporting dates")
    for offset in range((end - start).days + 1):
        yield (start + timedelta(days=offset)).isoformat()


def number(value):
    x = Decimal(str(value))
    if not x.is_finite() or x < 0 or x > 10**18:
        raise ValueError("Invalid amount")
    return x


def display(x):
    if isinstance(x, Fraction):
        # Round only when serializing a final amount. Never add rounded line items.
        scaled, remainder = divmod(x.numerator * 10**12, x.denominator)
        scaled += int(2 * remainder >= x.denominator)
        return f"{scaled // 10**12}.{scaled % 10**12:012d}"
    with localcontext() as ctx:
        ctx.prec = 48
        return format(x.quantize(Decimal("0.000000000001"), rounding=ROUND_HALF_UP), "f")


def new_days(rows, start, end):
    unit = number(rows[0]["unit"])
    if not unit:
        raise ValueError("Invalid quota unit")
    grants = {str(r["grant_id"]): r for r in rows if "grant_id" in r}
    if len(grants) != sum("grant_id" in r for r in rows):
        raise ValueError("Ambiguous grant response")
    days = {d: {"rows": [], "unit": str(unit)} for d in dates(start, end)}
    for row in rows:
        if "day" not in row:
            continue
        uid, sid, quota = row["user_id"], row["sid"], number(row["quota"])
        entry = dict(
            uid=uid,
            name=row.get("name") or "",
            group=row.get("grp") or "",
            requests=row["requests"],
            quota=str(quota),
            unit=str(unit),
            mode="wallet",
            amount=display(quota / unit),
            quality="exact",
        )
        if sid is not None and quota:
            # This is settled quota: historical group, endpoint and payment-source rules have already run.
            grant = grants.get(str(sid))
            entry.update(mode="plan", sid=sid, quality="unknown", amount=None)
            if not grant or grant["user_id"] != uid:
                entry["reason"] = "grant"
            elif grant.get("verified") == "gift" and grant.get("source") == "admin":
                entry.update(mode="gift", quality="exact", amount=display(ZERO), reason="gift")
            elif grant["reset"] not in ("never", "", None):
                entry["reason"] = "reset"
            elif grant.get("verified") not in ("receipt", "receipt_snapshot"):
                entry["reason"] = grant.get("reason") or "receipt"
                if (
                    entry["reason"] == "provider_amount"
                    and grant.get("pending_order")
                    and int(row["allowance"] or 0) > 0
                    and int(row["allowance"]) == int(grant["amount_total"])
                ):
                    entry.update(pending_order=grant["pending_order"], allowance=str(row["allowance"]))
            else:
                total = int(grant["amount_total"] or 0)
                logged = int(row["allowance"] or 0)
                price = number(grant["paid"] or 0)
                if total <= 0 or logged != total or not price:
                    entry["reason"] = "basis"
                else:
                    entry.update(
                        price=str(price),
                        allowance=str(total),
                        amount=display(quota * price / total),
                        quality="exact",
                        proof=grant["verified"],
                    )
        days[row["day"]]["rows"].append(entry)
    return days


def sub_days(rows, start, end):
    roles = {r["user_id"]: r for r in rows if r["record"] == "role"}
    stats = {r["day"]: r for r in rows if r["record"] == "stats"}
    if not roles or not any(user["role"] == "admin" for user in roles.values()):
        raise ValueError("No verified administrator list")
    usage = defaultdict(list)
    for r in rows:
        if r["record"] == "usage":
            usage[r["date"]].append(r)
    days = {}
    for day in dates(start, end):
        summary = stats[day]
        items = []
        for row in usage[day]:
            role = roles.get(row["user_id"], {})
            mode = {"admin": "internal", "user": "direct"}.get(role.get("role"), "unclassified")
            items.append(
                dict(
                    uid=row["user_id"],
                    name=role.get("name") or "",
                    group="",
                    mode=mode,
                    requests=row["requests"],
                    amount=format(number(row["actual_cost"]), "f"),
                    quality="unknown" if mode == "unclassified" else "exact",
                )
            )
        # Trend may be cached or truncated. Never present an unverified subtotal as the daily total.
        delta = number(summary["actual"]) - sum((number(i["amount"]) for i in items), ZERO)
        matched = (
            len({i["uid"] for i in items}) == len(items)
            and sum(i["requests"] for i in items) == summary["requests"]
            and delta == 0
        )
        if not matched:
            for item in items:
                item.update(quality="unknown", reason="mismatch")
        days[day] = dict(
            rows=items,
            matched=matched,
            requests=summary["requests"],
            actual=str(summary["actual"]),
            account_requests=summary.get("account_requests", summary["requests"]),
            account=None if summary["account"] is None else format(number(summary["account"]), "f"),
            admins=sorted(k for k, v in roles.items() if v["role"] == "admin"),
        )
    if usage.keys() - days.keys():
        raise ValueError("Unexpected time zone in trend")
    return days


def exact_value(item, unit):
    if item["mode"] == "plan" and item.get("price"):
        return Fraction(item["quota"]) * Fraction(item["price"]) / Fraction(item["allowance"])
    if item["mode"] == "wallet":
        return Fraction(item["quota"]) / Fraction(unit)
    return Fraction(item["amount"])


def daily_users(day, source, record, payments, verified):
    groups = defaultdict(list)
    for row in (record or {}).get("rows", []):
        groups[row["uid"]].append(row)
    for uid in payments:
        groups.setdefault(uid, [])
    for uid, rows in groups.items():
        complete = verified and all(row["quality"] == "exact" for row in rows)
        amount = (
            sum((exact_value(row, record.get("unit")) for row in rows), Fraction(0))
            if complete
            else None
        )
        internal = bool(record and uid in record.get("admins", []))
        yield dict(
            day=day,
            source=source,
            uid=uid,
            name=next((r["name"] for r in rows if r["name"]), ""),
            requests=sum(r["requests"] for r in rows),
            amount=display(amount) if complete else None,
            mode="internal" if internal else "user",
            paid=payments.get(uid, 0),
            quality="exact" if complete else "unknown",
        )


def usage_summary(new, sub, cumulative=None):
    nrows = (new or {}).get("rows", [])
    srows = (sub or {}).get("rows", [])
    items = nrows + srows
    sums = defaultdict(Fraction)
    for item in items:
        if item["quality"] == "exact" and item["amount"] is not None:
            value = exact_value(item, (new or {}).get("unit"))
            sums[item["mode"]] += value
            if cumulative is not None:
                cumulative[item["mode"]] += value
    missing = [k for k, data in [("newapi", new), ("sub2", sub)] if data is None]
    if sub and not sub["matched"]:
        missing.append("role_change" if sub.get("role_change") else "mismatch")
    new_ok = new is not None and all(r["quality"] == "exact" for r in nrows)
    sub_ok = sub is not None and sub["matched"] and all(r["quality"] == "exact" for r in srows)
    known = sums["wallet"] + sums["plan"] + sums["direct"]
    complete = new_ok and sub_ok
    return dict(
        wallet=display(sums["wallet"]) if new else None,
        plan=display(sums["plan"]) if new_ok else None,
        direct=display(sums["direct"]) if sub_ok else None,
        internal=display(sums["internal"]) if sub_ok else None,
        newapi=display(sums["wallet"] + sums["plan"]) if new_ok else None,
        known=display(known) if new or sub_ok else None,
        revenue=display(known) if complete else None,
        status="exact" if complete else "incomplete",
        missing=missing,
        gift_requests=sum(i["requests"] for i in nrows if i["mode"] == "gift"),
        unknown=sum(i["requests"] for i in items if i["quality"] != "exact"),
        account=(sub or {}).get("account"),
        requests=sum(
            r["requests"] for r in items if r["mode"] not in ("internal", "unclassified", "gift")
        ),
    )
