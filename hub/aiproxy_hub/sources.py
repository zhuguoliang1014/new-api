"""Only read from the two authenticated HTTPS APIs. Never follow a redirect carrying a token."""

import json
import os
import time
from datetime import date, timedelta
from decimal import Decimal
from pathlib import Path
from urllib.parse import urlencode
from urllib.request import HTTPRedirectHandler, Request, build_opener

from .accounting import today

ROOTS = {
    "newapi": "https://aiproxycode.com/api/finance/",
    "sub2": "https://sub2api.aiproxycode.com/api/v1/admin/",
}


def secret(path):
    path = Path(path).expanduser()
    if path.stat().st_mode & 0o077 or path.stat().st_uid != os.getuid():
        raise ValueError("Secrets must be owned by this user and private")
    value = path.read_text().strip()
    if len(value) < 32 or not value.isascii() or any(c.isspace() for c in value):
        raise ValueError("Invalid secret format")
    return value


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def get(source, resource, **params):
    folder = Path(os.environ["HUB_HOME"])
    if source == "newapi":
        token = secret(os.getenv("NEWAPI_TOKEN_FILE", folder / "newapi.token"))
        if token.startswith("hub_"):
            resource = "feed/" + resource.removeprefix("hub/")
        headers = {"Authorization": "Bearer " + token}
    else:
        token = secret(os.getenv("SUB2_API_KEY_FILE", folder / "sub2.token"))
        headers = {"x-api-key": token}
    url = ROOTS[source] + resource + ("?" + urlencode(params) if params else "")
    with build_opener(NoRedirect()).open(Request(url, headers=headers), timeout=60) as response:
        doc = json.load(response, parse_float=Decimal)
    ok = doc.get("success") is True if source == "newapi" else doc.get("code") == 0
    if not ok or doc.get("data") is None:
        raise RuntimeError("Invalid billing API response")
    return doc["data"]


def pages(source, resource, **params):
    seen = set()
    page = 1
    total = None
    while True:
        result = get(source, resource, page=page, page_size=100, **params)
        if total is None:
            total = result["total"]
        if total != result["total"] or result.get("page", page) != page:
            raise RuntimeError("Source changed during synchronization")
        for row in result["items"] or []:
            if row["id"] in seen:
                raise RuntimeError("Duplicate record in paginated response")
            seen.add(row["id"])
            yield row
        if len(seen) == total:
            return
        if not result["items"] or len(seen) > total:
            raise RuntimeError("Incomplete billing API response")
        page += 1


def new_usage(start: date, end: date):
    data = get("newapi", "hub/usage", **{"from": start, "to": end})
    return [{"unit": data["unit"]}, *data["grants"], *data["usage"]]


def new_finance(legacy=False, start=date(2026, 11, 1)):
    records = []
    end = today()
    if legacy:
        months = {"from": "2026-04", "to": end.strftime("%Y-%m")}
        report = get("newapi", "report", **months)
        records.extend(dict(r, record="category") for r in report["categories"])
        records.extend(dict(r, record="period") for r in report["periods"] if r["locked"])
        records.extend(
            dict(r, record="fee")
            for r in sorted(report["rules"], key=lambda x: (x["effective"], x["id"]))
        )
        for row in pages("newapi", "entries", include_voided="true", **months):
            row.update(record="ledger", day=row["date"])
            if row["source"] == "payment":
                row["note"] = ""
            records.append(row)
    while start <= end:
        stop = min(start + timedelta(days=30), end)
        orders = get("newapi", "hub/payments", **{"from": start, "to": stop})
        records.extend(dict(order, record="order") for order in orders)
        start = stop + timedelta(days=1)
    return records


def sub2(start=None, end=None, *, payments=True):
    records = []

    def emit(kind, **fields):
        records.append(dict(record=kind, **fields))

    get("sub2", "dashboard/stats")
    if payments:
        for order in pages("sub2", "payment/orders"):
            if order.get("paid_at"):
                emit(
                    "order",
                    **{
                        k: order.get(k)
                        for k in (
                            "hub_receipt",
                            "user_id",
                            "order_type",
                            "out_trade_no",
                            "pay_amount",
                            "paid_at",
                            "payment_trade_no",
                            "payment_type",
                            "currency",
                            "status",
                            "refund_amount",
                            "provider_key",
                        )
                    },
                )
    if start is None:
        return records
    for row in pages("sub2", "users", include_subscriptions="false"):
        emit("role", user_id=row["id"], role=row["role"], name=row.get("username", ""))
    # Historical days must agree with independent stats. For the moving day,
    # users-ranking computes each user's cost and both full totals in one SQL
    # snapshot, before applying LIMIT. Validate even when the ranking is capped.
    current = today()
    closed_end = min(end, current - timedelta(days=1))
    if start <= closed_end:
        params = dict(start_date=start, end_date=closed_end, timezone="Asia/Shanghai")
        result = get(
            "sub2",
            "dashboard/users-trend",
            **params,
            granularity="day",
            metric="actual_cost",
            limit=10000,
        )
        if result["start_date"] != str(start) or result["end_date"] != str(closed_end):
            raise RuntimeError("Wrong usage date range")
        for item in result["trend"] or []:
            if not str(start) <= item["date"] <= str(closed_end):
                raise RuntimeError("Unexpected date in historical usage")
            emit("usage", **{k: item[k] for k in ("date", "user_id", "actual_cost", "requests")})
    day = start
    while day <= end:
        params = dict(start_date=day, end_date=day, timezone="Asia/Shanghai")
        if day == current:
            totals = get("sub2", "dashboard/users-ranking", **params, limit=50)
            if totals["start_date"] != str(day) or totals["end_date"] != str(day):
                raise RuntimeError("Wrong ranking day")
            for item in totals["ranking"] or []:
                emit(
                    "usage",
                    date=str(day),
                    **{k: item[k] for k in ("user_id", "actual_cost", "requests")},
                )
            stats = get("sub2", "usage/stats", **params, nocache="true")
        else:
            stats = totals = get("sub2", "usage/stats", **params, nocache="true")
        emit(
            "stats",
            day=str(day),
            requests=totals["total_requests"],
            actual=totals["total_actual_cost"],
            account=stats.get("total_account_cost"),
            account_requests=stats["total_requests"],
        )
        day += timedelta(days=1)
        time.sleep(0.18)
    return records
