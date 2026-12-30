"""Mounted `/admin/settings/site`: a backup is downloaded and restored with a one-time code.

The server refuses both without one when the account has 2FA, so the page has to ask
before it starts either, and has to leave accounts without 2FA alone.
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


class SiteBackupBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/site-backup.browser.html"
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
                    raise RuntimeError("Vite exited before the site settings fixture was ready")
                try:
                    with urlopen(cls.url, timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("the site settings fixture did not become ready")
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

    def mount(self, two_factor):
        page = self.browser.new_page(viewport={"width": 1100, "height": 900})
        self.addCleanup(page.close)
        page.goto(f"{self.url}?twoFactor={int(two_factor)}")
        return page

    @staticmethod
    def click(page, card):
        page.locator(".km-setting-card").filter(has_text=card).get_by_role("button").click()

    def test_the_download_asks_for_a_code_and_sends_it(self):
        page = self.mount(two_factor=True)
        self.click(page, "Download backup")
        dialog = page.get_by_role("dialog", name="Download backup")
        field = dialog.get_by_label("One-time")
        expect(dialog.get_by_role("button", name="Confirm")).to_be_disabled()
        field.fill("111111")
        dialog.get_by_role("button", name="Cancel").click()
        expect(dialog).to_have_count(0)
        self.assertEqual(page.evaluate("window.__opened"), [])

        self.click(page, "Download backup")
        expect(field).to_have_value("")
        field.fill(" 123456 ")
        field.press("Enter")
        expect(dialog).to_have_count(0)
        self.assertEqual(page.evaluate("window.__opened"), ["/api/admin/download/backup?2fa_code=123456"])

    def test_an_account_without_2fa_is_not_asked(self):
        page = self.mount(two_factor=False)
        self.click(page, "Download backup")
        self.assertEqual(page.evaluate("window.__opened"), ["/api/admin/download/backup"])
        self.click(page, "Restore backup")
        self.assertIsNone(self.restore(page))

    def test_restoring_sends_the_code_with_the_upload(self):
        page = self.mount(two_factor=True)
        self.click(page, "Restore backup")
        dialog = page.get_by_role("dialog", name="Restore backup")
        dialog.get_by_label("One-time").fill("654321")
        dialog.get_by_role("button", name="Confirm").click()
        self.assertEqual(self.restore(page), "654321")
        self.assertEqual(page.evaluate("window.__opened"), [])

    def restore(self, page):
        """Picks an archive and returns the code that its upload was started with."""
        page.locator("input[type=file]").set_input_files(
            {"name": "backup.zip", "mimeType": "application/zip", "buffer": b"PK"})
        page.get_by_text("refused by the fixture").wait_for()
        [start] = page.evaluate("window.__uploads")
        self.assertEqual(start["path"], "/api/admin/upload/init")
        return start["code"]


if __name__ == "__main__":
    unittest.main(verbosity=2)
