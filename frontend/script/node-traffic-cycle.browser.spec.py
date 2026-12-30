"""Mounted regression for the billing cycle in the node details card.

Run with `python script/node-traffic-cycle.browser.spec.py`.

The unit test in `node-traffic-cycle.test.mjs` renders each state; this one runs the requests behind
them, inside the card that shows them. The assertion that matters most is the count of calls for
everybody who is not an administrator: the card sits on a public page, and a request the server is
bound to refuse must not be sent.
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
GB = 1024 ** 3
MINUTE = 60_000
# The cycle of the fixture's node: monthly, from the 24th in Europe/Berlin.
CYCLE = {
    "client_uuid": "node-a", "defined": True, "present": True,
    "period": "2026-12-23", "updated_at": "2026-12-29T09:30:00Z",
    "in": 1.5 * GB, "out": 6 * GB, "agent_in": 1.5 * GB, "agent_out": 6 * GB, "drift_in": 0, "drift_out": 0,
}
DATES = ["12/24/2026, 12:00 AM GMT+1", "01/24/2027, 12:00 AM GMT+1"]


def published(up, down):
    return {"traffic_up": up, "traffic_down": down, "quality": {"traffic_cycle": "ok"}}


class NodeTrafficCycleBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/node-traffic-cycle.browser.html"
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
                raise RuntimeError("Node billing cycle fixture did not become ready")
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
        # Not UTC, so a time that forgot to convert or to name its zone cannot pass.
        self.page = self.browser.new_page(
            timezone_id="Asia/Tokyo", locale="en-US", viewport={"width": 1200, "height": 800})
        self.errors = []
        self.page.on("pageerror", lambda error: self.errors.append(str(error)))
        self.card = self.page.locator(".km-details-grid")
        self.item = self.page.locator(".km-node-traffic-cycle")
        self.times = self.item.locator("time")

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

    def wait_for_rounds(self, count):
        """One round is two calls: the cycle, then the status that carries the total."""
        self.page.wait_for_function("count => fixture.calls.length === count", arg=2 * count)

    def answer(self, cycle, status, round_=0, uuid="node-a"):
        """Answers a round, the last one unless told otherwise."""
        self.page.evaluate(
            """([round, cycle, statuses]) => {
                const first = (round || fixture.calls.length / 2) * 2 - 2;
                fixture.calls[first].resolve(cycle);
                fixture.calls[first + 1].resolve(statuses);
            }""", [round_, cycle, {uuid: status} if status else {}])

    def show_tab(self, shown):
        self.page.evaluate("""shown => {
            Object.defineProperty(document, 'hidden', { configurable: true, value: !shown });
            document.dispatchEvent(new Event('visibilitychange'));
        }""", shown)

    def test_only_an_administrator_sends_the_requests(self):
        # The first entry is the moment before /api/me has answered.
        for who in ("", "guest", "viewer", "operator"):
            with self.subTest(who=who or "account still loading"):
                self.open(f"as={who}")
                expect(self.card).to_contain_text("↑ 50.00 GB ↓ 200.00 GB")
                # Long enough for an effect to have run; there is no event to wait for when nothing happens.
                self.page.wait_for_timeout(200)
                self.assertEqual(self.calls(), [])
                expect(self.item).to_have_count(0)
        # The same page, once the account turns out to be an administrator's.
        self.page.evaluate("fixture.signIn('admin')")
        self.wait_for_rounds(1)
        self.assertEqual(self.calls(), [
            {"method": "admin:getTrafficCycle", "params": {"client_uuid": "node-a"}},
            {"method": "common:getNodesLatestStatus", "params": {"uuids": ["node-a"], "include_ping": False}},
        ])
        # A panel older than roles sends none, and its accounts are administrators.
        self.open("as=legacy")
        self.wait_for_rounds(1)

    def test_the_total_stands_beside_the_dates_it_covers(self):
        self.open("as=admin")
        self.wait_for_rounds(1)
        loading = self.item.get_by_role("status")
        expect(loading).to_have_text("Loading")
        # Neither half is shown without the other, or a total could stand beside another cycle's dates.
        self.page.evaluate("cycle => fixture.calls[0].resolve(cycle)", CYCLE)
        self.page.wait_for_timeout(100)
        expect(loading).to_be_visible()
        self.page.evaluate("statuses => fixture.calls[1].resolve(statuses)", {"node-a": published(1.5 * GB, 6 * GB)})
        total = self.item.get_by_text("↑ 1.50 GB ↓ 6.00 GB", exact=True)
        expect(total).to_be_visible()
        expect(loading).to_have_count(0)
        expect(self.times).to_have_text(DATES)
        expect(self.times.first).to_have_attribute("datetime", "2026-12-23T23:00:00.000Z")
        expect(self.item).to_contain_text(" · Europe/Berlin")
        # The two counts agree, so there is nothing to add.
        expect(self.item).not_to_contain_text("The panel counted")

        # Side by side, in a row of its own between the total since boot and the memory.
        def box(locator):
            return locator.bounding_box()
        self.assertAlmostEqual(box(total)["y"], box(self.times.first)["y"], delta=2)
        self.assertLess(box(total)["x"] + box(total)["width"], box(self.times.first)["x"])
        since_boot = box(self.card.get_by_text("↑ 50.00 GB ↓ 200.00 GB"))
        self.assertGreaterEqual(box(self.item)["y"], since_boot["y"] + since_boot["height"])
        self.assertLessEqual(
            box(self.item)["y"] + box(self.item)["height"], box(self.card.get_by_text("RAM", exact=True))["y"])

    def test_a_node_without_a_cycle(self):
        self.open("as=admin")
        self.wait_for_rounds(1)
        undefined = {"client_uuid": "node-a", "defined": False, "reason": "the panel does not define this node's cycle"}
        self.answer(undefined, {"traffic_up": None, "traffic_down": None, "quality": {"traffic_cycle": "disabled"}})
        expect(self.item).to_contain_text("No total from the node: --month-rotate is not set")
        expect(self.times).to_have_count(0)
        expect(self.item.get_by_role("alert")).to_have_count(0)

        # The node keeps a total and only the dates are unknown.
        self.show_tab(True)
        self.wait_for_rounds(2)
        self.answer(undefined, published(1.5 * GB, 6 * GB))
        expect(self.item).to_contain_text("↑ 1.50 GB ↓ 6.00 GB")
        expect(self.item).to_contain_text("the panel does not know its dates")
        expect(self.times).to_have_count(0)

        # The node has not reported since the reset, or since the panel started.
        self.show_tab(True)
        self.wait_for_rounds(3)
        self.answer({"client_uuid": "node-a", "defined": True, "present": False}, None)
        expect(self.item).to_contain_text("No report in the current cycle yet")
        expect(self.item).not_to_contain_text("↑")

    def test_an_open_page_follows_the_cycle_and_a_failure_keeps_the_last_answer(self):
        alert = self.item.get_by_role("alert")
        self.page.clock.install()
        self.open("as=admin")
        self.wait_for_rounds(1)
        self.answer(CYCLE, published(1.5 * GB, 6 * GB))
        expect(self.times).to_have_text(DATES)

        self.page.clock.run_for(MINUTE)
        self.wait_for_rounds(2)
        self.page.evaluate("fixture.calls[2].reject(new Error('RPC Error -32603: database is locked'))")
        expect(alert).to_have_text("Unable to load the billing cycle: RPC Error -32603: database is locked")
        expect(self.item).to_contain_text("↑ 1.50 GB ↓ 6.00 GB")
        expect(self.times).to_have_text(DATES)

        # A minute later the read works again, and the node has started over in the meantime.
        self.page.clock.run_for(MINUTE)
        self.wait_for_rounds(3)
        self.answer({**CYCLE, "period": "2027-01-23", "updated_at": "2027-01-23T23:01:00Z",
                     "in": 1024, "out": 2048, "agent_in": 1024, "agent_out": 2048}, published(1024, 2048))
        expect(self.item).to_contain_text("↑ 1.00 KB ↓ 2.00 KB")
        expect(self.times).to_have_text(["01/24/2027, 12:00 AM GMT+1", "02/24/2027, 12:00 AM GMT+1"])
        expect(alert).to_have_count(0)

        # Nobody looks at a hidden tab, so it asks for nothing until it is shown again.
        self.show_tab(False)
        self.page.clock.run_for(5 * MINUTE)
        self.assertEqual(len(self.calls()), 6)
        self.show_tab(True)
        self.wait_for_rounds(4)

    def test_a_late_answer_does_not_replace_a_newer_one(self):
        self.page.clock.install()
        self.open("as=admin")
        self.wait_for_rounds(1)
        self.page.clock.run_for(MINUTE)
        self.wait_for_rounds(2)
        self.answer(CYCLE, published(1.5 * GB, 6 * GB))
        expect(self.item).to_contain_text("↑ 1.50 GB ↓ 6.00 GB")
        self.answer(CYCLE, published(1 * GB, 5 * GB), round_=1)
        self.page.wait_for_timeout(100)
        expect(self.item).to_contain_text("↑ 1.50 GB ↓ 6.00 GB")

        # Nor does it land on another node, which starts from "loading" instead of from this one's total.
        self.page.clock.run_for(MINUTE)
        self.wait_for_rounds(3)
        self.page.evaluate("""fixture.openNode('node-b', {
            cycle_mode: 'fixed_days', cycle_interval_days: 30, cycle_anchor_at: '2026-12-10T00:00:00Z' })""")
        self.wait_for_rounds(4)
        self.assertEqual(self.calls()[6]["params"], {"client_uuid": "node-b"})
        self.answer(CYCLE, published(1.5 * GB, 6 * GB), round_=3)
        self.page.wait_for_timeout(100)
        expect(self.item.get_by_role("status")).to_be_visible()
        expect(self.item).not_to_contain_text("GB")
        self.answer({**CYCLE, "client_uuid": "node-b", "period": "2026-12-10"}, published(2 * GB, 8 * GB), uuid="node-b")
        expect(self.item).to_contain_text("↑ 2.00 GB ↓ 8.00 GB")
        # Settings without a zone: the reader's own, which every time names.
        expect(self.times).to_have_text(["12/10/2026, 09:00 AM GMT+9", "01/09/2027, 09:00 AM GMT+9"])

    def test_a_phone_in_dark_mode_and_chinese(self):
        self.page.set_viewport_size({"width": 360, "height": 800})
        self.open("as=admin&theme=dark&lang=zh_CN")
        self.wait_for_rounds(1)
        self.answer({**CYCLE, "in": 10 * 1024 ** 2, "out": 30 * 1024 ** 2}, published(1.5 * GB, 6 * GB))
        expect(self.item).to_contain_text("账期流量")
        # i18next's own code for the language, zh_CN, is not a tag Intl accepts.
        expect(self.times).to_have_text(["2026/12/24 GMT+1 00:00", "2027/01/24 GMT+1 00:00"])
        expect(self.item).to_contain_text("面板在本账期内统计到 ↑ 10.00 MB ↓ 30.00 MB。")
        # The card clips what does not fit, so the page's own width would not show an overflow.
        self.assertEqual(self.item.evaluate(
            "item => [item.closest('.km-details-grid'), item, ...item.querySelectorAll('*')].filter(part => "
            "part.scrollWidth > part.clientWidth + 1 && getComputedStyle(part).display !== 'inline')"
            ".map(part => part.className)"), [])
        self.assertLessEqual(self.page.evaluate("document.documentElement.scrollWidth"), 360)


if __name__ == "__main__":
    unittest.main(verbosity=2)
