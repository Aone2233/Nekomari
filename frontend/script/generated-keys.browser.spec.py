"""Mounted `/admin/settings/general` and `/admin/settings/site`: the keys behind "Generate".

One lets agents register, the other opens a private site. Both have to come from Web Crypto, and
a browser without it has to say so instead of making a key some other way.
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

# Web Crypto that counts up from zero, so that the key shows where it came from.
COUNTING = """() => {
  crypto.getRandomValues = (array) => {
    for (let i = 0; i < array.length; i++) array[i] = i;
    return array;
  };
}"""
MISSING = "() => { delete Crypto.prototype.getRandomValues; }"
REFUSAL = "This browser cannot generate a secure key. Try another browser."


class GeneratedKeysBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/generated-keys.browser.html"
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
                    raise RuntimeError("Vite exited before the generated keys fixture was ready")
                try:
                    with urlopen(cls.url, timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("the generated keys fixture did not become ready")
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

    def mount(self, name):
        page = self.browser.new_page(viewport={"width": 1100, "height": 900})
        self.addCleanup(page.close)
        page.goto(f"{self.url}?page={name}")
        return page

    def discovery(self):
        """The card of the auto-discovery key, its field and its "Generate" button."""
        page = self.mount("general")
        card = page.locator(".km-setting-card").filter(has_text="Auto discovery key")
        return page, card, card.get_by_role("textbox"), card.get_by_role("button", name="Generate")

    def share(self):
        """The card of the temporary share link, the field with the link and "Generate"."""
        page = self.mount("site")
        page.get_by_role("button", name="Temporary Share").click()
        card = page.locator(".km-setting-card").filter(has_text="Current Temporary Access Link").first
        return page, card.get_by_role("textbox").first, card.get_by_role("button", name="Generate")

    def saved(self, page):
        return page.evaluate("window.__saved")

    def test_the_discovery_key_comes_from_web_crypto(self):
        page, card, field, generate = self.discovery()
        expect(field).to_have_value("the-key-of-before")
        generate.click()
        expect(field).to_have_value(re.compile(r"^[A-Za-z0-9]{24}$"))
        page.evaluate(COUNTING)
        generate.click()
        expect(field).to_have_value("ABCDEFGHIJKLMNOPQRSTUVWX")
        self.assertEqual(self.saved(page), [])
        card.get_by_role("button", name="Save").click()
        expect(page.get_by_text("Settings Saved")).to_be_visible()
        self.assertEqual(self.saved(page), [{"auto_discovery_key": "ABCDEFGHIJKLMNOPQRSTUVWX"}])

    def test_the_share_key_comes_from_web_crypto(self):
        page, link, generate = self.share()
        expect(link).to_have_value("")
        generate.click()
        expect(link).to_have_value(re.compile(r"/\?temp_key=[A-Za-z0-9]{8}$"))
        page.evaluate(COUNTING)
        before = int(time.time())
        generate.click()
        expect(link).to_have_value(re.compile(r"/\?temp_key=ABCDEFGH$"))
        _, last = self.saved(page)
        self.assertEqual(last["tempory_share_token"], "ABCDEFGH")
        self.assertAlmostEqual(last["tempory_share_token_expire_at"], before + 3600, delta=60)

    def test_without_web_crypto_no_key_is_made(self):
        page, _, field, generate = self.discovery()
        page.evaluate(MISSING)
        generate.click()
        expect(page.get_by_text(REFUSAL)).to_be_visible()
        expect(field).to_have_value("the-key-of-before")
        self.assertEqual(self.saved(page), [])

        page, link, generate = self.share()
        page.evaluate(MISSING)
        generate.click()
        expect(page.get_by_text(REFUSAL)).to_be_visible()
        expect(link).to_have_value("")
        self.assertEqual(self.saved(page), [])


if __name__ == "__main__":
    unittest.main(verbosity=2)
