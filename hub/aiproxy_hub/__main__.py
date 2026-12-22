import argparse
import json
import os
import secrets
import time
from datetime import date, timedelta
from pathlib import Path

from waitress import serve

from .accounting import today
from .app import create_app
from .sources import new_finance, secret, sub2
from .storage import database
from .sync import poll_orders, reconcile, refresh


def main():
    os.umask(0o077)
    cli = argparse.ArgumentParser()
    tasks = cli.add_subparsers(dest="task", required=True)
    local = tasks.add_parser("preview")
    local.add_argument("--port", type=int, default=7421)
    web = tasks.add_parser("serve")
    web.add_argument("--socket", default="/run/aiproxy-hub/hub.sock")
    orders = tasks.add_parser("reconcile")
    orders.add_argument("--legacy", action="store_true")
    sync = tasks.add_parser("sync")
    sync.add_argument("--start", type=date.fromisoformat, default=today() - timedelta(days=1))
    sync.add_argument("--end", type=date.fromisoformat, default=today())
    tasks.add_parser("watch")
    args = cli.parse_args()
    engine = database()
    if args.task == "sync":
        refresh(engine, args.start, args.end)
    elif args.task == "watch":
        last_close = None
        while True:
            day = today()
            try:
                refresh(engine, day - timedelta(days=1) if day != last_close else day, day)
                last_close = day
            except RuntimeError:
                print("Previous snapshots retained for failed sources", flush=True)
            try:
                poll_orders(engine)
            except Exception as exc:
                print("Order reconciliation failed", type(exc).__name__, flush=True)
            time.sleep(300)
    elif args.task == "reconcile":
        print(reconcile(engine, new_finance(legacy=args.legacy), sub2(), args.legacy))
    elif args.task == "preview":
        # Local preview never accepts a production callback.
        keys = {s: secrets.token_hex(32) for s in ("newapi", "sub2")}
        serve(
            create_app(engine, keys, port=args.port),
            host="127.0.0.1",
            port=args.port,
            max_request_body_size=16384,
        )
    else:
        folder = Path(os.environ["HUB_HOME"])
        keys = {s: secret(folder / (s + ".key")) for s in ("newapi", "sub2")}
        if os.getenv("HUB_AUTH") == "password":
            app = create_app(engine, keys, password_hash=secret(folder / "admin.hash"))
        else:
            app = create_app(engine, keys, operators=json.loads((folder / "operators.json").read_text()))
        serve(app, unix_socket=args.socket, unix_socket_perms="660", max_request_body_size=16384)


if __name__ == "__main__":
    main()
