"""Single-process server-side sessions for the standalone browser deployment."""

import secrets
import time
from collections import deque
from threading import Lock

from flask import abort, redirect, render_template, request
from werkzeug.security import check_password_hash

COOKIE = "__Host-hub"
IDLE = 30 * 60
LIFETIME = 8 * 3600


def install_login(app, origin, password_hash):
    if not password_hash.startswith("scrypt:131072:8:1$"):
        raise ValueError("Invalid administrator password configuration")
    sessions = {}
    attempts = deque()
    lock = Lock()

    def current():
        now = time.monotonic()
        token = request.cookies.get(COOKIE)
        with lock:
            if token in sessions:
                created, used = sessions[token]
                if now - created < LIFETIME and now - used < IDLE:
                    sessions[token] = (created, now)
                    return "admin"
                del sessions[token]
        return None

    @app.post("/login")
    def sign_in():
        if (
            request.headers.get("Origin") != origin
            or request.mimetype != "application/x-www-form-urlencoded"
            or request.headers.get("Sec-Fetch-Site") not in (None, "same-origin")
        ):
            abort(403)
        now = time.monotonic()
        with lock:
            while attempts and now - attempts[0] >= 60:
                attempts.popleft()
            if len(attempts) >= 8:
                return render_template("login.html", error="尝试次数过多，请稍后再试。"), 429
            attempts.append(now)
        password = request.form.get("password", "")
        if (
            len(password) > 256
            or not check_password_hash(password_hash, password)
            or request.form.get("username") != "admin"
        ):
            app.logger.warning("Hub operator authentication failed")
            return render_template("login.html", error="账号或密码有误，请重新输入。"), 401
        token = secrets.token_urlsafe(32)
        with lock:
            sessions.pop(request.cookies.get(COOKIE), None)
            for old, (born, last) in list(sessions.items()):
                if now - born >= LIFETIME or now - last >= IDLE:
                    del sessions[old]
            if len(sessions) >= 16:
                del sessions[next(iter(sessions))]
            sessions[token] = (now, now)
        response = redirect("/", 303)
        response.set_cookie(COOKIE, token, secure=True, httponly=True, samesite="Strict", path="/")
        app.logger.info("Hub admin logged in")
        return response

    @app.post("/api/logout")
    def sign_out():
        with lock:
            sessions.pop(request.cookies.get(COOKIE), None)
        response = app.json.response(success=True)
        response.delete_cookie(COOKIE, secure=True, httponly=True, samesite="Strict", path="/")
        app.logger.info("Hub admin logged out")
        return response

    return current
