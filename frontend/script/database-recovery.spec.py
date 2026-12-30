"""Reconnect the monitoring database on a real panel's `/database-recovery` page, on loopback only.

A working panel only redirects that path, so once a browser has kept a copy of the dashboard, this one
is started again with a database it cannot reach. At the end it is started once more with old monitoring
data, which opens the migration guide.
React reports a crashed page to the console and not as a page error, so every step also states
what the browser may have complained about.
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
API = "/api/admin/database-recovery"
LOCALES = [("en-US", "en"), ("zh-CN", "zh_CN"), ("zh-TW", "zh_TW"), ("ja-JP", "ja_JP"), ("id-ID", "id_ID")]
STRINGS = {code: json.loads((ROOT / f"src/i18n/locales/{code}.json").read_text(encoding="utf-8")) for _, code in LOCALES}
TOTP_SECRET = base64.b32encode(secrets.token_bytes(20)).decode()


def totp():
    digest = hmac.new(base64.b32decode(TOTP_SECRET), struct.pack(">Q", int(time.time()) // 30), "sha1").digest()
    start = digest[-1] & 15
    return f"{(struct.unpack('>I', digest[start:start + 4])[0] & 0x7FFFFFFF) % 1_000_000:06d}"


class Provider(BaseHTTPRequestHandler):
    """An identity provider that vouches for one account and asks nothing."""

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
    guide_page = origin + "/database-recovery"
    admin = build_opener(ProxyHandler({}), HTTPCookieProcessor(CookieJar()))
    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    silent = socket.create_server(("127.0.0.1", 0))
    silent.settimeout(20)
    database_password = secrets.token_hex(12)
    process = None

    def dsn(name, database_port=1):
        return f"postgres://metrics:{database_password}@127.0.0.1:{database_port}/{name}?sslmode=disable"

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

    with tempfile.TemporaryDirectory(prefix="nekomari-database-recovery-") as temp:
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

        try:
            start("/api/install/status")
            username, password = "recovery", "Recovery1-" + secrets.token_urlsafe(24)
            assert call("/api/install/complete", {"username": username, "password": password,
                        "sitename": "Isolated recovery", "metric_dsn": "./data/metrics.db"})["status"] == "success"
            ready("/api/version")
            assert call("/api/login", {"username": username, "password": password})["status"] == "success"
            idp = f"http://127.0.0.1:{provider.server_port}"
            assert call("/api/admin/settings/oidc", {"name": "generic", "addition": json.dumps({
                "client_id": "client", "client_secret": "secret", "scope": "openid", "user_id_field": "id",
                "auth_url": idp + "/authorize", "token_url": idp + "/token", "user_info_url": idp + "/user"})})["status"] == "success"
            assert call("/api/admin/settings/", {"o_auth_enabled": True, "o_auth_provider": "generic", "eula_accepted": True,
                "geo_ip_enabled": False, "login_notification": False, "notification_enabled": False})["status"] == "success"

            with sync_playwright() as pw:
                browser = pw.chromium.launch(headless=True)
                try:
                    complaints = []

                    def complain(kind, text):
                        # A failed request is noted below, with its path.
                        if not text.startswith(("Failed to load resource", "Service Worker registration blocked")):
                            complaints.append(f"{kind}: {text}")

                    def browser_said(*expected):
                        said, complaints[:] = complaints[:], []
                        assert said == list(expected), said

                    def visitor(**options):
                        page = browser.new_context(service_workers="block", **options).new_page()
                        page.on("pageerror", lambda error: complain("page error", str(error)))
                        page.on("console", lambda message: message.type in ("error", "warning") and complain(message.type, message.text))
                        page.on("response", lambda response: response.status >= 400
                                and complaints.append(f"{response.status} {urlsplit(response.url).path}"))
                        return page

                    def shown(page, title):
                        # Whichever comes up: a crash then fails with what the browser said about it.
                        expect(page.locator("main, .km-error-boundary")).to_be_visible()
                        browser_said()
                        expect(page.locator("main").get_by_text(title, exact=True)).to_be_visible()

                    def leads_to(page, guide, title):
                        for address in ["/", "/admin", "/admin/servers", "/terminal"]:
                            page.goto(origin + address)
                            assert page.url == guide, (address, page.url)
                            shown(page, title)

                    def sign_in_through_provider(page, landing):
                        page.get_by_role("button", name=en["login"]["login_with"].replace("{{provider}}", "generic")).click()
                        page.wait_for_url(origin + "/admin/oauth-2fa")
                        page.get_by_label(en["login"]["two_factor"]).fill(totp())
                        page.get_by_role("button", name=en["login"]["title"], exact=True).click()
                        page.wait_for_url(landing)

                    def picture(page, name):
                        if screenshots:
                            page.screenshot(path=str(screenshots / f"{name}.png"))

                    en, ja = STRINGS["en"], STRINGS["ja_JP"]

                    # Without a policy a browser uses its copy of a page unasked for a tenth of the document's age.
                    # That would be three days here.
                    admin.open(origin + "/admin", timeout=15).close()
                    [document] = scratch.glob("data/.theme-cache/*/admin/index.html")
                    month_ago = time.time() - 30 * 86400
                    os.utime(document, (month_ago, month_ago))
                    returning = visitor(locale="en-US")
                    assert returning.request.post(origin + "/api/login", data={"username": username, "password": password}).ok
                    # Not the home page: it may be reused for 60 seconds on purpose, and this restart is faster.
                    for address in ["/admin", "/admin/servers", "/terminal", "/admin"]:
                        returning.goto(origin + address)
                        content = 'a[href="/admin/servers"]' if address != "/terminal" else f"text={en['terminal']['tabs']['empty_title']}"
                        expect(returning.locator(content).first).to_be_visible()
                    returning.goto("about:blank")
                    complaints.clear()  # about requests that leaving a page cut off

                    stop()
                    with closing(sqlite3.connect(scratch / "data/komari.db", timeout=10)) as db, db:
                        assert db.execute("UPDATE users SET two_factor = ?, sso_id = 'generic_e2e-user'", (TOTP_SECRET,)).rowcount == 1
                        for key, value in [("metric_db_driver", "postgresql"), ("metric_db_dsn", dsn("metrics"))]:
                            assert db.execute("UPDATE configs SET value = ? WHERE key = ?", (json.dumps(value), key)).rowcount == 1
                    start(API + "/auth")

                    leads_to(returning, guide_page, en["database_recovery"]["title"])
                    assert " 304 GET /admin |" in (scratch / "panel.log").read_text(encoding="utf-8", errors="replace")
                    returning.context.close()
                    print("PASS: a browser that has kept the dashboard asks before it uses its copy, and is led to the guide")

                    page = visitor(locale="en-US", viewport={"width": 1280, "height": 900})
                    main, dialog = page.locator("main"), page.get_by_role("dialog")
                    field, errors = main.locator("input"), main.locator('[data-accent-color="red"]')

                    def sign_in(secret, code=None):
                        page.fill("#restricted-login-username", username)
                        page.fill("#restricted-login-password", secret)
                        if code:
                            page.fill("#restricted-login-2fa-code", code)
                        page.press("#restricted-login-password", "Enter")

                    leads_to(page, guide_page, en["database_recovery"]["title"])
                    expect(field).to_have_count(0)
                    sign_in("wrong")
                    expect(dialog.get_by_text("Invalid credentials")).to_be_visible()
                    sign_in(password)
                    expect(dialog.get_by_text("2FA code is required")).to_be_visible()
                    browser_said("401 /api/login", "401 /api/login")
                    sign_in(password, totp())
                    expect(field).to_have_value(dsn("metrics"))
                    expect(field).to_be_enabled()
                    expect(dialog).to_have_count(0)
                    assert database_password not in main.inner_text()
                    browser_said()
                    print("PASS: every page leads to the guide, and a password with 2FA signs in")

                    typed = dsn("typed", silent.getsockname()[1])
                    field.fill(typed)
                    main.get_by_role("button", name=en["database_recovery"]["save"]).click()
                    # The panel waits for an answer until this connection is closed.
                    with silent.accept()[0]:
                        page.locator(".km-language-switch").click()
                        page.get_by_role("menuitem", name="日本語").click()
                        expect(main.get_by_text(ja["database_recovery"]["title"], exact=True)).to_be_visible()
                        # Time for anything the switch may have started to finish before the save does.
                        page.wait_for_timeout(300)
                        expect(main.get_by_role("button", name=ja["database_recovery"]["saving"])).to_be_disabled()
                    expect(errors).to_have_count(1)
                    save = main.get_by_role("button", name=ja["database_recovery"]["save"])
                    expect(save).to_be_enabled()
                    expect(field).to_have_value(typed)
                    assert database_password not in main.inner_text()
                    browser_said("400 " + API)
                    print("PASS: a language switch during a save that fails leaves the form usable and the DSN in it")

                    page.context.clear_cookies()
                    save.click()
                    expect(dialog).to_be_visible()
                    expect(errors).to_have_count(1)
                    browser_said("401 " + API)
                    sign_in(password, totp())
                    expect(dialog).to_have_count(0)
                    expect(errors).to_have_count(0)
                    expect(field).to_have_value(typed)
                    browser_said()
                    print("PASS: signing in again after a lost session clears the error and keeps the DSN")

                    guest = visitor(locale="en-US")
                    guest.goto(origin + "/admin")
                    shown(guest, en["database_recovery"]["title"])
                    sign_in_through_provider(guest, guide_page)
                    expect(guest.locator("main input")).to_have_value(dsn("metrics"))
                    browser_said()
                    session = guest.context.cookies()
                    guest.context.close()
                    print("PASS: a sign-in through the provider, with 2FA, comes back to the guide")

                    for locale, code in LOCALES:
                        strings = STRINGS[code]
                        guide = strings["database_recovery"]
                        for width, appearance in [(1280, "light"), (390, "dark")]:
                            guest = visitor(locale=locale, color_scheme=appearance, viewport={"width": width, "height": 900})
                            guest.add_init_script(f"localStorage.setItem('language', {json.dumps(locale)})")
                            guest.goto(guide_page)
                            shown(guest, guide["title"])
                            expect(guest.get_by_role("button", name=strings["login"]["title"], exact=True)).to_be_visible()
                            picture(guest, f"signed-out-{code}-{width}")
                            guest.context.add_cookies(session)
                            guest.reload()
                            shown(guest, guide["title"])
                            expect(guest.get_by_role("button", name=guide["save"])).to_be_enabled()
                            for text in (guide["failure_detail"].replace("{{count}}", "3").replace("{{max}}", "3"),
                                         guide["history_note"], strings["settings"]["metrics"]["dsn_title"]):
                                expect(guest.get_by_text(text, exact=True)).to_be_visible()
                            assert guest.evaluate("document.documentElement.scrollWidth <= innerWidth")
                            browser_said()
                            picture(guest, f"form-{code}-{width}")
                            guest.context.close()
                    print("PASS: both views in five languages, wide and narrow")

                    field.fill("./data/metrics.db")
                    expect(main.get_by_text(ja["install"]["sqlite_warning"])).to_be_visible()
                    save.click()
                    main.get_by_text(ja["database_recovery"]["completed_title"]).wait_for()
                    page.wait_for_url(origin + "/")
                    expect(page.get_by_text("Isolated recovery").first).to_be_visible()
                    assert page.request.get(origin + "/api/me").json()["logged_in"]
                    browser_said()
                    # This browser was sent from here to the guide, which must not outlast the guide.
                    page.goto(origin + "/admin/servers")
                    expect(page.locator('a[href="/admin/servers"]').first).to_be_visible()
                    assert page.url == origin + "/admin/servers", page.url
                    browser_said()
                    page.context.close()
                    print("PASS: a DSN that works brings the panel and its dashboard back, still signed in")

                    stop()
                    with closing(sqlite3.connect(scratch / "data/komari.db", timeout=10)) as db, db:
                        db.execute("CREATE TABLE ping_records (client TEXT, task_id INTEGER, time DATETIME, value INTEGER,"
                                   " ping_type TEXT DEFAULT '', role TEXT DEFAULT '', family TEXT DEFAULT '')")
                        db.execute("INSERT INTO ping_records (client, task_id, time, value) VALUES ('old', 1, datetime('now'), 12)")
                    start("/api/admin/database-migration/auth")
                    upgrade, upgrade_page = en["settings"]["update_1_2_7"], origin + "/admin/database-migration"
                    guest = visitor(locale="en-US")
                    leads_to(guest, upgrade_page, upgrade["title"])
                    sign_in_through_provider(guest, upgrade_page)
                    expect(guest.get_by_role("button", name=upgrade["start"], exact=True)).to_be_enabled()
                    browser_said()
                    guest.context.close()
                    print("PASS: every page leads to the migration guide, and so does a sign-in through the provider, with 2FA")
                finally:
                    browser.close()

            assert database_password not in (scratch / "panel.log").read_text(encoding="utf-8", errors="replace")
            print("PASS: the database password is not in the server log")
        finally:
            stop()
            provider.shutdown()
            provider.server_close()
            silent.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--panel-binary", type=Path, required=True)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    run(args.panel_binary.resolve(strict=True), args.screenshots)
