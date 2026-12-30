"""Mounted `/admin/users` UI: tiers, the last-admin rule, and self-deletion.

The page is the only place a tier can be changed, and what matters is what it does
with a *refusal*: the server enforces the last-admin rule and the self-deletion
rule, so the page must not offer a control that is certain to be refused, and must
show the reason when one is.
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


class UsersPageBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/users.browser.html"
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
                    raise RuntimeError("Vite exited before the users fixture was ready")
                try:
                    with urlopen(cls.url, timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("the users fixture did not become ready")
            cls.playwright = sync_playwright().start()
            cls.browser = cls.playwright.chromium.launch(headless=True)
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

    def setUp(self):
        self.page = self.browser.new_page(viewport={"width": 1100, "height": 900})
        self.errors = []
        self.page.on("pageerror", lambda error: self.errors.append(str(error)))

    def tearDown(self):
        self.page.close()
        self.assertEqual(self.errors, [])

    def open(self, query=""):
        self.page.goto(self.url + query)
        # The page heading, not the sidebar's menu label of the same name: the
        # fixture mounts the page alone, but `exact=True` still matched two nodes
        # once the title rendered.
        expect(self.page.get_by_role("table").or_(self.page.get_by_text("Only an admin"))).to_be_visible()

    def rows(self):
        return self.page.locator("table tbody tr")

    def calls(self):
        return self.page.evaluate("window.__usersCalls")

    def test_renders_every_account_with_its_role(self):
        self.open()
        self.assertEqual(self.rows().count(), 3)
        body = self.page.locator("table tbody").inner_text()
        for name in ("signed-in", "other-admin", "a-viewer"):
            self.assertIn(name, body)
        # The signed-in account is marked, so an operator can find their own row.
        self.assertIn("you", body)

    def test_last_admin_controls_are_disabled_before_the_click(self):
        # One admin: demoting or deleting it would leave the panel with none.
        self.open("?admins=1")
        self.assertEqual(self.rows().count(), 2)
        # The select for the admin row must be disabled, so the refusal is not a
        # surprise after the click.
        disabled = self.page.evaluate(
            """() => [...document.querySelectorAll('table tbody tr')]
                 .map(row => ({ text: row.innerText, disabled: !!row.querySelector('button[disabled]') }))"""
        )
        admin_row = next(row for row in disabled if "signed-in" in row["text"])
        self.assertTrue(admin_row["disabled"], "the last admin's delete control was enabled")
        self.assertIn("cannot be removed or demoted", self.page.inner_text("body"))

    def test_self_deletion_is_refused_with_a_readable_reason(self):
        self.open("?selfDelete=1")
        # Two admins, so the last-admin rule does not apply: this is specifically
        # the "you are signed in as this account" guard.
        row = self.rows().filter(has_text="signed-in").first
        row.locator("button").last.click()
        expect(self.page.get_by_text("cannot delete the account you are signed in as")).to_be_visible()
        # And nothing was deleted.
        self.assertEqual(self.rows().count(), 3)

    def test_deleting_another_account_succeeds(self):
        self.open()
        row = self.rows().filter(has_text="a-viewer").first
        row.locator("button").last.click()
        expect(self.page.get_by_text("Account deleted.")).to_be_visible()
        self.assertEqual(self.rows().count(), 2)

    def test_creating_an_account_asks_for_a_code_only_with_2fa(self):
        for two_factor in (False, True):
            self.open("?twoFactor=1" if two_factor else "")
            self.page.get_by_role("button", name="New account").click()
            dialog = self.page.get_by_role("dialog")
            save = dialog.get_by_role("button", name="Save")
            code = dialog.get_by_label("one-time password")
            fields = dialog.locator("input:not([autocomplete=one-time-code])")
            fields.nth(0).fill("newcomer")
            fields.nth(1).fill("Newcomer-Passw0rd")
            if two_factor:
                expect(save).to_be_disabled()
                code.fill("000000")
                save.click()
                expect(self.page.get_by_text("Invalid 2FA code")).to_be_visible()
                # The code is spent, what was typed besides it is not.
                expect(code).to_have_value("")
                expect(fields.nth(0)).to_have_value("newcomer")
                self.assertEqual(self.rows().count(), 3)
                code.fill("123456")
            else:
                expect(code).to_have_count(0)
            save.click()
            expect(self.page.get_by_text("Account created.")).to_be_visible()
            expect(self.rows()).to_have_count(4)
            sent = [call["params"].get("2fa_code") for call in self.calls() if call["method"] == "admin:createUser"]
            self.assertEqual(sent, ["000000", "123456"] if two_factor else [None])

    def test_changing_a_role_asks_for_a_code_only_with_2fa(self):
        for two_factor in (False, True):
            self.open("?twoFactor=1" if two_factor else "")
            role = self.rows().filter(has_text="a-viewer").get_by_role("combobox")
            dialog = self.page.get_by_role("dialog")

            def choose_admin():
                role.click()
                self.page.get_by_role("option", name="Admin").click()

            choose_admin()
            if two_factor:
                expect(dialog).to_contain_text("a-viewer: Viewer → Admin")
                dialog.get_by_role("button", name="Cancel").click()
                expect(dialog).to_have_count(0)
                expect(role).to_have_text("Viewer")
                self.assertNotIn("admin:setUserRole", [call["method"] for call in self.calls()])
                choose_admin()
                code = dialog.get_by_label("one-time password")
                save = dialog.get_by_role("button", name="Save")
                expect(save).to_be_disabled()
                code.fill("000000")
                save.click()
                expect(self.page.get_by_text("Invalid 2FA code")).to_be_visible()
                expect(code).to_have_value("")
                expect(dialog).to_contain_text("a-viewer: Viewer → Admin")
                code.fill("123456")
                code.press("Enter")
            expect(self.page.get_by_text("Role changed.")).to_be_visible()
            expect(dialog).to_have_count(0)
            expect(role).to_have_text("Admin")
            sent = [call["params"].get("2fa_code") for call in self.calls() if call["method"] == "admin:setUserRole"]
            self.assertEqual(sent, ["000000", "123456"] if two_factor else [None])

    def test_the_page_is_admin_only(self):
        # A viewer who reaches the URL by hand gets an explanation, not a table of
        # accounts they cannot manage.
        self.open("?role=viewer")
        self.assertIn("Only an admin can manage accounts", self.page.inner_text("body"))
        self.assertEqual(self.rows().count(), 0)
        self.assertEqual(self.calls(), [], "a viewer's page still called the account RPCs")


if __name__ == "__main__":
    unittest.main(verbosity=2)
