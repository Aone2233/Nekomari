"""Mounted sessions page, its clock and revoking: python script/admin-clock.browser.spec.py."""

import socket
import subprocess
import tempfile
import time
import unittest
from pathlib import Path
from urllib.error import URLError
from urllib.request import urlopen

from playwright.sync_api import sync_playwright


ROOT = Path(__file__).resolve().parents[1]


class AdminClockBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/admin-clock.browser.html"
        cls.output = tempfile.TemporaryFile(mode="w+t", encoding="utf-8")
        cls.server = None
        cls.playwright = None
        cls.browser = None
        try:
            cls.server = subprocess.Popen(
                ["node", str(ROOT / "node_modules/vite/bin/vite.js"),
                 "--host", "127.0.0.1", "--port", str(port), "--strictPort"],
                cwd=ROOT,
                stdout=cls.output,
                stderr=subprocess.STDOUT,
            )
            for _ in range(100):
                if cls.server.poll() is not None:
                    raise RuntimeError("Vite exited before admin clock fixture was ready")
                try:
                    with urlopen(cls.url, timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("Admin clock fixture did not become ready")
            cls.playwright = sync_playwright().start()
            cls.browser = cls.playwright.chromium.launch(headless=True)
        except Exception as error:
            cls._stop()
            cls.output.seek(0)
            vite_log = cls.output.read()[-4000:]
            cls.output.close()
            raise RuntimeError(f"{error}\nVite log:\n{vite_log}") from error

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

    def test_revoking_sends_the_listed_identifier_and_drops_only_that_row(self):
        page = self.browser.new_page()
        problems = []
        page.on("console", lambda message: problems.append(message.text) if "same key" in message.text else None)
        try:
            page.add_init_script("""
                const at = new Date().toISOString();
                const row = (session, ip) => ({
                  uuid: 'one-account', session, ip, latest_ip: '',
                  user_agent: '', latest_user_agent: '', login_method: 'password',
                  latest_online: at, expires: at, created_at: at,
                });
                const answer = (status, body) => new Response(JSON.stringify(body), {
                  status, headers: { 'Content-Type': 'application/json' },
                });
                window.__revoked = [];
                window.fetch = async (input, init) => {
                  if (String(input) === '/api/admin/session/get') {
                    return answer(200, { status: 'success', current: 'id-current', data: [
                      row('id-other', '192.0.2.1'), row('id-current', '192.0.2.2'),
                      row('id-ended', '192.0.2.3'), row('id-stuck', '192.0.2.4'),
                    ] });
                  }
                  if (String(input) !== '/api/admin/session/remove') {
                    throw new Error('Unexpected request: ' + input);
                  }
                  const { session } = JSON.parse(init.body);
                  window.__revoked.push(session);
                  if (session === 'id-ended') return answer(404, { status: 'error', message: 'Session not found' });
                  if (session === 'id-stuck') return answer(500, { status: 'error', message: 'Failed' });
                  return answer(200, { status: 'success', message: '', data: null });
                };
            """)
            page.goto(self.url)
            rows = page.locator(".km-session-item")
            own = rows.filter(has_text="192.0.2.2")
            own.get_by_text("sessions.current").wait_for()
            self.assertEqual(rows.count(), 4)
            self.assertEqual(rows.get_by_text("sessions.current").count(), 1)
            self.assertEqual(own.get_by_role("button", name="common.delete").count(), 0)

            def revoke(ip):
                rows.filter(has_text=ip).get_by_role("button", name="common.delete").click()
                dialog = page.get_by_role("dialog")
                dialog.get_by_role("button", name="common.delete").click()
                dialog.wait_for(state="detached")

            revoke("192.0.2.1")
            rows.filter(has_text="192.0.2.1").wait_for(state="detached")
            revoke("192.0.2.3")  # it had ended already, and the server says so
            rows.filter(has_text="192.0.2.3").wait_for(state="detached")
            # A failure must not look like a revoked session.
            with page.expect_console_message(lambda message: "Failed to delete session" in message.text):
                revoke("192.0.2.4")
            self.assertEqual(page.evaluate("window.__revoked"), ["id-other", "id-ended", "id-stuck"])
            self.assertEqual(rows.count(), 2)
            self.assertEqual(rows.filter(has_text="192.0.2.4").count(), 1)
            self.assertEqual(problems, [])
        finally:
            page.close()

    def test_sessions_list_and_detail_share_live_clock_without_refetch(self):
        page = self.browser.new_page()
        try:
            page.add_init_script("""
                window.__fixtureNow = Date.UTC(2026, 8, 23, 12);
                Date.now = () => window.__fixtureNow;
                window.__requests = 0;
                const timers = new Map();
                const setIntervalNative = window.setInterval.bind(window);
                const clearIntervalNative = window.clearInterval.bind(window);
                let nextTimer = 1000000;
                window.setInterval = (callback, delay, ...args) => {
                  if (delay !== 1000) return setIntervalNative(callback, delay, ...args);
                  const id = nextTimer++;
                  timers.set(id, () => callback(...args));
                  return id;
                };
                window.clearInterval = id => {
                  if (timers.delete(id)) return;
                  clearIntervalNative(id);
                };
                window.__advanceClock = amount => {
                  window.__fixtureNow += amount;
                  for (const tick of timers.values()) tick();
                };
                window.__activeClockTimers = () => timers.size;
                window.fetch = async input => {
                  if (String(input) !== '/api/admin/session/get') {
                    throw new Error('Unexpected request: ' + input);
                  }
                  window.__requests++;
                  return new Response(JSON.stringify({
                    status: 'success', current: 'none', data: [{
                      uuid: 'row1', session: 'session1234567890',
                      user_agent: 'Fixture browser', ip: '127.0.0.1',
                      latest_ip: '127.0.0.1', latest_user_agent: 'Fixture browser',
                      latest_online: new Date(window.__fixtureNow - 65000).toISOString(),
                      expires: new Date(window.__fixtureNow + 3600000).toISOString(),
                      created_at: new Date(window.__fixtureNow - 3600000).toISOString(),
                      login_method: 'password',
                    }],
                  }), { status: 200, headers: { 'Content-Type': 'application/json' } });
                };
            """)
            page.goto(self.url)
            age_cell = page.locator(".km-session-item td").nth(5)
            age_cell.get_by_text("1m5sago").wait_for()
            self.assertEqual(page.evaluate("window.__requests"), 1)
            self.assertEqual(page.evaluate("window.__activeClockTimers()"), 1)

            page.evaluate("window.__advanceClock(5000)")
            age_cell.get_by_text("1m10sago").wait_for()
            page.locator(".km-session-item td").first.click()
            dialog = page.get_by_role("dialog")
            dialog.get_by_text("1m10sago", exact=False).wait_for()

            page.evaluate("window.__advanceClock(1000)")
            age_cell.get_by_text("1m11sago").wait_for()
            dialog.get_by_text("1m11sago", exact=False).wait_for()
            self.assertEqual(page.evaluate("window.__requests"), 1)
            page.evaluate("window.unmountAdminClockFixture()")
            self.assertEqual(page.evaluate("window.__activeClockTimers()"), 0)
        finally:
            page.close()

    def test_dashboard_expiry_boundaries_and_renewed_exclusion(self):
        page = self.browser.new_page()
        try:
            page.goto(self.url)
            result = page.evaluate("""async () => {
              const { DAY_MS, daysUntilExpiry, getExpiringNodes } =
                await import('/src/pages/admin/expiry.ts');
              const now = Date.UTC(2026, 8, 23, 12);
              const node = (uuid, expiry) => ({
                uuid, expired_at: new Date(expiry).toISOString(),
              });
              const nodes = [
                node('expired', now - 1),
                node('renewed', now + 2 * DAY_MS),
                node('three', now + 3 * DAY_MS),
                node('seven', now + 7 * DAY_MS),
                node('outside', now + 7 * DAY_MS + 1),
              ];
              const renewed = new Set(['renewed']);
              return {
                initial: getExpiringNodes(nodes, renewed, now).map(n => n.uuid),
                later: getExpiringNodes(nodes, renewed, now + 60_000)
                  .map(n => n.uuid),
                redDays: daysUntilExpiry(nodes[2].expired_at, now),
                amberDays: daysUntilExpiry(
                  new Date(now + 3 * DAY_MS + 1).toISOString(), now),
              };
            }""")
            self.assertEqual(result["initial"], ["three", "seven"])
            self.assertEqual(result["later"], ["three", "seven", "outside"])
            self.assertEqual(result["redDays"], 3)
            self.assertEqual(result["amberDays"], 4)
        finally:
            page.close()

    def test_mounted_dashboard_moves_expiry_window_and_urgency(self):
        page = self.browser.new_page()
        try:
            page.add_init_script("""
                window.__fixtureNow = Date.UTC(2026, 8, 23, 12);
                Date.now = () => window.__fixtureNow;
                const timers = new Map();
                const setIntervalNative = window.setInterval.bind(window);
                const clearIntervalNative = window.clearInterval.bind(window);
                let nextTimer = 1000000;
                window.setInterval = (callback, delay, ...args) => {
                  if (delay !== 60000) return setIntervalNative(callback, delay, ...args);
                  const id = nextTimer++;
                  timers.set(id, () => callback(...args));
                  return id;
                };
                window.clearInterval = id => {
                  if (timers.delete(id)) return;
                  clearIntervalNative(id);
                };
                window.__advanceClock = amount => {
                  window.__fixtureNow += amount;
                  for (const tick of timers.values()) tick();
                };
                window.__activeClockTimers = () => timers.size;
                window.fetch = async input => {
                  if (String(input) !== '/api/admin/database/size') {
                    throw new Error('Unexpected request: ' + input);
                  }
                  return new Response(JSON.stringify({
                    data: { main: { size: 0 }, monitoring: { size: 0 } },
                  }), { status: 200, headers: { 'Content-Type': 'application/json' } });
                };
            """)
            dashboard_url = self.url.replace(
                "admin-clock.browser.html", "admin-dashboard-clock.browser.html"
            )
            page.goto(dashboard_url)
            # The traffic card must ask for the validated interval amounts. Asking for
            # the billing-cycle cumulative with `last` and adding the points up counts
            # the cycle total once per chart bucket: the live panel showed a node at
            # 36.59 TB up for 24 h whose own peak rate caps a whole day at 493 GB.
            metric_calls = page.evaluate("window.dashboardQueryMetricsCalls()")
            self.assertTrue(metric_calls, "the dashboard never asked for metrics")
            traffic_call = next(
                (
                    call for call in metric_calls
                    if "traffic.up" in (call.get("metric_keys") or [])
                ),
                None,
            )
            self.assertIsNotNone(
                traffic_call, "the dashboard stopped asking for traffic.up"
            )
            self.assertEqual(
                traffic_call["aggregation_by_metric"]["traffic.up"], "sum",
                "traffic.up must be summed as validated interval amounts; `last` "
                "returns the running cycle total, which this card renders as a total",
            )
            self.assertEqual(
                traffic_call["aggregation_by_metric"]["traffic.down"], "sum"
            )
            self.assertNotIn(
                "net.total.up", traffic_call["metric_keys"],
                "the kernel counter only fed the cumulative-discontinuity guess, which "
                "the interval series made unnecessary",
            )
            card = page.locator(".km-dashboard-card").filter(has_text="Expiring soon")
            card.get_by_text("three").wait_for()
            self.assertEqual(card.get_by_text("outside").count(), 0)
            self.assertEqual(
                card.locator(".rt-Badge").filter(has_text="4 days left")
                .get_attribute("data-accent-color"), "amber"
            )
            self.assertEqual(page.evaluate("window.__activeClockTimers()"), 1)
            requests_before = page.evaluate("window.dashboardRequestCounts()")

            page.evaluate("window.__advanceClock(60000)")
            card.get_by_text("outside").wait_for()
            self.assertEqual(card.get_by_text("expiring", exact=True).count(), 0)
            self.assertEqual(
                card.locator(".rt-Badge").filter(has_text="3 days left")
                .get_attribute("data-accent-color"), "red"
            )
            self.assertEqual(page.evaluate("window.dashboardRequestCounts()"), requests_before)
            page.evaluate("window.unmountDashboardClockFixture()")
            self.assertEqual(page.evaluate("window.__activeClockTimers()"), 0)
        finally:
            page.close()


    def test_dashboard_ping_rankings_and_chart_dimensions(self):
        page = self.browser.new_page()
        try:
            dashboard = self.url.replace("admin-clock.browser", "admin-dashboard-clock.browser")
            page.goto(dashboard + "?ping=mixed")
            rounds = page.get_by_text("Highest round failure rate", exact=True).locator("../..")
            attempts = page.get_by_text("Highest attempt failure rate", exact=True).locator("../..")
            attempts.get_by_text("33.3%", exact=True).wait_for()
            round_text = rounds.inner_text()
            self.assertLess(round_text.index("legacy"), round_text.index("beta"))
            self.assertLess(round_text.index("beta"), round_text.index("alpha"))
            attempt_text = attempts.inner_text()
            self.assertNotIn("legacy", attempt_text)
            self.assertLess(attempt_text.index("alpha"), attempt_text.index("beta"))
            attempts.get_by_role("button", name="View 24h chart").first.click()
            page.wait_for_function("window.dashboardQueryMetricsCalls().some(q => q.tags?.task_id)")
            tags = page.evaluate("window.dashboardQueryMetricsCalls().find(q => q.tags?.task_id).tags")
            self.assertEqual(tags, {
                "task_id": "1", "family": "ipv6", "protocol": "tcp", "role": "primary",
            })
            page.goto(dashboard + "?ping=legacy")
            rounds.get_by_text("50.0%", exact=True).wait_for()
            self.assertEqual(attempts.count(), 0)
        finally:
            page.close()

    def test_metric_preview_with_gaps_and_localized_help(self):
        page = self.browser.new_page()
        try:
            page.goto(self.url.replace("admin-clock.browser", "metric-preview.browser"))
            page.wait_for_selector('body[data-preview="passed"]', timeout=20000)
        finally:
            page.close()


if __name__ == "__main__":
    unittest.main(verbosity=2)
