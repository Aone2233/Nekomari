"""What a screen reader gets from the node charts and from both dashboards.

    python script/panel-a11y.spec.py --panel-binary ../nekomari [unittest arguments]

It starts the real binary with synthetic nodes that keep reporting, reads the accessibility
tree Chromium computes, presses real keys and records what the live regions say.

The expectations come from a pass with Orca, which docs/TESTING.md describes. Orca itself
does not run here: how it words all this is not covered, nor is any other screen reader.
"""

import argparse
from collections import Counter
import datetime as dt
from http.cookiejar import CookieJar
import json
import math
import os
from pathlib import Path
import re
import secrets
import socket
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from urllib.error import URLError
from urllib.request import HTTPCookieProcessor, ProxyHandler, Request, build_opener

from playwright.sync_api import sync_playwright


STRINGS = json.loads((Path(__file__).resolve().parents[1] / "src/i18n/locales/en.json").read_text("utf-8"))
GIB = 1024 ** 3
CONTROLS = {"button", "combobox", "link", "radio", "slider", "switch", "textbox"}
# A point as a chart says it: "12/30/2026, 08:36:32 PM UTC, CPU 36.43%, Load 0.91".
MOMENT = r"\d+/\d+/\d{4}, \d+:\d+(:\d+)? [AP]M( UTC)?"

# Collects what a screen reader would speak without being asked. A region has to be in the
# page before its text is: one that arrives with it is only read out if it is an alert.
RECORDER = r"""(() => {
  const known = new WeakMap();
  window.__said = [];
  new MutationObserver(() => {
    for (const region of document.querySelectorAll('[role=status], [role=alert], [aria-live]')) {
      const text = region.textContent.trim().replace(/\s+/g, ' ');
      const before = known.get(region);
      known.set(region, text);
      if (text && text !== before && (before !== undefined || region.matches('[role=alert]')))
        window.__said.push(text);
    }
  }).observe(document, { subtree: true, childList: true, characterData: true });
})()"""


class Panel:
    """A disposable Panel with two nodes that report over the Agent protocol and one that is offline."""

    def __init__(self, binary, scratch):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        self.origin = f"http://127.0.0.1:{port}"
        self.admin = build_opener(ProxyHandler({}), HTTPCookieProcessor(CookieJar()))
        self.login = {"username": "screen-reader", "password": "Screen-Reader1-" + secrets.token_urlsafe(24)}
        self.log = (Path(scratch) / "panel.log").open("wb")
        self.stopping = threading.Event()
        self.feeder = None
        self.process = subprocess.Popen(
            [str(binary), "server", "--listen", f"127.0.0.1:{port}"], cwd=scratch,
            env={"HOME": str(scratch), "PATH": os.defpath, "TZ": "UTC"},
            stdout=self.log, stderr=subprocess.STDOUT)
        try:
            self.set_up()
        except Exception:
            self.close()
            raise

    def call(self, path, body=None, token=None):
        headers = {"Content-Type": "application/json"}
        if token:
            headers["Authorization"] = f"Bearer {token}"
        client = build_opener(ProxyHandler({})) if token else self.admin
        data = None if body is None else json.dumps(body).encode()
        with client.open(Request(self.origin + path, data=data, headers=headers), timeout=15) as response:
            return json.load(response)

    def rpc(self, path, method, params, token=None):
        answer = self.call(path, {"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, token)
        assert not answer.get("error"), f"{method}: {answer}"
        return answer["result"]

    def ready(self, path):
        for _ in range(300):
            assert self.process.poll() is None, "Synthetic Panel exited"
            try:
                if self.call(path)["status"] == "success":
                    return
            except (URLError, TimeoutError, ValueError, KeyError):
                pass
            time.sleep(0.1)
        raise TimeoutError(f"Synthetic Panel readiness timed out: {path}")

    def set_up(self):
        def post(path, body):
            answer = self.call(path, body)
            assert answer.get("status") == "success", f"{path}: {answer}"
            return answer

        self.ready("/api/install/status")
        post("/api/install/complete", {**self.login, "sitename": "Screen reader panel", "metric_dsn": "./data/metrics.db"})
        self.ready("/api/version")
        post("/api/login", self.login)
        post("/api/admin/settings/", {"eula_accepted": True, "private_site": False, "geo_ip_enabled": False,
                                      "login_notification": False, "notification_enabled": False})
        soon = (dt.datetime.now(dt.timezone.utc) + dt.timedelta(days=3)).isoformat()
        self.nodes = {}
        for weight, (name, details) in enumerate({
            "Tokyo web": {"region": "🇯🇵", "group": "Asia", "price": 5, "billing_cycle": 30, "currency": "$", "expired_at": soon},
            "Berlin db": {"region": "🇩🇪", "group": "Europe"},
            "Lima backup": {"region": "🇵🇪", "group": "Asia"},
        }.items(), 1):
            self.nodes[name] = self.call("/api/admin/client/add", {"name": name})
            post(f"/api/admin/client/{self.nodes[name]['uuid']}/edit", {"name": name, "weight": weight, **details})
        self.online = [self.nodes["Tokyo web"], self.nodes["Berlin db"]]
        for node in self.online:
            self.rpc("/api/clients/v2/rpc", "agent.basicInfo", {"info": {
                "cpu_name": "Synthetic CPU", "cpu_cores": 4, "cpu_physical_cores": 2, "arch": "amd64",
                "os": "Debian GNU/Linux 13", "kernel_version": "6.12", "ipv4": "203.0.113.7", "ipv6": "",
                "mem_total": 8 * GIB, "swap_total": 2 * GIB, "disk_total": 100 * GIB, "gpu_name": "",
                "virtualization": "kvm", "version": "1.8.0"}}, node["token"])
        self.task = self.call("/api/admin/ping/add", {"name": "Example TCP", "type": "tcp", "target": "192.0.2.10:443",
            "clients": [node["uuid"] for node in self.online], "interval": 60})["data"]["task_id"]
        self.feeder = threading.Thread(target=self.feed, daemon=True)
        self.feeder.start()

    def feed(self):
        for step in range(1_000_000):
            for index, node in enumerate(self.online):
                cpu = 35 + 25 * math.sin(step / 9 + index)
                try:
                    self.rpc("/api/clients/v2/rpc", "agent.report", {"report": {
                        "cpu": {"name": "Synthetic CPU", "cores": 4, "arch": "amd64", "usage": round(cpu, 2)},
                        "ram": {"total": 8 * GIB, "used": int((3 + index + math.sin(step / 11)) * GIB)},
                        "swap": {"total": 2 * GIB, "used": GIB // 4},
                        "load": {"load1": round(cpu / 40, 2), "load5": 0.7, "load15": 0.6},
                        "disk": {"total": 100 * GIB, "used": (40 + index * 20) * GIB},
                        "network": {"up": 400_000 + step, "down": 900_000 + step,
                                    "totalUp": 5 * GIB + step * 400_000, "totalDown": 9 * GIB + step * 900_000},
                        "connections": {"tcp": 40 + index, "udp": 5}, "uptime": 86400 + step, "process": 120,
                        "message": "synthetic warning" if index else ""}}, node["token"])
                    if step % 10 == 0:
                        self.rpc("/api/clients/v2/rpc", "agent.pingResult", {
                            "task_id": self.task, "ping_type": "tcp", "value": 20 + step % 7 + 15 * index,
                            "finished_at": dt.datetime.now(dt.timezone.utc).isoformat()}, node["token"])
                except Exception as error:  # noqa: BLE001 - the tests see what is missing; this says why
                    self.log.write(f"feed: {error}\n".encode())
            if self.stopping.wait(0.5):
                return

    def wait_for_metrics(self, hours):
        """Reports are stored within seconds, but a range of 24 hours has none for about a minute."""
        params = {"metric_keys": ["cpu.usage", "ping.latency_ms"], "hours": hours,
                  "entity_ids": [node["uuid"] for node in self.online]}
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            series = self.rpc("/api/rpc2", "public:queryMetrics", params)["series"] or []
            if sum(any(point.get("value") is not None for point in item["points"] or []) for item in series) >= 4:
                return
            time.sleep(1)
        raise TimeoutError(f"No stored metrics for {hours} h after two minutes")

    def close(self):
        self.stopping.set()
        if self.feeder:
            self.feeder.join(timeout=20)
        if self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout=20)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait(timeout=5)
        self.log.close()


class PanelAccessibilityTest(unittest.TestCase):
    binary = None

    @classmethod
    def setUpClass(cls):
        scratch = tempfile.TemporaryDirectory(prefix="nekomari-panel-a11y-")
        cls.addClassCleanup(scratch.cleanup)
        cls.panel = Panel(cls.binary, scratch.name)
        cls.addClassCleanup(cls.panel.close)
        cls.origin = cls.panel.origin
        playwright = sync_playwright().start()
        cls.addClassCleanup(playwright.stop)
        cls.browser = playwright.chromium.launch(headless=True)
        cls.addClassCleanup(cls.browser.close)

    def setUp(self):
        context = self.browser.new_context(locale="en-US", timezone_id="UTC", service_workers="block",
                                           viewport={"width": 1400, "height": 1000})
        self.addCleanup(context.close)
        context.add_init_script("localStorage.setItem('language', 'en')")
        # Without a network the panel keeps a notice open, which is one more stop for Tab.
        context.add_init_script("Object.defineProperty(navigator, 'onLine', { get: () => true })")
        context.add_init_script(RECORDER)
        context.route("**/*", lambda route: route.continue_()
                      if route.request.url.startswith(self.origin + "/") else route.abort())
        self.page = context.new_page()
        self.page.set_default_timeout(15000)
        self.cdp = context.new_cdp_session(self.page)

    # What the page tells assistive technology

    def tree(self):
        """Chromium's accessibility tree: role, name, properties and the named ancestors of each node."""
        raw = {node["nodeId"]: node for node in self.cdp.send("Accessibility.getFullAXTree")["nodes"]}

        def text(node, key):
            return re.sub(r"\s+", " ", str(node.get(key, {}).get("value", ""))).strip()

        def ancestors(node):
            while (node := raw.get(node.get("parentId"))) is not None:
                if not node["ignored"] and text(node, "name"):
                    yield text(node, "role"), text(node, "name")

        return [{"role": text(node, "role"), "name": text(node, "name"), "description": text(node, "description"),
                 "within": list(ancestors(node)),
                 **{item["name"]: item["value"].get("value") for item in node.get("properties", [])}}
                for node in raw.values() if not node["ignored"]]

    def find(self, role, name=None, within=None):
        return [node for node in self.tree()
                if node["role"] == role and name in (None, node["name"])
                and (within is None or within in node["within"])]

    def one(self, role, name, within=None):
        found = self.find(role, name, within)
        if len(found) != 1:
            names = sorted({node["name"] for node in self.find(role)})
            self.fail(f"{len(found)} of {role} {name!r} in the tree instead of 1; there are {names}")
        return found[0]

    def names(self, role, within=None):
        return [node["name"] for node in self.find(role, within=within)]

    def focused(self):
        """Role and name of what has the focus."""
        active = self.cdp.send("Runtime.evaluate", {"expression": "document.activeElement"})["result"]["objectId"]
        node = self.cdp.send("Accessibility.getPartialAXTree", {"objectId": active, "fetchRelatives": False})["nodes"][0]
        return tuple(str(node.get(key, {}).get("value", "")) for key in ("role", "name"))

    def tab_stops(self):
        """Where Tab goes, from the top of the page to its end."""
        self.page.evaluate("document.activeElement.blur()")
        stops = []
        while len(stops) < 200:
            self.page.keyboard.press("Tab")
            stop = self.focused()
            if stop[0] not in CONTROLS and stops:
                return stops
            stops.append(stop)
        self.fail(f"Tab never leaves the page: {stops[-6:]}")

    def wait_for_focus(self, role, name):
        for _ in range(50):
            if self.focused() == (role, name):
                return
            self.page.wait_for_timeout(100)
        self.assertEqual(self.focused(), (role, name))

    def wait_for_words(self, *texts):
        """The live regions say these texts, in this order and nothing in between."""
        wanted = list(texts)
        try:
            self.page.wait_for_function("count => window.__said.length >= count", arg=len(wanted))
        finally:
            said = self.page.evaluate("window.__said")
            self.assertEqual(said[:len(wanted)], wanted)
            self.page.evaluate("count => window.__said.splice(0, count)", len(wanted))

    def assert_silent(self):
        self.assertEqual(self.page.evaluate("window.__said"), [])

    # What the user does

    def open(self, path, ready):
        self.page.goto(self.origin + path)
        self.page.locator(ready).first.wait_for()
        self.page.evaluate("window.__said.length = 0")

    def sign_in(self):
        answer = self.page.context.request.post(self.origin + "/api/login", data=self.panel.login)
        self.assertEqual(answer.json()["status"], "success")

    def focus(self, role, name):
        self.page.get_by_role(role, name=name, exact=True).focus()
        self.assertEqual(self.focused(), (role, name))

    def press(self, *keys):
        for key in keys:
            self.page.keyboard.press(key)

    def activate(self, role, name, key="Space"):
        self.focus(role, name)
        self.press(key)

    def choose(self, current, key, wanted):
        """The arrow keys only move along the options of a segmented control; Space selects one."""
        self.focus("radio", current)
        self.press(key)
        self.wait_for_focus("radio", wanted)
        self.press("Space")

    def open_node(self):
        self.open(f"/instance/{self.panel.nodes['Tokyo web']['uuid']}", ".recharts-line-curve")

    def open_dashboard(self):
        self.sign_in()
        self.panel.wait_for_metrics(hours=24)
        self.open("/admin/dashboard", "button[aria-label^='View 24h chart']")

    def open_table(self):
        self.page.context.add_init_script("localStorage.setItem('nodeViewMode', '\"table\"')")
        self.open("/", "tbody tr:nth-child(3)")

    # Checks that hold on every page

    def check_page(self, *landmarks):
        """Every control has a name of its own and nothing shows the key of a missing text."""
        nodes = self.tree()
        for landmark in landmarks:
            self.assertIn(landmark, [(node["role"], node["name"]) for node in nodes])
        self.assertEqual([node["role"] for node in nodes].count("main"), 1)
        self.assertEqual(len([node for node in nodes if node["role"] == "heading" and node.get("level") == 1]), 1)
        # The same name twice is only right for the same action: two links to one page, or two
        # series of a metric that can only be removed as a whole. S, M and L are told apart by
        # the group they are in.
        targets = {(node["role"], node["name"], node.get("url")) for node in nodes if node["role"] == "link"}
        controls = Counter((role, name) for role, name, _ in targets)
        controls.update((node["role"], node["name"], node["within"][0] if node["role"] == "radio" else None)
                        for node in nodes if node["role"] in CONTROLS - {"link"})
        self.assertEqual([control for control, count in controls.items()
                          if count > 1 and not control[1].startswith("Remove metric: ")], [])
        texts = {text for node in nodes for text in (node["name"], node["description"], node.get("roledescription"))}
        self.assertEqual([text for text in texts if text and re.fullmatch(r"[a-z]\w*(\.[a-zA-Z_]\w*)+", text)], [])
        stops = self.tab_stops()
        self.assertEqual([stop for stop in stops if not stop[1]], [])
        return stops

    # The home page

    def test_home_cards_are_a_list_of_headings_that_link_to_the_nodes(self):
        self.open("/", ".km-node-card")
        stops = self.check_page(("heading", "Server List"), ("list", "Server List"), ("group", "View Mode"),
                                ("radiogroup", "Group"))
        servers = ["Tokyo web", "Berlin db", "Lima backup"]
        inside = ("list", "Server List")
        self.assertEqual(len(self.find("listitem", within=inside)), 3)
        self.assertEqual(self.names("heading", inside), servers)
        self.assertEqual(stops, [
            ("link", "Screen reader panel"), ("link", "GitHub"),
            *(("button", name) for name in ("Appearance", "Accent color", "Language", "Login", "Status Settings")),
            ("textbox", STRINGS["search"]["placeholder"]), ("button", "Cards"), ("button", "Table"), ("radio", "All"),
            # The name only: the whole card used to be the link, price, tags and all.
            *(stop for server in servers for stop in (("link", server), ("button", f"Chart: {server}"))),
        ])

    def test_home_settings_are_labelled(self):
        self.open("/", ".km-node-card")
        self.activate("button", "Status Settings", "Enter")
        self.page.get_by_role("dialog", name="Status Settings", exact=True).wait_for()
        switches = self.names("switch", ("dialog", "Status Settings"))
        self.assertEqual(len(switches), 5)
        self.assertNotIn("", switches)

    def test_home_search_and_group_say_how_many_servers_are_left(self):
        self.open("/", ".km-node-card")
        self.page.get_by_role("textbox", name=STRINGS["search"]["placeholder"], exact=True).focus()
        self.page.keyboard.type("tok")
        self.wait_for_words("Found 2 server out of 3", "Found 1 server out of 3")
        self.page.keyboard.press("Control+A")
        self.page.keyboard.press("Delete")
        self.page.locator(".km-node-card").nth(2).wait_for()
        self.assert_silent()
        self.choose("All", "ArrowRight", "Asia")
        self.wait_for_words("Found 2 server out of 3")
        self.assertEqual(self.one("radio", "Asia").get("checked"), "true")

    def test_home_slash_searches_only_outside_of_other_fields(self):
        self.open("/", ".km-node-card")
        self.press("/")
        self.wait_for_focus("textbox", STRINGS["search"]["placeholder"])
        self.page.get_by_role("button", name="Login", exact=True).click()
        password = self.page.locator("input[type=password]")
        password.click()
        self.page.keyboard.type("a/b")
        self.assertEqual(password.input_value(), "a/b")

    def test_home_view_buttons_and_table(self):
        self.open("/", ".km-node-card")
        self.assertEqual([self.one("button", name).get("pressed") for name in ("Cards", "Table")], ["true", "false"])
        self.activate("button", "Table")
        self.page.locator("tbody tr").nth(2).wait_for()
        self.assertEqual([self.one("button", name).get("pressed") for name in ("Cards", "Table")], ["false", "true"])
        self.check_page(("table", "Server List"))
        headers = self.names("columnheader")
        self.assertEqual(headers[:2], ["Details", "Node Name"])
        buttons = self.names("button", ("table", "Server List"))
        self.assertEqual([name for name in buttons if not name.startswith("Details: ")], headers[1:])
        self.assertEqual(self.names("link", ("table", "Server List")), ["Tokyo web", "Berlin db", "Lima backup"])

    def test_home_table_sorts_and_expands_with_the_keyboard(self):
        self.open_table()
        header = self.page.get_by_role("columnheader", name="Node Name", exact=True)
        rows = self.page.locator("tbody a")
        self.activate("button", "Node Name")
        self.assertEqual(rows.all_inner_texts(), ["Berlin db", "Lima backup", "Tokyo web"])
        self.assertEqual(header.get_attribute("aria-sort"), "ascending")
        self.press("Space")
        self.assertEqual(rows.all_inner_texts(), ["Tokyo web", "Lima backup", "Berlin db"])
        self.assertEqual(header.get_attribute("aria-sort"), "descending")
        self.assertEqual(self.page.locator("th[aria-sort$=scending]").count(), 1)
        self.assertEqual(self.focused(), ("button", "Node Name"))
        self.assertIs(self.one("button", "Details: Tokyo web").get("expanded"), False)
        self.activate("button", "Details: Tokyo web")
        self.page.locator("tbody .km-details-grid").wait_for()
        self.assertTrue(self.one("button", "Details: Tokyo web").get("expanded"))

    def test_home_reports_do_not_talk(self):
        self.open_table()
        self.focus("link", "Tokyo web")
        self.wait_for_reports("tbody")
        self.assert_silent()
        self.assertEqual(self.focused(), ("link", "Tokyo web"))

    def test_home_link_says_which_page_it_opened(self):
        self.open("/", ".km-node-card")
        self.activate("link", "Tokyo web", "Enter")
        self.page.wait_for_url("**/instance/**")
        self.wait_for_words("Tokyo web")

    def test_home_chart_without_data_says_so(self):
        self.open("/", ".km-node-card")
        self.activate("button", "Chart: Lima backup", "Enter")
        self.wait_for_words("No data")
        self.one("dialog", "Chart: Lima backup")

    # The charts of a node

    def wait_for_reports(self, selector):
        """Until the text in `selector` has changed twice, so at least two reports have arrived."""
        self.page.evaluate("""selector => {
            const element = document.querySelector(selector);
            let last = element.textContent;
            window.__reports = 0;
            new MutationObserver(() => {
                if (element.textContent !== last) { last = element.textContent; window.__reports += 1; }
            }).observe(element, { subtree: true, childList: true, characterData: true });
        }""", selector)
        self.page.wait_for_function("window.__reports >= 2")

    def value(self, before=None):
        """What the plot with the focus says, once that is no longer `before`."""
        read = "document.activeElement.getAttribute('aria-valuetext')"
        self.page.wait_for_function(f"before => ![null, before].includes({read})", arg=before)
        return self.page.evaluate(read)

    def test_node_page_has_landmarks_and_named_controls(self):
        self.open_node()
        self.check_page(("heading", "Tokyo web"), ("navigation", "Server List"), ("radiogroup", "Range"),
                        ("button", "Help: Sampling algorithm"), ("button", "Help: EWMA"),
                        ("combobox", "Sampling algorithm"), ("combobox", "Add chart"))
        current = self.page.locator("nav [aria-current=page]")
        self.assertEqual(current.all_inner_texts(), ["Tokyo web"])
        for chart in ("CPU", "Memory", "Disk", "Network", "Latency"):
            self.one("heading", chart)
            self.one("radiogroup", f"Size: {chart}")
            for action in ("Move", "Delete", "Hide All"):
                self.one("button", f"{action}: {chart}")

    def test_node_plots_are_named_sliders_that_say_how_to_read_them(self):
        self.open_node()
        plots = self.find("slider")
        self.assertEqual([plot["name"] for plot in plots][:3], ["CPU: CPU, Load", "Memory: RAM, Swap", "Disk"])
        self.assertEqual(len(plots), 5)
        self.assertEqual({plot.get("roledescription") for plot in plots}, {"Chart"})
        self.assertEqual({plot.get("description") for plot in plots}, {STRINGS["chart"]["keyboardHint"]})

    def test_node_plot_reads_a_point_per_key_and_no_report_in_between(self):
        self.open_node()
        self.focus("combobox", "Add metric: CPU")
        self.press("Tab")
        self.assertEqual(self.focused(), ("slider", "CPU: CPU, Load"))
        point = MOMENT + r", CPU \d+\.\d\d%, Load \d+\.\d\d"
        first = self.value()
        self.assertRegex(first, f"^{point}$")
        self.press("ArrowRight")
        second = self.value(before=first)
        self.assertRegex(second, f"^{point}$")
        self.wait_for_reports(".km-load-chart-canvas")
        self.assertEqual(self.value(), second)
        self.assert_silent()

    def test_node_summary_table_holds_the_plotted_figures(self):
        self.open_node()
        table = ("table", "CPU, plotted values")
        self.one(*table)
        self.assertEqual([name for name in self.names("columnheader", table) if name],
                         ["Latest", "Minimum", "Maximum", "Average"])
        self.assertEqual(self.names("rowheader", table), ["CPU", "Load"])
        cells = [name for name in self.names("cell", table) if name]
        self.assertEqual(len(cells), 8)
        for cell in cells[:4]:
            self.assertRegex(cell, r"^\d+\.\d\d%$")

    def test_node_series_switch_changes_the_plot_and_its_summary(self):
        self.open_node()
        self.assertEqual(self.one("button", "Load").get("pressed"), "true")
        self.activate("button", "Load")
        self.assertEqual(self.one("button", "Load").get("pressed"), "false")
        self.one("slider", "CPU")
        self.assertEqual(self.names("rowheader", ("table", "CPU, plotted values")), ["CPU"])
        self.activate("button", "Hide All: CPU")
        self.assertEqual(self.focused(), ("button", "Show All: CPU"))

    def test_node_range_says_when_its_charts_are_there(self):
        self.open_node()
        self.choose("RealTime", "ArrowRight", "10 Minutes")
        self.wait_for_words("Loading", "Charts: 10 Minutes")
        self.assertEqual(self.focused(), ("radio", "10 Minutes"))
        self.assertEqual(self.one("radio", "10 Minutes").get("checked"), "true")

    def test_node_custom_range_names_its_error(self):
        self.open_node()
        self.choose("RealTime", "End", "Custom range")
        self.wait_for_words("Loading", "Charts: Custom range")
        self.one("group", "Custom range")
        start, end = (self.page.get_by_label(name, exact=True) for name in ("Start time", "End time"))
        self.assertEqual([field.get_attribute("aria-invalid") for field in (start, end)], ["false", "false"])
        end.fill("2020-01-01T00:00")
        self.activate("button", "Query")
        self.wait_for_words("Start time must be earlier than end time")
        self.assertEqual([field.get_attribute("aria-invalid") for field in (start, end)], ["true", "true"])

    def test_node_deleting_keeps_the_focus_near_and_says_what_went(self):
        self.open_node()
        self.activate("button", "Remove metric: Load")
        self.wait_for_words("CPU, Load: Deleted")
        self.wait_for_focus("combobox", "Add metric: CPU")
        self.activate("button", "Delete: CPU")
        self.wait_for_words("Chart CPU: Deleted")
        self.wait_for_focus("button", "Delete: Memory")

    def test_node_chart_can_be_moved_with_the_keyboard(self):
        self.open_node()
        headings = self.page.locator(".km-load-chart-canvas h2")
        self.assertEqual(headings.all_inner_texts()[:2], ["CPU", "Memory"])
        # In a toolbar Orca leaves the arrow keys to the page; next to a plain button it does not.
        handle = self.one("button", "Move: CPU", ("toolbar", "CPU"))
        self.assertEqual(handle.get("description"), STRINGS["chart"]["dragInstructions"])
        self.activate("button", "Move: CPU")
        self.wait_for_words("CPU: position 1 of 5")
        # dnd-kit listens for the keys a moment after that. A key within 20 ms can be lost.
        self.page.wait_for_timeout(250)
        self.press("ArrowRight")
        self.wait_for_words("CPU: position 2 of 5")
        self.press("Space")
        self.wait_for_words("CPU dropped at position 2 of 5")
        self.assertEqual(headings.all_inner_texts()[:2], ["Memory", "CPU"])
        self.wait_for_focus("button", "Move: CPU")

    def test_node_help_opens_named_and_gives_the_focus_back(self):
        self.open_node()
        self.page.locator("[aria-label^='Example TCP'][aria-label$=Details]").wait_for()
        details = next(name for name in self.names("button") if name.endswith("Details"))
        for name, text in (("Help: EWMA", ""), (details, r"^Failed rounds ?: \d+\.\d% ?, Minimum ?: \d+\.\d ms ?, ")):
            with self.subTest(name):
                self.activate("button", name, "Enter")
                self.wait_for_focus("dialog", name)
                self.assertRegex(self.one("dialog", name).get("description"), text or r"\w+ \w+")
                self.press("Escape")
                self.wait_for_focus("button", name)

    def test_node_help_under_the_pointer_leaves_the_focus_alone(self):
        self.open_node()
        self.focus("combobox", "Sampling algorithm")
        self.page.get_by_role("button", name="Help: EWMA", exact=True).hover()
        self.page.get_by_role("dialog", name="Help: EWMA", exact=True).wait_for()
        self.assertEqual(self.focused(), ("combobox", "Sampling algorithm"))

    def test_node_link_in_the_list_says_which_page_it_opened(self):
        self.open_node()
        link = ("link", "Region flag: DE Berlin db")
        self.activate(*link, "Enter")
        self.wait_for_words("Berlin db")
        self.assertEqual(self.focused(), link)

    def test_operator_home_page_has_one_link_to_the_settings(self):
        self.sign_in()
        self.open("/", ".km-node-card")
        stops = self.check_page(("heading", "Server List"))
        self.assertEqual([stop for stop in stops if stop[1] == "Settings"], [("link", "Settings")])

    def test_operator_charts_have_landmarks_and_plots(self):
        self.sign_in()
        self.panel.wait_for_metrics(hours=1)
        self.open(f"/admin/servers/{self.panel.nodes['Tokyo web']['uuid']}/charts", "[role=slider]")
        self.check_page(("navigation", "Menu"), ("radiogroup", "Range"))
        self.focus("slider", "CPU: CPU, Load")
        self.assertRegex(self.value(), f"^{MOMENT}, CPU ")

    def test_operator_menu_says_which_page_it_opened(self):
        self.sign_in()
        self.open("/admin/servers", "[data-testid=node-row]")
        self.activate("link", "Dashboard", "Enter")
        self.page.wait_for_url("**/admin/dashboard")
        self.wait_for_words("Dashboard")
        self.assertEqual(self.focused(), ("link", "Dashboard"))

    # What is drawn over 24 hours. These sort last, because the first of them waits for the data.

    def test_stored_home_chart_opens_named(self):
        self.panel.wait_for_metrics(hours=24)
        self.open("/", ".km-node-card")
        button = "Chart: Tokyo web"
        self.activate("button", button, "Enter")
        self.wait_for_words("Example TCP protocol:tcp")
        self.one("dialog", button)
        self.one("button", "Help: EWMA", ("dialog", button))
        self.one("table", "Latency, plotted values", ("dialog", button))
        self.page.get_by_role("slider", name="Latency: Example TCP protocol:tcp", exact=True).focus()
        self.assertRegex(self.value(), "^" + MOMENT + r", Example TCP protocol:tcp \d+ ms$")
        self.press("Escape")
        self.wait_for_focus("button", button)

    def test_stored_dashboard_has_landmarks_and_headings(self):
        self.open_dashboard()
        self.check_page(("navigation", "Menu"), ("heading", "Dashboard"))
        self.assertEqual(self.page.locator("nav [aria-current=page]").all_inner_texts(), ["Dashboard"])
        headings = self.names("heading")
        for heading in ("Database usage", "Expiring soon", "Last 24h traffic", "Top CPU usage", "Top memory usage"):
            self.assertIn(heading, headings)
        self.one("button", "I've renewed: Tokyo web")
        for ranking in ("Top CPU usage", "Top memory usage"):
            for server in ("Tokyo web", "Berlin db"):
                self.one("button", f"View 24h chart: {server}, {ranking}")

    def test_stored_dashboard_refresh_says_when_it_is_done(self):
        self.open_dashboard()
        self.activate("button", "Refresh")
        self.wait_for_words("Loading", "Done")
        self.assertEqual(self.focused(), ("button", "Refresh"))

    def test_stored_dashboard_traffic_plot_and_summary(self):
        self.open_dashboard()
        series = ["Upload rate", "Download rate", "Upload cumulative", "Download cumulative"]
        self.focus("slider", f"Last 24h traffic: {', '.join(series)}")
        self.assertRegex(self.value(), "^" + MOMENT + r", Upload rate \d.*, Download cumulative \d")
        self.assertEqual(self.names("rowheader", ("table", "Last 24h traffic, plotted values")), series)

    def test_stored_dashboard_node_chart_opens_named(self):
        self.open_dashboard()
        button, name = "View 24h chart: Tokyo web, Top CPU usage", "Tokyo web, Top CPU usage"
        self.activate("button", button, "Enter")
        self.wait_for_words("Average CPU")
        self.one("dialog", button)
        self.press("Tab")
        self.wait_for_focus("slider", f"{name}: Average CPU")
        # It starts 24 hours ago, when the nodes had not reported anything yet.
        self.assertRegex(self.value(), f"^{MOMENT}, No data$")
        point = self.value()
        for _ in range(240):
            if "No data" not in point:
                break
            self.press("ArrowRight")
            point = self.value(before=point)
        self.assertRegex(point, f"^{MOMENT}" + r", Average CPU \d+")
        self.one("table", f"{name}, plotted values")
        self.press("Escape")
        self.wait_for_focus("button", button)

    def test_stored_dashboard_renewal_keeps_the_focus_near(self):
        self.open_dashboard()
        self.activate("button", "I've renewed: Tokyo web")
        self.wait_for_focus("heading", "Expiring soon")
        self.assertEqual(self.find("button", "I've renewed: Tokyo web"), [])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--panel-binary", required=True, type=Path)
    args, rest = parser.parse_known_args()
    PanelAccessibilityTest.binary = args.panel_binary.resolve(strict=True)
    unittest.main(argv=[sys.argv[0], *rest], verbosity=2)
