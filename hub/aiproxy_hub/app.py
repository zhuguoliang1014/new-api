import hashlib
import hmac
import json
import re
import time
from collections import defaultdict
from datetime import date, datetime, timedelta
from decimal import Decimal, InvalidOperation
from fractions import Fraction

from flask import Flask, abort, g, render_template, request
from sqlalchemy import select
from sqlalchemy.orm import Session
from sqlalchemy.orm.exc import StaleDataError

from .accounting import CN, daily_users, dates, display, today, usage_summary
from .ledger import Conflict, accept_payment, adjust, apply_statements, book, cash, ledger, metadata
from .login import install_login
from .storage import Change, Snapshot, snapshots, writing


def create_app(engine, keys, *, port=None, operators=None, password_hash=None):
    app = Flask(__name__, static_url_path="/assets")
    app.config["MAX_CONTENT_LENGTH"] = 16384
    origin = f"http://127.0.0.1:{port}" if port else "https://hub.aiproxycode.com"
    if (
        set(keys) != {"newapi", "sub2"}
        or min(map(len, keys.values())) < 32
        or keys["newapi"] == keys["sub2"]
    ):
        raise ValueError("Two independent signing keys required")
    if sum(map(bool, (port, operators, password_hash))) != 1:
        raise ValueError("Select one Hub access mode")
    current = install_login(app, origin, password_hash) if password_hash else None

    @app.before_request
    def operator():
        if request.host != origin.split("//")[1]:
            abort(403)
        if request.endpoint == "receive":
            return
        if port:
            if request.remote_addr != "127.0.0.1" or "X-Forwarded-For" in request.headers:
                abort(403)
            g.operator = "local"
        elif current:
            if request.endpoint == "sign_in" or request.path == "/assets/mark.svg":
                return
            g.operator = current()
            if not g.operator:
                if request.endpoint == "index":
                    return render_template("login.html")
                abort(401)
        else:
            serial = request.headers.get("X-Hub-Client", "")
            if not serial or serial not in operators:
                app.logger.warning("Finance access refused")
                abort(403)
            g.operator = operators[serial]
        if (
            request.headers.get("Sec-Fetch-Site") not in (None, "none", "same-origin")
            and request.path != "/"
        ):
            abort(403)
        if request.method != "GET" and request.method != "HEAD":
            if (
                request.headers.get("Origin") != origin
                or request.headers.get("X-Hub-Action") != "ledger"
                or not request.is_json
            ):
                abort(403)

    @app.after_request
    def headers(response):
        response.headers.update(
            {
                "Cache-Control": "no-store",
                "X-Content-Type-Options": "nosniff",
                "Referrer-Policy": "no-referrer",
                "X-Frame-Options": "DENY",
                "Cross-Origin-Resource-Policy": "same-origin",
                "Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'; style-src 'self' 'unsafe-inline'",
            }
        )
        return response

    @app.errorhandler(Conflict)
    @app.errorhandler(StaleDataError)
    def conflict(_):
        return {"success": False, "error": "conflict"}, 409

    @app.errorhandler(ValueError)
    @app.errorhandler(InvalidOperation)
    @app.errorhandler(TypeError)
    @app.errorhandler(KeyError)
    @app.errorhandler(AttributeError)
    def invalid(_):
        return {"success": False, "error": "invalid"}, 400

    @app.get("/")
    def index():
        return app.send_static_file("index.html")

    @app.post("/api/callbacks/<source>")
    def receive(source):
        if source not in keys or not request.is_json:
            abort(400)
        prefix = "X-Sub2-" if source == "sub2" else "X-NewAPI-"
        stamp = request.headers.get(prefix + "Timestamp", "")
        sig = request.headers.get(prefix + "Signature", "")
        raw = request.get_data()
        if (
            not re.fullmatch(r"[0-9]{10}", stamp)
            or abs(int(stamp) - int(time.time())) > 300
            or not re.fullmatch(r"[a-f0-9]{64}", sig)
        ):
            abort(401)
        expected = hmac.new(
            keys[source].encode(), stamp.encode() + b"\n" + raw, hashlib.sha256
        ).hexdigest()
        if not hmac.compare_digest(sig, expected):
            app.logger.warning("Invalid callback signature for %s", source)
            abort(401)
        added = accept_payment(engine, source, request.get_json())
        return {"success": True, "data": {"added": added}}

    @app.get("/api/report")
    def report():
        end = date.fromisoformat(request.args.get("to", str(today())))
        start = date.fromisoformat(request.args.get("from", str(end - timedelta(days=6))))
        keys = list(dates(start, end))
        with Session(engine) as session:
            data = snapshots(session, keys[0], keys[-1])
            entries = ledger(session, keys[0], keys[-1])
            info = metadata(session)
            check = session.get(Snapshot, ("orders", "-"))
            audit_info = dict(json.loads(check.body), at=check.synced_at) if check else None
            apply_statements(session, data, audit_info)
        dated = defaultdict(list)
        for item in entries:
            dated[item["day"]].append(item)
        days = []
        usage = []
        users = []
        cumulative = defaultdict(Fraction)
        now = today()
        for day in keys:
            new, new_at = data.get(("newapi", day), (None, None))
            sub, sub_at = data.get(("sub2", day), (None, None))
            closed_at = int(
                (datetime.fromisoformat(day).replace(tzinfo=CN) + timedelta(days=1)).timestamp()
            )
            incomplete_day = day < str(now) and any(at and at < closed_at for at in (new_at, sub_at))
            summary = usage_summary(new, sub, cumulative)
            if incomplete_day:
                summary["missing"].append("partial")
                summary.update(revenue=None, status="incomplete")
            for source, record in [("newapi", new), ("sub2", sub)]:
                paid = defaultdict(int)
                for entry in dated[day]:
                    if (
                        entry["source"] == source
                        and not entry["voided"]
                        and entry["kind"] == "income"
                        and entry["currency"] == "CNY"
                        and entry["uid"]
                    ):
                        paid[entry["uid"]] += entry["amount_cents"]
                users.extend(
                    daily_users(
                        day,
                        source,
                        record,
                        paid,
                        bool(record and record.get("matched", True) and not incomplete_day),
                    )
                )
                if record:
                    usage.extend(dict(r, source=source, day=day) for r in record["rows"])
            days.append(
                dict(
                    day=day,
                    ongoing=day == str(today()),
                    **summary,
                    cash=cash(dated[day]),
                    new_at=new_at,
                    sub_at=sub_at,
                    admins=(sub or {}).get("admins", []),
                    sub_actual=(sub or {}).get("actual"),
                    sub_requests=(sub or {}).get("requests"),
                    account_requests=(sub or {}).get("account_requests"),
                    unit=(new or {}).get("unit"),
                )
            )
        totals = {}
        for field in ("wallet", "plan", "direct", "internal", "newapi", "known", "revenue", "account"):
            values = [Decimal(r[field]) for r in days if r[field] is not None]
            totals[field] = (
                display(sum(values))
                if values and (field == "known" or len(values) == len(days))
                else None
            )
        cumulative["newapi"] = cumulative["wallet"] + cumulative["plan"]
        cumulative["known"] = cumulative["revenue"] = cumulative["newapi"] + cumulative["direct"]
        for field, value in cumulative.items():
            if totals.get(field) is not None:
                totals[field] = display(value)
        return dict(
            users=users,
            totals=totals,
            today=str(today()),
            days=days,
            usage=usage,
            entries=entries,
            operator=g.operator,
            preview=bool(port),
            can_logout=bool(current),
            cash=cash(r for r in entries if len(r["day"]) == 10),
            monthly=cash(r for r in entries if len(r["day"]) == 7),
            categories=info["categories"],
            locked=info["locked"],
            orders=audit_info,
        )

    @app.post("/api/entries")
    def create():
        with writing(engine) as session:
            key = book(session, request.get_json(), g.operator)
        return {"success": True, "key": key}

    @app.post("/api/entries/<key>")
    def update(key):
        with writing(engine) as session:
            adjust(session, key, request.get_json(), g.operator)
        return {"success": True}

    @app.get("/api/entries/<key>/history")
    def history(key):
        with Session(engine) as session:
            rows = session.scalars(
                select(Change).where(Change.entry_key == key).order_by(Change.id.desc())
            )
            return {
                "changes": [
                    dict(
                        operator=r.operator,
                        action=r.action,
                        at=r.at,
                        reason=json.loads(r.detail).get("reason", ""),
                    )
                    for r in rows
                ]
            }

    return app
