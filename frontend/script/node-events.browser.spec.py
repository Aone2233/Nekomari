"""Mounted regression for the node event timeline (reboots and public IP changes).

Run with `python script/node-events.browser.spec.py`.

The unit test in `node-events.test.mjs` renders each state; this one runs the request behind them.
The assertion that matters most is the count of calls for everybody who is not an administrator:
the section sits on a public page, and a request the server is bound to refuse must not be sent.
"""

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
REBOOT = {
    "id": 1, "client_uuid": "node-a", "kind": "reboot",
    "started_at": "2026-12-29T00:14:05.123456789Z", "ended_at": "2026-12-29T00:14:05.123456789Z",
    "detail": '{"boot_id_hash":"9f8e7d6c5b4a3928","previous_boot_id_hash":"1a2b3c4d5e6f7081"}',
}


def reboots(count, first=1):
    return [{**REBOOT, "id": first + index} for index in range(count)]


class NodeEventsBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/node-events.browser.html"
        cls.output = tempfile.TemporaryFile(mode="w+t", encoding="utf-8")
        cls.server = None
        cls.playwright = None
        cls.browser = None
        try:
            cls.server = subprocess.Popen(
                ["node", str(ROOT / "node_modules/vite/bin/vite.js"),
                 "--host", "127.0.0.1", "--port", str(port), "--strictPort"],
                cwd=ROOT, stdout=cls.output, stderr=subprocess.STDOUT,
            )
            for _ in range(100):
                if cls.server.poll() is not None:
                    raise RuntimeError("Vite exited before the fixture was ready")
                try:
                    with urlopen(cls.url, timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("Node event fixture did not become ready")
            cls.playwright = sync_playwright().start()
            cls.browser = cls.playwright.chromium.launch(headless=True)
        except Exception as error:
            cls._stop()
            cls.output.seek(0)
            log = cls.output.read()[-4000:]
            cls.output.close()
            raise RuntimeError(f"{error}\nVite log:\n{log}") from error

    @classmethod
    def _stop(cls):
        try:
            if cls.browser is not None:
                cls.browser.close()
        finally:
            try:
                if cls.playwright is not None:
                    cls.playwright.stop()
            finally:
                if cls.server is not None:
                    if cls.server.poll() is None:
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

    def setUp(self):
        # Not UTC, so a timestamp that forgot to convert or to name its zone cannot pass.
        self.page = self.browser.new_page(
            timezone_id="Asia/Tokyo", locale="en-US", viewport={"width": 1200, "height": 800})
        self.errors = []
        self.page.on("pageerror", lambda error: self.errors.append(str(error)))
        self.section = self.page.locator(".km-node-events")
        self.rows = self.section.get_by_role("listitem")

    def tearDown(self):
        try:
            self.assertEqual(self.errors, [])
        finally:
            self.page.close()

    def open(self, query):
        self.page.goto(f"{self.url}?{query}")
        self.page.wait_for_function("window.fixture")

    def calls(self):
        return self.page.evaluate("fixture.calls.map(({ method, params }) => ({ method, params }))")

    def wait_for_calls(self, count):
        self.page.wait_for_function("count => fixture.calls.length === count", arg=count)

    def answer(self, events, total=None, call=-1):
        self.page.evaluate(
            "([call, value]) => fixture.calls.at(call).resolve(value)",
            [call, {"events": events, "total": len(events) if total is None else total}])

    def refuse(self, message):
        self.page.evaluate("message => fixture.calls.at(-1).reject(new Error(message))", message)

    def test_only_an_administrator_sends_the_request(self):
        # The first entry is the moment before /api/me has answered.
        for who in ("", "guest", "viewer", "operator"):
            with self.subTest(who=who or "account still loading"):
                self.open(f"as={who}")
                expect(self.page.locator("main")).to_be_attached()
                # Long enough for an effect to have run; there is no event to wait for when nothing happens.
                self.page.wait_for_timeout(200)
                self.assertEqual(self.calls(), [])
                expect(self.section).to_have_count(0)
        # The same page, once the account turns out to be an administrator's.
        self.page.evaluate("fixture.signIn('admin')")
        self.wait_for_calls(1)
        self.assertEqual(self.calls(), [{
            "method": "admin:getEvents",
            "params": {"client_uuid": "node-a", "days": "90", "limit": "10"},
        }])
        # A panel older than roles sends none, and its accounts are administrators.
        self.open("as=legacy")
        self.wait_for_calls(1)

    def test_rows_say_what_happened_and_when(self):
        self.open("as=admin")
        expect(self.section.get_by_role("status")).to_have_text("Loading")
        self.answer([
            REBOOT,
            {**REBOOT, "id": 2, "kind": "ip_change", "started_at": "2026-12-20T18:30:00Z",
             "detail": '{"ipv4":["203.0.113.7","<img src=x onerror=window.pwned=1>"],'
                       '"ipv6":["2001:db8::7","2001:db8::9"]}'},
            {**REBOOT, "id": 3, "kind": "disk_swapped", "started_at": "2026-12-01T00:00:00Z", "detail": "{broken"},
        ])
        expect(self.rows).to_have_count(3)
        expect(self.section.get_by_role("status")).to_have_count(0)
        expect(self.rows.nth(0)).to_contain_text("Reboot")
        expect(self.rows.nth(0)).to_contain_text("Boot identity 1a2b3c4d → 9f8e7d6c")
        expect(self.rows.nth(0).locator("time")).to_have_text("12/29/2026, 09:14:05 AM GMT+9")
        expect(self.rows.nth(0).locator("time")).to_have_attribute("datetime", REBOOT["started_at"])
        # The next day in Tokyo, and an address that is markup stays text.
        expect(self.rows.nth(1).locator("time")).to_have_text("12/21/2026, 03:30:00 AM GMT+9")
        expect(self.rows.nth(1)).to_contain_text("IPv4 203.0.113.7 → <img src=x onerror=window.pwned=1>")
        expect(self.rows.nth(1)).to_contain_text("IPv6 2001:db8::7 → 2001:db8::9")
        self.assertIsNone(self.page.evaluate("window.pwned"))
        # Neither a new kind nor an illegible detail hides that something happened.
        expect(self.rows.nth(2)).to_contain_text("disk_swapped")
        expect(self.section.get_by_role("button", name="Show more")).to_have_count(0)

    def test_nothing_recorded_and_could_not_be_read_are_different_answers(self):
        empty = self.section.get_by_text("No recorded events")
        alert = self.section.get_by_role("alert")
        self.open("as=admin")
        self.wait_for_calls(1)
        self.refuse("RPC Error -32603: database is locked")
        expect(alert).to_contain_text("Unable to load events: RPC Error -32603: database is locked")
        expect(empty).to_have_count(0)
        alert.get_by_role("button", name="Retry").click()
        self.wait_for_calls(2)
        expect(alert).to_have_count(0)
        expect(self.section.get_by_role("status")).to_be_visible()
        self.answer([])
        expect(empty).to_be_visible()
        # An answer that is not a list is a failure too, not an empty timeline.
        self.section.get_by_role("button", name="Refresh").click()
        self.wait_for_calls(3)
        self.page.evaluate("fixture.calls.at(-1).resolve(null)")
        expect(alert).to_be_visible()
        expect(empty).to_have_count(0)

    def test_show_more_grows_the_list_and_a_failure_keeps_it(self):
        more = self.section.get_by_role("button", name="Show more")
        self.open("as=admin")
        self.wait_for_calls(1)
        self.answer(reboots(10), total=72)
        expect(self.section).to_contain_text("Showing 10 of 72")
        more.click()
        self.wait_for_calls(2)
        expect(more).to_be_disabled()
        expect(self.rows).to_have_count(10)
        self.refuse("Request timed out")
        expect(self.section.get_by_role("alert")).to_contain_text("Request timed out")
        expect(self.rows).to_have_count(10)
        self.section.get_by_role("button", name="Retry").click()
        self.wait_for_calls(3)
        self.answer(reboots(60), total=72)
        expect(self.section).to_contain_text("Showing 60 of 72")
        more.click()
        self.wait_for_calls(4)
        self.answer(reboots(72))
        expect(self.rows).to_have_count(72)
        expect(more).to_have_count(0)
        self.assertEqual([call["params"]["limit"] for call in self.calls()], ["10", "60", "60", "110"])

    def test_a_late_answer_does_not_land_on_another_node(self):
        self.open("as=admin")
        self.wait_for_calls(1)
        self.page.evaluate("fixture.openNode('node-b')")
        self.wait_for_calls(2)
        self.assertEqual(self.calls()[1]["params"]["client_uuid"], "node-b")
        self.answer(reboots(3), call=0)
        self.page.wait_for_timeout(100)
        expect(self.rows).to_have_count(0)
        expect(self.section.get_by_role("status")).to_be_visible()
        self.answer(reboots(1, first=9))
        expect(self.rows).to_have_count(1)

    def test_a_phone_in_dark_mode_and_chinese(self):
        self.page.set_viewport_size({"width": 360, "height": 800})
        self.open("as=admin&theme=dark&lang=zh_CN")
        self.wait_for_calls(1)
        self.answer([REBOOT, {**REBOOT, "id": 2, "kind": "ip_change", "detail":
            '{"ipv6":["2001:db8:1111:2222:3333:4444:5555:6666","2001:db8:1111:2222:3333:4444:5555:7777"]}'}], total=40)
        expect(self.rows).to_have_count(2)
        expect(self.rows.nth(0)).to_contain_text("重启")
        # i18next's own code for the language, zh_CN, is not a tag Intl accepts.
        expect(self.rows.nth(0).locator("time")).to_contain_text("GMT+9")
        expect(self.section.get_by_role("button", name="显示更多")).to_be_visible()
        # The card clips what does not fit, so the page's own width would not show an overflow.
        self.assertEqual(self.section.evaluate(
            "card => [card, ...card.querySelectorAll('*')].filter(item => item.scrollWidth > item.clientWidth + 1 "
            "&& getComputedStyle(item).display !== 'inline').map(item => item.className)"), [])
        self.assertLessEqual(self.page.evaluate("document.documentElement.scrollWidth"), 360)


if __name__ == "__main__":
    unittest.main(verbosity=2)
