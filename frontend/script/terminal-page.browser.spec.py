"""The mounted terminal page on a panel that is reached over plain HTTP.

Browsers leave out parts of the platform there, crypto.randomUUID among them. A loopback address
does not count as plain HTTP for them, so the page is opened under another one that leads here.
"""

import re
import socket
import subprocess
import tempfile
import time
import unittest
from pathlib import Path
from urllib.error import URLError
from urllib.request import urlopen

from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[1]
PLAIN = "192.0.2.10"
LOOPBACK = "127.0.0.1"
NODES = [
    {"uuid": "node-a", "name": "Alpha", "os": "linux", "weight": 1},
    {"uuid": "node-b", "name": "Beta", "os": "linux", "weight": 2},
]


class TerminalPageBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind((LOOPBACK, 0))
            cls.port = sock.getsockname()[1]
        cls.path = "/script/terminal-page.browser.html"
        cls.output = tempfile.TemporaryFile(mode="w+t", encoding="utf-8")
        cls.server = None
        cls.playwright = None
        cls.browser = None
        try:
            cls.server = subprocess.Popen(
                ["node", str(ROOT / "node_modules/vite/bin/vite.js"),
                 "--host", LOOPBACK, "--port", str(cls.port), "--strictPort"],
                cwd=ROOT, stdout=cls.output, stderr=subprocess.STDOUT,
            )
            for _ in range(100):
                if cls.server.poll() is not None:
                    raise RuntimeError("Vite exited before the terminal page fixture was ready")
                try:
                    with urlopen(f"http://{LOOPBACK}:{cls.port}{cls.path}", timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("the terminal page fixture did not become ready")
            cls.playwright = sync_playwright().start()
            cls.browser = cls.playwright.chromium.launch(
                headless=True, args=[f"--host-resolver-rules=MAP {PLAIN} {LOOPBACK}"])
        except Exception:
            cls._stop()
            cls.output.seek(0)
            print(cls.output.read()[-4000:])
            cls.output.close()
            raise

    @classmethod
    def _stop(cls):
        if cls.browser is not None:
            cls.browser.close()
        if cls.playwright is not None:
            cls.playwright.stop()
        if cls.server is not None:
            cls.server.terminate()
            try:
                cls.server.wait(timeout=5)
            except subprocess.TimeoutExpired:
                cls.server.kill()
                cls.server.wait(timeout=5)

    @classmethod
    def tearDownClass(cls):
        cls._stop()
        cls.output.close()

    def open_page(self, host=PLAIN):
        """The page as "Terminal" on the node Alpha opens it, with nodes that echo what they get."""
        page = self.browser.new_page(viewport={"width": 1200, "height": 800})
        page.set_default_timeout(10_000)
        self.addCleanup(page.close)
        self.addCleanup(page.unroute_all, behavior="ignoreErrors")
        self.connected = []

        def api(route):
            path = re.sub(r"^https?://[^/]+", "", route.request.url)
            if path.startswith("/api/admin/client/list"):
                route.fulfill(json=NODES)
            elif path.startswith("/api/me"):
                route.fulfill(json={"2fa_enabled": False})
            elif "operation=init" in path:
                route.fulfill(json={"data": {"upload_id": "u", "chunk_size": 1 << 20, "chunk_count": 1}})
            elif "operation=chunk" in path:
                pass  # never answered, so that the upload stays under way
            else:
                route.fulfill(json={"status": "success", "message": "", "data": None})

        def terminal(ws):
            node = re.search(r"/client/([^/]+)/terminal", ws.url)[1]
            number = len(self.connected)
            self.connected.append(node)
            ws.on_message(lambda data: ws.send(data) if isinstance(data, bytes) else None)
            ws.send(f"shell {number} on {node}: ".encode())

        page.route(re.compile(r"^https?://[^/]+/api/"), api)
        page.route_web_socket(re.compile(r"/terminal(\?|$)"), terminal)
        page.goto(f"http://{host}:{self.port}{self.path}?uuid=node-a")
        secure = page.evaluate("[isSecureContext, typeof crypto.randomUUID]")
        self.assertEqual(secure, [True, "function"] if host == LOOPBACK else [False, "undefined"])
        # The advice to use HTTPS covers the controls below it until somebody closes it.
        page.locator(".rt-CalloutRoot button").click()
        return page

    def screen(self, page):
        return page.locator(".km-terminal-session.is-active .xterm-rows")

    def test_a_terminal_opens_and_takes_input(self):
        for host in (PLAIN, LOOPBACK):
            with self.subTest(host=host):
                page = self.open_page(host)
                expect(page.get_by_role("tab", name="Alpha")).to_have_attribute("aria-selected", "true")
                expect(self.screen(page)).to_contain_text("shell 0 on node-a:")
                page.locator(".km-terminal-session.is-active textarea").focus()
                page.keyboard.type("uptime")
                expect(self.screen(page)).to_contain_text("shell 0 on node-a: uptime")
                expect(page.get_by_text("Failed to load servers")).to_have_count(0)
                self.assertEqual(self.connected, ["node-a"])

    def test_tabs_are_told_apart(self):
        page = self.open_page()
        tabs = page.get_by_role("tab")
        expect(self.screen(page)).to_contain_text("shell 0")
        page.keyboard.press("Control+Alt+t")
        expect(self.screen(page)).to_contain_text("shell 1 on node-a:")
        page.locator(".km-terminal-tab-actions").get_by_role("button", name="Open terminal").click()
        page.get_by_role("menuitem", name="Beta").click()
        expect(self.screen(page)).to_contain_text("shell 2 on node-b:")
        expect(tabs).to_have_text(["Alpha", "Alpha", "Beta"])

        tabs.nth(1).dblclick()
        expect(page.get_by_role("textbox", name="Rename tab")).to_be_focused()
        page.keyboard.type("Second")
        page.keyboard.press("Enter")
        expect(tabs).to_have_text(["Alpha", "Second", "Beta"])
        expect(self.screen(page)).to_contain_text("shell 1")

        tabs.nth(1).get_by_role("button", name="Close Tab").click()
        expect(tabs).to_have_text(["Alpha", "Beta"])
        tabs.nth(0).click()
        expect(self.screen(page)).to_contain_text("shell 0")
        # The other two terminals are still the ones that were opened first.
        expect(page.locator(".km-terminal-session .xterm-rows")).to_contain_text(["shell 0", "shell 2"])
        self.assertEqual(self.connected, ["node-a", "node-a", "node-b"])

    def test_uploads_are_told_apart(self):
        page = self.open_page()
        page.get_by_role("button", name="Command Clipboard").first.click()
        page.get_by_role("button", name="File Manager").click()
        page.locator("aside input[type=file]").set_input_files([
            {"name": name, "mimeType": "text/plain", "buffer": b"content"} for name in ("one.txt", "two.txt")])
        first, second = (page.get_by_role("button", name=f"Cancel: {name}") for name in ("one.txt", "two.txt"))
        expect(first).to_be_visible()
        expect(second).to_be_visible()
        first.click()
        expect(first).to_have_count(0)
        expect(second).to_be_visible()


if __name__ == "__main__":
    unittest.main(verbosity=2)
