"""Finish provider sign-ins with 2FA in a real panel's embedded UI, on loopback only.

The provider is the few lines of HTTP below: it vouches for one identity and asks nothing.
The rest is real: the login dialog, the callback, the cookies, the code page and the session.
"""

import argparse
import base64
from contextlib import closing
import hmac
from http.cookiejar import CookieJar
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import secrets
import socket
import sqlite3
import struct
import subprocess
import tempfile
import threading
import time
from urllib.error import URLError
from urllib.parse import parse_qs, urlencode, urlsplit
from urllib.request import HTTPCookieProcessor, ProxyHandler, Request, build_opener

from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[1]
LOCALES = [("en-US", "en"), ("zh-CN", "zh_CN"), ("zh-TW", "zh_TW"), ("ja-JP", "ja_JP"), ("id-ID", "id_ID")]
STRINGS = {code: json.loads((ROOT / f"src/i18n/locales/{code}.json").read_text(encoding="utf-8")) for _, code in LOCALES}
SECRET = base64.b32encode(secrets.token_bytes(20)).decode()


def totp(offset=0):
    digest = hmac.new(base64.b32decode(SECRET), struct.pack(">Q", int(time.time()) // 30 + offset), "sha1").digest()
    start = digest[-1] & 15
    return f"{(struct.unpack('>I', digest[start:start + 4])[0] & 0x7FFFFFFF) % 1_000_000:06d}"


def wrong_codes(count):
    near = {totp(offset) for offset in range(-3, 5)}
    return [code for code in (f"{number:06d}" for number in range(count + len(near))) if code not in near][:count]


class Provider(BaseHTTPRequestHandler):
    def do_GET(self):
        url = urlsplit(self.path)
        if url.path == "/authorize":
            query = parse_qs(url.query)
            self.send_response(302)
            self.send_header("Location", query["redirect_uri"][0] + "?" + urlencode({"code": "code", "state": query["state"][0]}))
            self.end_headers()
        else:
            self.reply({"id": "e2e-user"})

    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"]))
        self.reply({"access_token": "token"})

    def reply(self, body):
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(body).encode())

    def log_message(self, *args):
        pass


def run(binary, screenshots):
    os.umask(0o077)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    origin = f"http://127.0.0.1:{port}"
    code_page = origin + "/admin/oauth-2fa"
    admin = build_opener(ProxyHandler({}), HTTPCookieProcessor(CookieJar()))
    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    process = None

    def call(path, body=None):
        request = Request(origin + path, headers={"Content-Type": "application/json"},
                          data=None if body is None else json.dumps(body).encode())
        with admin.open(request, timeout=15) as response:
            return json.load(response)

    def stop():
        if process is not None and process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=20)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)

    with tempfile.TemporaryDirectory(prefix="nekomari-oauth-2fa-") as temp:
        scratch = Path(temp)

        def start(path):
            nonlocal process
            with (scratch / "panel.log").open("ab") as log:
                process = subprocess.Popen([str(binary), "server", "--listen", f"127.0.0.1:{port}"], cwd=scratch,
                                           env={**os.environ, "HOME": str(scratch), "TZ": "UTC"},
                                           stdout=log, stderr=subprocess.STDOUT)
            ready(path)

        def ready(path):
            deadline = time.monotonic() + 40
            while time.monotonic() < deadline:
                assert process.poll() is None, "synthetic panel exited"
                try:
                    if call(path)["status"] == "success":
                        return
                except (URLError, TimeoutError, ConnectionError):
                    time.sleep(0.1)
            raise TimeoutError("synthetic panel did not start")

        def set_factor(secret):
            with closing(sqlite3.connect(scratch / "data/komari.db", timeout=10)) as db, db:
                assert db.execute("UPDATE users SET two_factor = ?", (secret,)).rowcount == 1

        try:
            start("/api/install/status")
            username, password = "oauth-2fa", "Oauth-2fa1-" + secrets.token_urlsafe(24)
            assert call("/api/install/complete", {"username": username, "password": password,
                        "sitename": "Isolated sign-in", "metric_dsn": "./data/metrics.db"})["status"] == "success"
            ready("/api/version")
            assert call("/api/login", {"username": username, "password": password})["status"] == "success"
            idp = f"http://127.0.0.1:{provider.server_port}"
            assert call("/api/admin/settings/oidc", {"name": "generic", "addition": json.dumps({
                "client_id": "client", "client_secret": "secret", "scope": "openid", "user_id_field": "id",
                "auth_url": idp + "/authorize", "token_url": idp + "/token", "user_info_url": idp + "/user"})})["status"] == "success"
            assert call("/api/admin/settings/", {"o_auth_enabled": True, "o_auth_provider": "generic", "private_site": True,
                "eula_accepted": True, "geo_ip_enabled": False, "login_notification": False,
                "notification_enabled": False})["status"] == "success"
            # A running panel switches providers in the background; a start loads the saved one first.
            stop()
            set_factor(SECRET)
            start("/api/version")

            # Password sign-in and binding ask for the same factor, and neither gets the code page.
            assert call("/api/login", {"username": username, "password": password, "2fa_code": totp()})["status"] == "success"
            with admin.open(origin + "/api/admin/oauth2/bind?2fa_code=" + totp(), timeout=15) as response:
                assert response.url == origin + "/admin/dashboard", response.url
            assert call("/api/me")["sso_id"] == "generic_e2e-user"
            print("PASS: password sign-in with 2FA, and binding of an account with 2FA")

            with sync_playwright() as pw:
                browser = pw.chromium.launch(headless=True)
                try:
                    en = STRINGS["en"]
                    login, errors = en["login"], en["server_errors"]
                    context = browser.new_context(locale="en-US", viewport={"width": 1280, "height": 900}, service_workers="block")
                    page = context.new_page()
                    failures, urls = [], []
                    page.on("pageerror", lambda error: failures.append(str(error)))
                    page.on("request", lambda request: urls.append(request.url))
                    page.route("**/*", lambda route: route.continue_()
                               if route.request.url.startswith((origin + "/", idp + "/")) else route.abort())
                    page.clock.install()
                    field = page.get_by_label(login["two_factor"])
                    submit = page.get_by_role("button", name=login["title"], exact=True)
                    back = page.get_by_role("link", name=login["back"])

                    def cookies():
                        return {cookie["name"]: cookie for cookie in context.cookies([origin + "/api/oauth/2fa"])}

                    def sign_in(landing):
                        page.goto(origin + "/admin/dashboard")
                        page.get_by_role("button", name=login["login_with"].replace("{{provider}}", "OAuth")).click()
                        page.wait_for_url(landing)

                    def signed_in():
                        expect(page.locator('a[href="/admin/servers"]').first).to_be_visible()
                        return context.request.get(origin + "/api/me").json()["logged_in"]

                    sign_in(code_page)
                    expect(field).to_be_focused()
                    expect(submit).to_be_disabled()
                    challenge = cookies()["oauth_2fa"]
                    assert (challenge["httpOnly"], challenge["sameSite"], challenge["path"]) == (True, "Lax", "/api/oauth/2fa"), challenge
                    assert 0 < challenge["expires"] - time.time() <= 300
                    assert "session_token" not in cookies() and "oauth_2fa" not in page.evaluate("document.cookie")
                    assert context.request.get(origin + "/api/me").json()["logged_in"] is False
                    if screenshots:
                        page.screenshot(path=str(screenshots / "code-en.png"))
                    field.fill(wrong_codes(1)[0])
                    submit.click()
                    expect(page.get_by_role("alert")).to_have_text(errors["oauth_2fa_invalid"])
                    expect(field).to_be_focused()
                    assert page.evaluate("[document.activeElement.selectionStart, document.activeElement.selectionEnd]") == [0, 6]
                    assert "session_token" not in cookies()
                    if screenshots:
                        page.screenshot(path=str(screenshots / "wrong-en.png"))
                    page.keyboard.type(totp())
                    page.keyboard.press("Enter")
                    page.wait_for_url(origin + "/admin/dashboard")
                    assert signed_in() and "oauth_2fa" not in cookies() and cookies()["session_token"]["httpOnly"]
                    print("PASS: sign-in through the provider, a wrong code, then the right one")

                    page.go_back()
                    assert page.url != code_page, "the code page stayed in the history"
                    page.goto(code_page)
                    expect(page.get_by_text(errors["oauth_2fa_expired"])).to_be_visible()
                    expect(field).to_have_count(0)
                    back.click()
                    page.wait_for_url(origin + "/admin/dashboard")
                    assert signed_in()
                    print("PASS: a finished sign-in cannot be answered again")

                    context.clear_cookies()
                    sign_in(code_page)
                    expect(field).to_be_visible()
                    page.clock.fast_forward(301_000)
                    expect(page.get_by_text(errors["oauth_2fa_expired"])).to_be_visible()
                    expect(field).to_have_count(0)
                    back.click()
                    page.wait_for_url(origin + "/admin/dashboard")
                    expect(page.get_by_label(login["username"])).to_be_visible()
                    print("PASS: the page notices the time limit and leads back to the login dialog")

                    set_factor("")
                    context.clear_cookies()
                    sign_in(origin + "/admin/dashboard")
                    assert signed_in() and "oauth_2fa" not in cookies()
                    set_factor(SECRET)
                    print("PASS: an account without 2FA signs in without the code page")

                    context.clear_cookies()
                    sign_in(code_page)
                    *wrong, last = wrong_codes(5)
                    for code in wrong:
                        field.fill(code)
                        with page.expect_response("**/api/oauth/2fa") as answer:
                            submit.click()
                        assert answer.value.status == 401
                        expect(page.get_by_role("alert")).to_have_text(errors["oauth_2fa_invalid"])
                    field.fill(last)
                    submit.click()
                    expect(page.get_by_text(errors["oauth_2fa_attempts"])).to_be_visible()
                    expect(field).to_have_count(0)
                    assert "oauth_2fa" not in cookies() and "session_token" not in cookies()
                    # Another challenge is no new set of guesses: the login budget is spent.
                    sign_in(code_page)
                    field.fill(totp())
                    submit.click()
                    expect(page.get_by_role("alert")).to_have_text(errors["login_throttled"])
                    expect(field).to_be_visible()
                    assert "session_token" not in cookies()
                    token = cookies()["oauth_2fa"]["value"]
                    print("PASS: wrong codes end the sign-in, and a new one is throttled")

                    assert failures == [], failures
                    assert urls and not any(token in url or challenge["value"] in url for url in urls)
                    context.close()

                    for locale, code in LOCALES:
                        strings = STRINGS[code]
                        for width, appearance in [(1280, "light"), (390, "dark")]:
                            context = browser.new_context(locale=locale, color_scheme=appearance, service_workers="block",
                                                          viewport={"width": width, "height": 800})
                            context.add_init_script(f"localStorage.setItem('language', {json.dumps(locale)})")
                            page = context.new_page()
                            page.goto(code_page)
                            expect(page.get_by_text(strings["server_errors"]["oauth_2fa_expired"])).to_be_visible()
                            expect(page.get_by_role("link", name=strings["login"]["back"])).to_have_attribute("href", "/admin/dashboard")
                            # The form needs no sign-in of its own here; what it does is checked above.
                            page.route("**/api/oauth/2fa", lambda route: route.fulfill(
                                json={"status": "success", "data": {"pending": True, "expires_in": 300, "next": "/admin/dashboard"}}))
                            page.reload()
                            expect(page.get_by_label(strings["login"]["two_factor"])).to_be_visible()
                            expect(page.get_by_text(strings["account"]["2fa_otp_input_prompt"])).to_be_visible()
                            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
                            if screenshots:
                                page.screenshot(path=str(screenshots / f"code-{code}-{width}.png"))
                            context.close()
                    print("PASS: both views in five languages, wide and narrow")
                finally:
                    browser.close()

            logs = call("/api/admin/logs?limit=1000")["data"]["logs"]
            seen = [(entry["msg_type"], entry["message"]) for entry in reversed(logs) if "OAuth" in entry["message"]]
            invalid = ("warn", "OAuth login refused: invalid 2FA code")
            assert seen == [("login", "bound external account (OAuth),sso_id: generic_e2e-user"), invalid,
                            ("login", "logged in (OAuth, 2FA)"), ("login", "logged in (OAuth)"), invalid, invalid, invalid, invalid,
                            ("warn", "OAuth login refused: too many invalid 2FA codes")], seen
            panel_log = (scratch / "panel.log").read_text(encoding="utf-8", errors="replace")
            assert "/api/oauth/2fa" in panel_log and token not in panel_log and challenge["value"] not in panel_log
            print("PASS: the audit log has every outcome, and the server log has no token")
        finally:
            stop()
            provider.shutdown()
            provider.server_close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--panel-binary", type=Path, required=True)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    run(args.panel_binary.resolve(strict=True), args.screenshots)
