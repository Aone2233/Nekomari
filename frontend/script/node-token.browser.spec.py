"""Mounted regression for reading a node's agent token in the install and edit dialogs.

Run with `python script/node-token.browser.spec.py`.

The node list carries no token, so both dialogs ask the server for it. The fixture answers the way
`web/rpc/jsonrpc/transport.go` does and leaves the RPC client real; `web/router/node_token_test.go`
is the proof that the server answers that way.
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
TOKEN = "fixture-agent-token"
CODE = "123456"
ONE_TOO_MANY = "999999"
CODE_LABEL = "Please enter the one-time password from your authenticator app"
READ = {"method": "admin:getClientToken", "params": {"uuid": "node-a"}}


def read_with(code):
    return {**READ, "params": {**READ["params"], "2fa_code": code}}


class NodeTokenBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/node-token.browser.html"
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
                raise RuntimeError("Node token fixture did not become ready")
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
        self.page = self.browser.new_page(locale="en-US", viewport={"width": 1100, "height": 900})
        self.errors = []
        self.page.on("pageerror", lambda error: self.errors.append(str(error)))
        self.dialog = self.page.get_by_role("dialog")
        self.command = self.dialog.locator("textarea").last
        self.code = self.dialog.get_by_label(CODE_LABEL)
        self.confirm = self.dialog.get_by_role("button", name="Confirm", exact=True)

    def tearDown(self):
        try:
            self.assertEqual(self.errors, [])
        finally:
            self.page.close()

    def open(self, query=""):
        self.page.goto(f"{self.url}?{query}")
        expect(self.page.locator('a[href="/admin/servers/node-a/charts"]')).to_be_visible()

    def open_install(self):
        self.page.get_by_title("Install command", exact=True).click()
        expect(self.dialog.get_by_text("Install options", exact=True)).to_be_visible()

    def open_edit(self):
        self.page.get_by_title("Edit information", exact=True).click()
        expect(self.dialog.get_by_role("button", name="Save", exact=True)).to_be_visible()

    def close(self):
        self.page.keyboard.press("Escape")
        expect(self.dialog).to_have_count(0)

    def calls(self):
        return self.page.evaluate("fixture.calls")

    # -- install dialog -----------------------------------------------------

    def test_install_dialog_reads_the_token_each_time_it_opens(self):
        self.page.context.grant_permissions(["clipboard-read", "clipboard-write"])
        self.open()
        self.assertEqual(self.calls(), [])
        self.open_install()
        for platform in ("Linux", "Windows", "macOS", "Docker"):
            self.dialog.get_by_role("radio", name=platform, exact=True).click()
            self.assertIn(TOKEN, self.command.input_value(), platform)
        expect(self.code).to_have_count(0)
        self.dialog.get_by_role("button", name="Copy", exact=True).click()
        expect(self.page.get_by_text("Copied!")).to_be_visible()
        self.assertEqual(self.page.evaluate("navigator.clipboard.readText()"), self.command.input_value())
        # Every read is in the audit log, so an option must not cause another one.
        self.assertEqual(self.calls(), [READ])
        self.close()
        self.open_install()
        expect(self.command).to_be_visible()
        self.assertEqual(self.calls(), [READ, READ])

    def test_install_dialog_asks_for_a_code_and_takes_a_second_one_after_a_wrong_one(self):
        self.open("tfa=1")
        self.open_install()
        expect(self.code).to_be_visible()
        expect(self.command).to_have_count(0)
        expect(self.dialog.get_by_role("button", name="Copy", exact=True)).to_have_count(0)
        expect(self.dialog.get_by_role("alert")).to_have_count(0)
        expect(self.confirm).to_be_disabled()

        self.code.fill("000000")
        self.confirm.click()
        expect(self.dialog.get_by_role("alert")).to_contain_text("wrong or has expired")
        expect(self.code).to_have_value("")
        expect(self.command).to_have_count(0)

        # The options stay usable, and what was chosen before the code is in the command.
        self.dialog.get_by_role("radio", name="Docker", exact=True).click()
        self.code.fill(CODE)
        self.code.press("Enter")
        self.assertIn(TOKEN, self.command.input_value())
        self.assertIn("docker run", self.command.input_value())
        expect(self.code).to_have_count(0)
        self.assertEqual(self.calls(), [READ, read_with("000000"), read_with(CODE)])
        # The form had the focus and is gone; the next stop is the button it made room for.
        self.page.keyboard.press("Tab")
        expect(self.dialog.get_by_role("button", name="Copy", exact=True)).to_be_focused()

        self.close()
        self.open_install()
        expect(self.code).to_be_visible()
        expect(self.command).to_have_count(0)

    def test_after_too_many_codes_the_reader_is_told_to_wait(self):
        self.open("tfa=1")
        self.open_install()
        self.code.fill(ONE_TOO_MANY)
        self.code.press("Enter")
        expect(self.dialog.get_by_role("alert")).to_have_text(
            "RPC Error -32029: Too many 2FA attempts. Try again in 300 seconds.")
        expect(self.code).to_have_count(0)
        expect(self.command).to_have_count(0)
        # Asking again without a code costs no try, and brings the form back.
        self.dialog.get_by_role("button", name="Retry", exact=True).click()
        self.code.fill(CODE)
        self.code.press("Enter")
        self.assertIn(TOKEN, self.command.input_value())
        self.assertEqual(self.calls(), [READ, read_with(ONE_TOO_MANY), READ, read_with(CODE)])

    def test_a_code_is_sent_once(self):
        self.open("tfa=1")
        self.open_install()
        self.code.fill(CODE)
        self.page.evaluate("fixture.hold()")
        self.code.press("Enter")
        expect(self.code).to_have_value("")
        self.code.fill("654321")
        expect(self.confirm).to_be_disabled()
        self.code.press("Enter")
        self.page.evaluate("fixture.release()")
        expect(self.command).to_be_visible()
        self.assertEqual(self.calls(), [READ, read_with(CODE)])

    def test_a_failed_read_offers_a_retry_and_no_command(self):
        self.open()
        self.page.evaluate("fixture.setOffline(true)")
        self.open_install()
        expect(self.dialog.get_by_role("alert")).to_contain_text("Failed to fetch")
        expect(self.command).to_have_count(0)
        expect(self.dialog.get_by_role("button", name="Copy", exact=True)).to_have_count(0)
        self.page.evaluate("fixture.setOffline(false)")
        self.dialog.get_by_role("button", name="Retry", exact=True).click()
        self.assertIn(TOKEN, self.command.input_value())

    # -- edit dialog --------------------------------------------------------

    def test_edit_dialog_reads_the_token_only_when_asked(self):
        self.open("tfa=1")
        self.open_edit()
        show = self.dialog.get_by_role("button", name="Show token", exact=True)
        field = self.dialog.get_by_label("Token", exact=True)
        expect(field).to_have_count(0)
        self.assertEqual(self.calls(), [])
        show.click()
        expect(self.code).to_be_focused()
        self.page.keyboard.type(CODE)
        self.page.keyboard.press("Enter")
        expect(field).to_have_value(TOKEN)
        expect(field).to_be_focused()
        self.assertFalse(field.is_editable())
        self.assertEqual(self.calls(), [READ, read_with(CODE)])
        self.close()
        self.open_edit()
        expect(show).to_be_visible()
        expect(field).to_have_count(0)
        self.assertEqual(len(self.calls()), 2)

    # -- who gets the controls, and where they have to fit ------------------

    def test_a_viewer_gets_no_control_that_reads_the_token(self):
        for role, count in (("viewer", 0), ("operator", 1), ("admin", 1)):
            with self.subTest(role=role):
                self.open(f"as={role}")
                expect(self.page.get_by_title("Install command", exact=True)).to_have_count(count)
                expect(self.page.get_by_title("Edit information", exact=True)).to_have_count(count)

    def test_prompt_fits_a_phone_in_dark_chinese(self):
        # The edit dialog: the platform tabs alone make the install dialog wider than a phone.
        self.page.set_viewport_size({"width": 360, "height": 740})
        self.open("tfa=1&theme=dark&lang=zh_CN")
        self.page.get_by_title("编辑信息", exact=True).click()
        self.dialog.get_by_role("button", name="显示 Token", exact=True).click()
        code = self.dialog.get_by_label("请输入您的身份验证应用生成的动态口令")
        confirm = self.dialog.get_by_role("button", name="确认", exact=True)
        code.fill("000000")
        confirm.click()
        expect(self.dialog.get_by_role("alert")).to_contain_text("一次性口令错误或已过期")
        for control in (code, confirm):
            box = control.bounding_box()
            self.assertGreaterEqual(box["x"], 0)
            self.assertLessEqual(box["x"] + box["width"], 360)


if __name__ == "__main__":
    unittest.main(verbosity=2)
