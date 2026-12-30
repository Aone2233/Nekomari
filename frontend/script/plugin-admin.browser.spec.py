"""Mounted plugin administration regression: python script/plugin-admin.browser.spec.py."""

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


def plugin(short, **fields):
    return {"short": short, "name": short.capitalize(), "version": "1.0.0",
            "enabled": False, "running": False, **fields}


def configurable(short, value):
    items = [{"key": "greeting", "name": "Greeting", "type": "string"}]
    return (plugin(short, configuration={"type": "managed", "data": items}),
            {"configuration": {"type": "managed", "data": items}, "data": {"greeting": value}})


class PluginAdminBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/plugin-admin.browser.html"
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
                    raise RuntimeError("Vite exited before the plugin fixture was ready")
                try:
                    with urlopen(cls.url, timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("Plugin fixture did not become ready")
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

    def open(self, name, **panel):
        page = self.browser.new_page(viewport={"width": 1100, "height": 800})
        self.addCleanup(page.close)
        errors = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        self.addCleanup(lambda: self.assertEqual(errors, []))
        self.requests = []
        page.on("request", lambda request: self.requests.append(request.url))
        page.goto(self.url)
        page.wait_for_function("() => window.mount")
        page.evaluate("panel => Object.assign(window.panel, panel)", panel)
        page.evaluate("name => window.mount(name)", name)
        return page

    def test_market_install_that_fails_late_shows_the_installed_plugin(self):
        page = self.open("market", answers={"install": {
            "error": "plugin reinstalled but reload failed", "then": [plugin("demo", version="2.0.0")]}})
        page.get_by_role("button", name="Install").click()
        expect(page.get_by_text("plugin reinstalled but reload failed")).to_be_visible()
        expect(page.get_by_text("Installed", exact=True)).to_be_visible()
        self.assertGreater(page.evaluate("window.panel.navigationRefreshes"), 0)

    def test_market_uninstall_updates_the_menu(self):
        page = self.open("market", plugins=[plugin("demo", version="2.0.0")],
                         answers={"admin:deletePlugin": {"then": []}})
        page.get_by_role("button", name="Uninstall").click()
        page.get_by_role("dialog").get_by_role("button", name="Uninstall").click()
        expect(page.get_by_text("Installed", exact=True)).to_be_hidden()
        self.assertGreater(page.evaluate("window.panel.navigationRefreshes"), 0)

    def test_failed_delete_shows_the_stopped_plugin(self):
        page = self.open("plugins", plugins=[plugin("demo", enabled=True, running=True)],
                         answers={"admin:deletePlugin": {"error": "directory is busy", "then": [plugin("demo")]}})
        expect(page.get_by_text("Running")).to_be_visible()
        page.get_by_role("button", name="Delete plugin").click()
        page.get_by_role("dialog").get_by_role("button", name="Delete").click()
        expect(page.get_by_text("directory is busy")).to_be_visible()
        expect(page.get_by_text("Stopped")).to_be_attached()
        self.assertGreater(page.evaluate("window.panel.navigationRefreshes"), 0)

    def test_approval_lists_the_permissions_of_the_installed_version(self):
        page = self.open("plugins", plugins=[plugin("demo", permissions={"allowRoutes": True})],
                         answers={"admin:setPluginEnabled": {"value": {"requires_approval": True}}})
        toggle = page.get_by_role("switch", name="Enable plugin")
        expect(toggle).to_be_visible()
        # Another session installs a new version while this page is open.
        page.evaluate("plugins => { window.panel.plugins = plugins; }",
                      [plugin("demo", permissions={"allowRoutes": True, "allowExec": True}, own_html=True)])
        toggle.click()
        dialog = page.get_by_role("dialog", name="Permission required")
        expect(dialog.get_by_text("Register HTTP routes")).to_be_visible()
        expect(dialog.get_by_text("Execute child processes")).to_be_visible()
        expect(dialog.get_by_text("Show its own pages and HTML")).to_be_visible()

    def test_settings_text_runs_only_when_the_server_says_so(self):
        outside = "http://text.invalid/"
        text = (f'<b id="toast" class="fixed inset-0" style="position:fixed" onclick="alert(1)">Read me</b>'
                f'<a href="{outside}docs" target="_blank">Manual</a> <a href="javascript:alert(1)">Trap</a>'
                f'<img src="{outside}a.png"><img src="x" onerror="window.imageRan = true"><style>b{{color:red}}</style>'
                f'<svg><image href="{outside}b.png"/></svg><form action="/"><button>Send</button></form>'
                f'<iframe title="Settings" srcdoc="<script>parent.frameRan = true</script>"></iframe>')
        items = [{"name": "<strong>Keep</strong> <code>30</code> days.", "type": "textbox"},
                 {"name": text, "type": "textbox"}, {"key": "greeting", "name": "Greeting", "type": "string"}]
        demo = plugin("demo", configuration={"type": "managed", "data": items})
        hint = "Shown without scripts, frames and styling"
        for run_html in (None, False, True):
            answer = {"configuration": demo["configuration"], "data": {}}
            if run_html is not None:
                answer["run_html"] = run_html
            page = self.open("config", plugins=[demo], configurations={"demo": answer})
            page.get_by_role("button", name="Demo").click()
            formatted, box = (page.locator(".km-config-textbox").nth(index) for index in range(2))
            expect(box.get_by_text("Read me")).to_be_visible()
            self.assertEqual(formatted.inner_html(), items[0]["name"])
            if run_html:
                page.wait_for_function("() => window.imageRan && window.frameRan")
                expect(page.get_by_text(hint)).to_have_count(0)
                expect(box.get_by_title("Settings")).to_be_attached()
                continue
            expect(page.get_by_text(hint)).to_have_count(1)
            page.wait_for_timeout(300)
            self.assertEqual(box.inner_html(), '<b>Read me</b>'
                             f'<a href="{outside}docs" target="_blank">Manual</a> <a>Trap</a>Send')
            self.assertFalse(page.evaluate("Boolean(window.imageRan || window.frameRan)"))
            self.assertEqual([url for url in self.requests if url.startswith(outside)], [])

    def test_late_configuration_does_not_reach_another_plugin(self):
        slow, slow_configuration = configurable("slow", "from slow")
        fast, fast_configuration = configurable("fast", "from fast")
        page = self.open("config", plugins=[slow, fast], held=["slow"],
                         configurations={"slow": slow_configuration, "fast": fast_configuration})
        page.get_by_role("button", name="Slow").click()
        page.get_by_role("button", name="Fast").click()
        field = page.locator("#greeting input")
        expect(field).to_have_value("from fast")
        page.evaluate("() => window.panel.release('slow')")
        page.wait_for_timeout(200)
        expect(field).to_have_value("from fast")
        page.get_by_role("button", name="common.save").click()
        page.wait_for_function("() => window.panel.calls.some(call => call.method === 'admin:setPluginConfiguration')")
        self.assertEqual(page.evaluate("() => window.panel.calls.at(-1).params"),
                         {"short": "fast", "data": {"greeting": "from fast"}})
        # Selecting the plugin again reads its values again.
        page.evaluate("() => { window.panel.configurations.fast.data.greeting = 'changed'; }")
        page.get_by_role("button", name="Fast").click()
        expect(field).to_have_value("changed")

    def test_form_shows_the_selection_the_panel_answers_with(self):
        page = self.open("form")
        expect(page.get_by_text("Tokyo")).to_be_visible()

    def test_number_field_keeps_the_text_while_typing(self):
        page = self.open("form")
        number = page.locator("#factor input")
        number.press_sequentially("1.05")
        expect(number).to_have_value("1.05")
        self.assertEqual(page.evaluate("window.panel.values.factor"), 1.05)

    def test_icons_neither_run_scripts_nor_load_other_resources(self):
        run = "window.scriptRan = true"
        svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8">{}</svg>'
        outside = "http://icons.invalid/"
        icons = {
            "/plain.svg": '<?xml version="1.0"?><!-- drawn by hand -->' + svg.format(
                '<defs><linearGradient id="g"><stop offset="1" stop-color="red"/></linearGradient></defs>'
                '<style>.shape{fill:currentColor}</style>'
                '<path class="shape" stroke="url(#g)" d="M0 0h8v8z"/>'),
            "/comment.svg": svg.format(f'<!--><img src="x" onerror="{run}">-->'),
            "/cdata.svg": svg.format(f'<title><![CDATA[><img src="x" onerror="{run}">]]></title>'),
            "/event.svg": svg.format(f'<image href="x" onerror="{run}"/><animate onbegin="{run}" dur="1s"/>'),
            "/html.svg": svg.format(
                f'<h:img xmlns:h="http://www.w3.org/1999/xhtml" src="x" onerror="{run}"/>'
                '<h:meta xmlns:h="http://www.w3.org/1999/xhtml" http-equiv="refresh" content="0;url=about:blank"/>'),
            "/load.svg": svg.format(
                f'<style>@import "{outside}a.css";</style>'
                f'<style>.shape{{fill:u\\72l({outside}b.svg)}}</style>'
                f'<image href="{outside}c.png"/><rect fill="url({outside}d.svg#g)" width="1" height="1"/>'),
        }
        page = self.open("icon", icons=icons)
        for name in icons:
            expect(page.get_by_role("img", name=name).locator("svg")).to_be_attached()
        page.wait_for_timeout(300)
        self.assertIsNone(page.evaluate("window.scriptRan ?? null"))
        self.assertEqual(page.url, self.url)
        self.assertEqual(page.locator("svg").locator("img, meta, animate, image[href]").count(), 0)
        self.assertEqual([url for url in self.requests if url.startswith(outside)], [])
        plain = page.get_by_role("img", name="/plain.svg")
        self.assertEqual(plain.locator("path").get_attribute("stroke"), "url(#g)")
        self.assertEqual(plain.locator("style, linearGradient").count(), 2)


if __name__ == "__main__":
    unittest.main()
