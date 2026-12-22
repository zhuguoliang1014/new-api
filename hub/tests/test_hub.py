import hashlib
import hmac
import io
import json
import os
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta
from decimal import Decimal
from urllib.parse import parse_qs, urlparse

import pytest
from sqlalchemy import inspect, select
from sqlalchemy.engine import make_url
from sqlalchemy.orm import Session

from aiproxy_hub import sources
from aiproxy_hub.accounting import CN, new_days, sub_days, today, usage_summary
from aiproxy_hub.app import create_app
from aiproxy_hub.ledger import (
    Conflict,
    accept_payment,
    adjust,
    book,
    cash,
    import_legacy,
    ledger,
    money,
    validate_payment,
)
from aiproxy_hub.storage import Base, Entry, database, writing
from aiproxy_hub.sync import reconcile, refresh, store_days

DAY = today() - timedelta(days=1)
D = str(DAY)
STAMP = int(datetime.fromisoformat(D + "T00:00:00").replace(tzinfo=CN).timestamp())
KEYS = {"newapi": "x" * 32, "sub2": "y" * 32}
HOST = "https://hub.aiproxycode.com"
BASE = {"X-Hub-Client": "0102"}
WRITE = {**BASE, "Origin": HOST, "X-Hub-Action": "ledger"}
EVENT = dict(
    order_id="ref-1",
    provider_trade_no="receipt-1",
    user_id=7,
    amount_cents=1234,
    currency="CNY",
    paid_at=STAMP,
    business="topup",
    method="alipay",
)
GRANT = dict(
    grant_id=5,
    user_id=7,
    verified="receipt",
    source="hupijiao",
    paid="24",
    amount_total=55_000_000,
    reset="never",
)
PLAN = dict(
    day=D, user_id=7, name="User", sid=5, quota="1000000", requests=4, allowance=55_000_000, grp="vip"
)
WALLET = dict(PLAN, sid=None, quota="500000", grp="normal")
SUB = [
    dict(record="role", user_id=1, role="admin"),
    dict(record="role", user_id=7, role="user"),
    dict(record="usage", user_id=7, date=D, requests=3, actual_cost="1.1234567891"),
    dict(record="usage", user_id=1, date=D, requests=5, actual_cost="9.2"),
    dict(record="stats", day=D, requests=8, actual="10.3234567891", account="3.41"),
]


@pytest.fixture(params=["sqlite", "HUB_TEST_MYSQL", "HUB_TEST_PG"])
def db(request, tmp_path):
    if request.param == "sqlite":
        url = "sqlite:///" + str(tmp_path / "test.db")
    else:
        url = os.getenv(request.param)
        if not url:
            pytest.skip("optional isolated database")
        target = make_url(url)
        assert target.host in {"127.0.0.1", "localhost"} and target.database.startswith(
            "aiproxy_hub_matrix_"
        )
    engine = database(url)
    assert {"hub_audit", "hub_ledger", "hub_snapshots"} <= set(inspect(engine).get_table_names())
    with Session(engine) as session:
        assert session.scalar(select(Entry)) is None, "Use an empty disposable test database"
    try:
        yield engine
    finally:
        Base.metadata.drop_all(engine)
        engine.dispose()


def incoming(client, source="newapi", payload=EVENT, age=0, key=None):
    raw = json.dumps(payload, separators=(",", ":")).encode()
    stamp = str(int(time.time()) - age)
    sig = hmac.new(
        (key or KEYS[source]).encode(), stamp.encode() + b"\n" + raw, hashlib.sha256
    ).hexdigest()
    prefix = "X-NewAPI-" if source == "newapi" else "X-Sub2-"
    return client.post(
        "/api/callbacks/" + source,
        data=raw,
        content_type="application/json",
        base_url=HOST,
        headers={prefix + "Timestamp": stamp, prefix + "Signature": sig},
    )


def test_callbacks_authorization_and_ledger(db):
    app = create_app(db, KEYS, operators={"0102": "finance"})
    client = app.test_client()
    assert client.get("/api/report", base_url=HOST).status_code == 403
    assert client.get("/", base_url=HOST, headers={"X-Hub-Client": "0001"}).status_code == 403
    assert client.get("/", base_url=HOST, headers=BASE).status_code == 200
    assert client.get("/", base_url="https://other.invalid", headers=BASE).status_code == 403
    assert client.post("/api/entries", base_url=HOST, headers=BASE, json={}).status_code == 403
    assert (
        client.post(
            "/api/entries", base_url=HOST, headers={**WRITE, "Origin": "https://other.invalid"}, json={}
        ).status_code
        == 403
    )
    assert incoming(client, age=301).status_code == 401
    assert incoming(client, age=-360).status_code == 401
    assert incoming(client, key=KEYS["sub2"]).status_code == 401
    assert incoming(client, payload=dict(EVENT, user_id=True)).status_code == 400
    assert incoming(client).json["data"]["added"]
    assert not incoming(client).json["data"]["added"]
    assert incoming(client, payload=dict(EVENT, amount_cents=1)).status_code == 409
    assert incoming(client, payload=dict(EVENT, order_id="collision")).status_code == 409
    assert incoming(client, source="sub2").json["data"]["added"]
    assert (
        incoming(
            client,
            source="sub2",
            payload=dict(
                EVENT,
                order_id="coin",
                provider_trade_no="tx",
                currency="USDT",
                wallet_amount="3.000002",
                amount_cents=0,
            ),
        ).status_code
        == 200
    )

    def report():
        return client.get("/api/report?from=" + D + "&to=" + D, base_url=HOST, headers=BASE).json

    r = report()
    assert r["totals"]["revenue"] is None and r["cash"]["gross"] == 2468 and r["cash"]["net"] is None
    assert r["cash"]["coins"]["USDT"]["income"] == "3.000002"

    def post(path, body):
        return client.post(path, base_url=HOST, headers=WRITE, json=body)

    for row in r["entries"]:
        if row["currency"] != "CNY":
            continue
        key = "/api/entries/" + row["key"]
        data = dict(revision=row["revision"], reason="verified", action="reconcile", fee="0.03")
        assert post(key, dict(data, action="void")).status_code == 409
        assert post(key, data).status_code == 200
        assert post(key, data).status_code == 409
        assert len(client.get(key + "/history", base_url=HOST, headers=BASE).json["changes"]) == 2
    assert report()["cash"]["net"] == 2462
    expense = dict(
        kind="expense",
        id=str(uuid.uuid4()),
        day=D,
        amount="3.01",
        category="server",
        payer="国良",
        note="hosting",
    )
    key = post("/api/entries", expense).json["key"]
    assert post("/api/entries", expense).json["key"] == key
    assert post("/api/entries", dict(expense, amount="2")).status_code == 409
    assert report()["cash"]["balance"] == 2161
    assert (
        post("/api/entries/" + key, dict(revision=1, reason="correction", action="void")).status_code
        == 200
    )
    assert report()["cash"]["balance"] == 2462
    assert (
        post(
            "/api/entries", dict(expense, id=str(uuid.uuid4()), currency="USDT", amount="1.0023")
        ).status_code
        == 200
    )
    assert report()["cash"]["coins"]["USDT"]["expense"] == "1.0023"
    assert report()["cash"]["balance"] == 2462
    second = database(db.url)
    with Session(second) as session:
        assert len(ledger(session, D, D)) == 5
    second.dispose()


def test_concurrent_and_refund_limits(db):
    with ThreadPoolExecutor(max_workers=5) as pool:
        assert sum(pool.map(lambda _: accept_payment(db, "newapi", EVENT), range(10))) == 1
    with writing(db) as s:
        key = s.scalar(select(Entry)).key
        data = dict(
            id=str(uuid.uuid4()),
            kind="customer_refund",
            day=D,
            amount="12.33",
            note="return",
            related_key=key,
        )
        book(s, data, "owner")
    with pytest.raises(Conflict), writing(db) as s:
        book(s, dict(data, id=str(uuid.uuid4()), amount="0.02"), "owner")
    with pytest.raises(Conflict), writing(db) as s:
        book(s, dict(data, id=str(uuid.uuid4()), kind="fee_refund", amount="0.01"), "owner")
    with writing(db) as s:
        adjust(s, key, dict(reason="fee", action="reconcile", fee="0.02", revision=1), "owner")
        book(s, dict(data, id=str(uuid.uuid4()), kind="fee_refund", amount="0.01"), "owner")
    with Session(db) as s:
        assert cash(ledger(s, D, D))["balance"] == 0


def test_import_and_reconcile(db):
    old = dict(
        record="ledger",
        id=9,
        day=D,
        month=D[:7],
        source_ref=EVENT["order_id"],
        source="payment",
        business="topup",
        fee_cents=7,
        fee_confirmed=False,
        amount_cents=1234,
        user_id=7,
        category="",
        payer="",
        counterparty="",
        note="",
        version=1,
        voided=False,
        kind="income",
        currency="CNY",
        wallet_amount="",
        method="alipay",
        related_id=0,
    )
    records = [
        old,
        dict(old, id=10, day="", source="historical", source_ref="", kind="historical_income"),
        dict(EVENT, record="order"),
    ]
    assert reconcile(db, records, [], True) == dict(added=0, review=0, imported=2, matched=1)
    assert reconcile(db, records, [], True)["imported"] == 0
    assert reconcile(db, [dict(EVENT, record="order", amount_cents=99)], [])["review"] == 1
    with pytest.raises(Conflict):
        import_legacy(db, [dict(old, fee_confirmed=True, version=2, amount_cents=1)])
    assert not accept_payment(db, "newapi", EVENT)
    sub = dict(
        record="order",
        user_id=7,
        payment_type="alipay",
        provider_key="hupijiao",
        out_trade_no="sub-topup",
        order_type="balance",
        payment_trade_no="subpay",
        currency="CNY",
        pay_amount="65.17",
        paid_at=D + "T00:00:00+08:00",
        status="COMPLETED",
    )
    assert reconcile(db, [], [sub])["added"] == 1
    assert reconcile(db, [], [sub])["matched"] == 1
    assert reconcile(db, [], [dict(sub, provider_key="bepusdt")])["review"] == 1
    with Session(db) as s:
        rows = ledger(s, D, D)
        assert len(rows) == 3 and cash(rows)["net"] is None
    import_legacy(db, [dict(record="period", month=D[:7])])
    with pytest.raises(Conflict):
        accept_payment(db, "newapi", dict(EVENT, order_id="another", provider_trade_no="another"))


def test_proof_mismatch_and_rounding():
    new = new_days([{"unit": 500000}, GRANT, PLAN, WALLET], DAY, DAY)[D]
    sub = sub_days(SUB, DAY, DAY)[D]
    report = usage_summary(new, sub)
    assert report["revenue"] == "2.559820425464" and report["requests"] == 11
    assert report["internal"] == "9.200000000000" and Decimal(report["account"]) == Decimal("3.41")
    for change in [
        dict(user_id=2),
        dict(verified="", price="900"),
        dict(paid="0"),
        dict(amount_total=65),
        dict(reset="daily"),
    ]:
        rows = new_days([{"unit": 1}, dict(GRANT, **change), PLAN], DAY, DAY)[D]
        assert usage_summary(rows, sub)["revenue"] is None
    assert (
        usage_summary(new_days([{"unit": 1}, GRANT, dict(PLAN, allowance=0)], DAY, DAY)[D], sub)[
            "revenue"
        ]
        is None
    )
    assert (
        usage_summary(
            new_days(
                [{"unit": 1}, dict(GRANT, source="admin", verified="gift", paid="0"), PLAN], DAY, DAY
            )[D],
            sub,
        )["revenue"]
        == "1.123456789100"
    )
    for changes in [dict(requests=9), dict(actual="10.3234567892")]:
        mismatch = sub_days([*SUB[:-1], dict(SUB[-1], **changes)], DAY, DAY)[D]
        r = usage_summary(new, mismatch)
        assert r["revenue"] is None and r["direct"] is None and r["known"] == r["newapi"]
    assert usage_summary(new, sub_days([SUB[0], *SUB[2:]], DAY, DAY)[D])["revenue"] is None
    with pytest.raises(ValueError):
        sub_days(SUB[1:], DAY, DAY)
    assert usage_summary(new, None)["revenue"] is None
    assert usage_summary(None, None)["known"] is None
    with pytest.raises(ValueError):
        money("1.001")
    for field in (
        dict(method="balance"),
        dict(user_id=0),
        dict(currency="USDT"),
        dict(amount_cents=-1),
        dict(paid_at=1),
    ):
        with pytest.raises(ValueError):
            validate_payment("newapi", dict(EVENT, **field))


def test_authenticated_http_contract_and_failed_refresh(monkeypatch, tmp_path):
    db = database("sqlite:///" + str(tmp_path / "store.sqlite"))
    monkeypatch.setenv("HUB_HOME", str(tmp_path))
    for source, key in KEYS.items():
        file = tmp_path / (source + ".token")
        file.write_text(key)
        file.chmod(0o600)
    monkeypatch.setattr(sources.time, "sleep", lambda _: None)
    paths = []

    class Transport:
        def open(self, req, timeout):
            url = urlparse(req.full_url)
            params = parse_qs(url.query)
            paths.append(url.path)
            assert req.get_method() == "GET" and url.scheme == "https" and timeout > 0
            assert all(key not in req.full_url for key in KEYS.values())
            if url.hostname == "aiproxycode.com":
                assert req.get_header("Authorization") == "Bearer " + KEYS["newapi"]
                if url.path.endswith("/usage"):
                    assert params == {"from": [D], "to": [D]}
                    data = {"unit": "500000", "grants": [GRANT], "usage": [WALLET, PLAN]}
                elif url.path.endswith("/payments"):
                    data = [EVENT]
                elif url.path.endswith("/report"):
                    data = dict(categories=[], periods=[], rules=[])
                else:
                    data = dict(items=[], total=0)
                body = dict(success=True, data=data)
            else:
                assert (
                    url.hostname == "sub2api.aiproxycode.com"
                    and req.get_header("X-api-key") == KEYS["sub2"]
                )
                if url.path.endswith("users-trend"):
                    assert params["timezone"] == ["Asia/Shanghai"] and params["metric"] == [
                        "actual_cost"
                    ]
                    data = dict(start_date=D, end_date=D, trend=SUB[2:4])
                elif url.path.endswith("/users"):
                    page = int(params["page"][0])
                    data = dict(
                        page=page,
                        total=2,
                        items=[dict(id=1, role="admin") if page == 1 else dict(id=7, role="user")],
                    )
                elif url.path.endswith("usage/stats"):
                    data = dict(
                        total_requests=8, total_actual_cost=10.3234567891, total_account_cost=3.41
                    )
                elif url.path.endswith("payment/orders"):
                    data = dict(total=0, items=[])
                else:
                    data = {}
                body = dict(code=0, data=data)
            return io.BytesIO(json.dumps(body).encode())

    monkeypatch.setattr(sources, "build_opener", lambda redirect: Transport())
    refresh(db, DAY, DAY)
    events = sources.new_finance(legacy=True, start=DAY)
    assert reconcile(db, events, sources.sub2(), legacy=True)["added"] == 1
    assert paths.count("/api/v1/admin/users") == 2
    assert sources.NoRedirect().redirect_request(None, None, None, None, None, None) is None
    (tmp_path / "newapi.token").chmod(0o644)
    with pytest.raises(RuntimeError):
        refresh(db, DAY, DAY)
    client = create_app(db, KEYS, port=7421).test_client()
    assert (
        client.get(
            "/api/report", base_url="http://127.0.0.1:7421", headers={"X-Forwarded-For": "localhost"}
        ).status_code
        == 403
    )
    url = "/api/report?from=" + D + "&to=" + D
    r = client.get(url, base_url="http://127.0.0.1:7421").json
    assert r["totals"]["revenue"] == "2.559820425464"
    assert r["days"][0]["cash"]["gross"] == 1234
    with pytest.raises(ValueError):
        store_days(db, "newapi", {D: {"unit": 1, "rows": []}})
    assert Decimal(
        client.get(url, base_url="http://127.0.0.1:7421").json["totals"]["revenue"]
    ) == Decimal("2.559820425464")
    db.dispose()


def test_period_precision_and_snapshot_boundaries(tmp_path):
    db = database("sqlite:///" + str(tmp_path / "day.sqlite"))
    app = create_app(db, KEYS, port=7421)
    client = app.test_client()

    def report():
        return client.get("/api/report?from=" + D + "&to=" + D, base_url="http://127.0.0.1:7421").json

    grant = dict(GRANT, paid="1", amount_total=3)
    rows = [dict(PLAN, grp=str(i), quota="1", allowance=3) for i in range(3)]
    verified = new_days([{"unit": 500000}, grant, *rows], DAY, DAY)
    store_days(db, "newapi", verified, captured=STAMP + 86000)
    store_days(db, "sub2", sub_days(SUB, DAY, DAY))
    assert report()["days"][0]["missing"] == ["partial"]
    assert report()["totals"]["revenue"] is None
    store_days(db, "newapi", verified)
    accept_payment(db, "newapi", EVENT)
    doc = report()
    assert doc["totals"]["plan"] == "1.000000000000"
    assert doc["totals"]["revenue"] == "2.123456789100"
    assert len(doc["users"]) == 3
    assert next(u["paid"] for u in doc["users"] if u["source"] == "newapi") == 1234
    changed = [SUB[0], dict(SUB[1], role="admin"), *SUB[2:]]
    store_days(db, "sub2", sub_days(changed, DAY, DAY))
    assert report()["days"][0]["missing"] == ["role_change"]
    assert report()["totals"]["revenue"] is None
    db.dispose()


def test_original_crypto_and_separate_source_failure(tmp_path, monkeypatch):
    from aiproxy_hub.sync import poll_orders

    db = database("sqlite:///" + str(tmp_path / "original.sqlite"))
    receipt = dict(
        EVENT, currency="USDT", amount_cents=0, wallet_amount="9.0037", provider_trade_no="hash"
    )
    order = dict(
        record="order",
        provider_key="bepusdt",
        hub_receipt=receipt,
        pay_amount="67",
        out_trade_no=receipt["order_id"],
        user_id=receipt["user_id"],
    )

    def unavailable():
        raise TimeoutError()

    monkeypatch.setattr(sources, "new_finance", unavailable)
    monkeypatch.setattr(sources, "sub2", lambda: [order])
    poll_orders(db)
    assert not accept_payment(db, "sub2", receipt)
    assert reconcile(db, [], [dict(order, user_id=57)])["review"] == 1
    with Session(db) as s:
        report = cash(ledger(s, D, D))
        assert report["gross"] == 0 and report["coins"]["USDT"]["income"] == "9.0037"
    db.dispose()


def test_missing_statement_needs_matching_amount_and_is_reversible(db):
    # The payment can precede the usage interval. A missing transaction amount is never inferred.
    order = dict(EVENT, record="order", business="subscription", review=True, paid_at=STAMP - 86400)
    reconcile(db, [order], [])
    grant = dict(GRANT, reason="provider_amount", verified="", paid="", pending_order=order["order_id"])
    store_days(db, "newapi", new_days([{"unit": "500000"}, grant, PLAN], DAY, DAY))
    store_days(db, "sub2", sub_days(SUB, DAY, DAY))
    client = create_app(db, KEYS, operators={"0102": "finance"}).test_client()

    def report():
        return client.get("/api/report?from=" + D + "&to=" + D, base_url=HOST, headers=BASE).json

    assert report()["totals"]["revenue"] is None and report()["orders"]["review"] == 1
    with Session(db) as session:
        entry = session.scalar(select(Entry))
        key = entry.key
        version = entry.revision
    data = dict(
        reason="checked against payment statement",
        revision=version,
        action="confirm_receipt",
        statement_ref="payment-document-7",
        amount="12.35",
    )
    with pytest.raises(Conflict), writing(db) as session:
        adjust(session, key, data, "operator")
    with writing(db) as session:
        adjust(session, key, dict(data, amount="12.34"), "operator")
    assert report()["orders"]["review"] == 0 and report()["usage"][0]["proof"] == "statement"
    assert report()["totals"]["revenue"] == "1.347820425464"
    assert report()["cash"]["gross"] == 0
    with writing(db) as session:
        adjust(session, key, dict(data, action="revoke_receipt", revision=version + 1), "operator")
    assert report()["orders"]["review"] == 1 and report()["totals"]["revenue"] is None


def test_browser_operator_session(tmp_path, monkeypatch):
    from werkzeug.security import generate_password_hash

    from aiproxy_hub import login

    db = database("sqlite:///" + str(tmp_path / "session.db"))
    password = uuid.uuid4().hex
    digest = generate_password_hash(password, method="scrypt:131072:8:1")
    with pytest.raises(ValueError):
        create_app(db, KEYS, operators=BASE, password_hash=digest)
    app = create_app(db, KEYS, password_hash=digest)
    client = app.test_client()
    assert b"/login" in client.get("/", base_url=HOST).data
    assert client.get("/api/report", base_url=HOST, headers=BASE).status_code == 401
    assert incoming(client).status_code == 200
    args = dict(base_url=HOST, data=dict(username="admin", password=password))
    assert client.post("/login", **args).status_code == 403
    assert client.post("/login", headers={"Origin": "https://other.invalid"}, **args).status_code == 403
    args["headers"] = {"Origin": HOST}
    assert (
        client.post("/login", **dict(args, data=dict(username="admin", password="no"))).status_code
        == 401
    )
    response = client.post("/login", **args)
    assert response.status_code == 303
    assert all(x in response.headers["Set-Cookie"] for x in ["Secure", "HttpOnly", "SameSite=Strict"])
    assert client.get("/api/report", base_url=HOST).json["operator"] == "admin"
    old = client.get_cookie(login.COOKIE, domain="hub.aiproxycode.com").value
    assert client.post("/api/logout", base_url=HOST, json={}).status_code == 403
    assert client.post("/api/logout", base_url=HOST, headers=WRITE, json={}).status_code == 200
    client.set_cookie(login.COOKIE, old, domain="hub.aiproxycode.com")
    assert client.get("/api/report", base_url=HOST).status_code == 401
    assert client.post("/login", **args).status_code == 303
    clock = time.monotonic()
    monkeypatch.setattr(login.time, "monotonic", lambda: clock + login.IDLE + 1)
    assert client.get("/api/report", base_url=HOST).status_code == 401
    assert client.post("/login", **args).status_code == 303
    for _ in range(16):
        clock += login.IDLE - 1
        assert client.get("/", base_url=HOST).status_code == 200
    clock += 30
    assert client.get("/api/report", base_url=HOST).status_code == 401


def test_live_usage_uses_one_snapshot_and_rejects_truncation(monkeypatch):
    day = today()
    rank = [
        dict(user_id=1, actual_cost=Decimal("2.001"), requests=2),
        dict(user_id=7, actual_cost=Decimal("3.01"), requests=1),
    ]

    def api(src, path, **kwargs):
        assert src == "sub2"
        if path == "dashboard/stats":
            return {}
        if path == "users":
            return {"total": 2, "items": [dict(id=1, role="admin"), dict(id=7, role="user")]}
        if path == "dashboard/users-ranking":
            return dict(
                start_date=str(day),
                end_date=str(day),
                ranking=rank,
                total_requests=3,
                total_actual_cost=Decimal("5.011"),
            )
        assert path == "usage/stats" and kwargs["nocache"] == "true"
        return dict(
            total_requests=4, total_actual_cost=Decimal("9.011"), total_account_cost=Decimal("0.5")
        )

    monkeypatch.setattr(sources, "get", api)
    monkeypatch.setattr(sources.time, "sleep", lambda _: None)

    def snapshot():
        return sub_days(sources.sub2(day, day, payments=False), day, day)[str(day)]

    record = snapshot()
    assert record["matched"] and record["requests"] == 3 and record["account_requests"] == 4
    assert Decimal(usage_summary(None, record)["direct"]) == Decimal("3.01")
    rank.pop()
    assert not snapshot()["matched"]
    rank.append(dict(user_id=1, actual_cost=Decimal("3.01"), requests=1))
    assert not snapshot()["matched"]
