"""Mounted file-manager regressions: python script/file-manager.browser.spec.py."""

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


class FileManagerBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/file-manager.browser.html"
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
                    raise RuntimeError("Vite exited before file manager fixture was ready")
                try:
                    with urlopen(cls.url, timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("File manager fixture did not become ready")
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

    def open_page(self):
        page = self.browser.new_page(viewport={"width": 1200, "height": 800})
        page.goto(self.url)
        page.locator('[data-file-path="/alpha.txt"]').wait_for()
        return page

    def test_delete_cancel_enter_never_calls_delete(self):
        page = self.open_page()
        try:
            page.locator('[data-file-path="/alpha.txt"]').click()
            trigger = page.get_by_title("Delete", exact=True).first
            trigger.click()
            dialog = page.get_by_role("alertdialog", name="Delete")
            expect(dialog.get_by_role("button", name="Cancel")).to_be_focused()
            page.keyboard.press("Enter")
            expect(dialog).to_have_count(0)
            expect(trigger).to_be_focused()
            self.assertEqual([entry for entry in page.evaluate("fileFixture.calls()")
                              if entry["method"] == "admin:fileDelete"], [])
            self.assertEqual(page.locator('[data-file-path="/alpha.txt"]').count(), 1)
        finally:
            page.close()

    def test_editor_quick_open_cancel_enter_does_not_open_suggestion(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.setView('editor')")
            editor = page.get_by_role("dialog", name="/one.md")
            editor.wait_for()
            page.keyboard.press("Control+p")
            dialog = page.get_by_role("dialog", name="Go to File")
            path = dialog.get_by_role("combobox", name="Enter a file path")
            path.fill("/")
            expect(dialog.get_by_role("option", name="/alpha.txt")).to_be_visible()
            path.fill("/no-such-candidate")
            expect(path).to_have_attribute("aria-expanded", "false")
            self.assertIsNone(path.get_attribute("aria-activedescendant"))
            path.fill("/")
            expect(dialog.get_by_role("option", name="/alpha.txt")).to_be_visible()
            path.press("Tab")
            expect(dialog.get_by_role("button", name="Cancel")).to_be_focused()
            page.keyboard.press("Enter")
            expect(dialog).to_have_count(0)
            expect(editor).to_be_visible()
            page.wait_for_timeout(300)
            self.assertEqual([entry for entry in page.evaluate("fileFixture.calls()")
                              if entry["method"] == "admin:fileStat"], [])
        finally:
            page.close()

    def test_editor_go_to_position_restores_editor_focus(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.setView('editor')")
            editor = page.get_by_role("dialog", name="/one.md")
            editor.wait_for()
            monaco = page.locator(".monaco-editor [role=textbox][aria-roledescription=editor]")
            monaco.wait_for(state="attached", timeout=20000)
            monaco.focus()
            expect(monaco).to_be_focused()
            page.get_by_title("Go to Line/Column").click()
            dialog = page.get_by_role("dialog", name="Go to Line/Column")
            line = dialog.get_by_role("textbox", name="Line")
            expect(line).to_be_focused()
            line.fill("1")
            dialog.get_by_role("textbox", name="Column").fill("5")
            dialog.get_by_role("button", name="Confirm").click()
            expect(dialog).to_have_count(0)
            expect(monaco).to_be_focused()
            expect(page.get_by_title("Go to Line/Column")).to_have_text("Ln 1, Col 5")
            page.keyboard.type("X")
            expect(page.locator(".monaco-editor .view-lines")).to_contain_text("contXent of /one.md")
        finally:
            page.close()

    def test_editor_go_to_position_cancel_does_not_move_focus_to_editor(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.setView('editor')")
            trigger = page.get_by_title("Go to Line/Column")
            trigger.click()
            dialog = page.get_by_role("dialog", name="Go to Line/Column")
            expect(dialog.get_by_role("textbox", name="Line")).to_be_focused()
            page.keyboard.press("Escape")
            expect(dialog).to_have_count(0)
            expect(trigger).to_be_focused()
            expect(trigger).to_have_text("Ln 1, Col 1")
        finally:
            page.close()

    def test_editor_go_to_position_does_not_steal_new_focus(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.setView('editor')")
            trigger = page.get_by_title("Go to Line/Column")
            trigger.click()
            dialog = page.get_by_role("dialog", name="Go to Line/Column")
            expect(dialog.get_by_role("textbox", name="Line")).to_be_focused()
            page.evaluate("""() => {
                const clock = window.setTimeout.bind(window);
                window.setTimeout = (callback, delay, ...args) => {
                  const stack = new Error().stack || '';
                  return clock(callback, stack.includes('focus-scope') && delay === 0 ? 150 : delay, ...args);
                };
            }""")
            dialog.get_by_role("button", name="Confirm").click()
            expect(dialog).to_have_count(0)
            next_target = page.get_by_title("Undo", exact=True)
            next_target.focus()
            expect(next_target).to_be_focused()
            page.wait_for_timeout(250)
            expect(next_target).to_be_focused()
        finally:
            page.close()

    def test_editor_dialogs_say_why_they_stay_open(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.setView('editor')")
            page.get_by_role("dialog", name="/one.md").wait_for()
            page.keyboard.press("Control+p")
            dialog = page.get_by_role("dialog", name="Go to File")
            path = dialog.get_by_role("combobox", name="Enter a file path")
            for value in ("/no-such-directory/", " "):
                path.fill(value)
                dialog.get_by_role("button", name="Open", exact=True).click()
                expect(dialog.get_by_role("alert")).to_have_text("Enter the path of a file, not of a folder.")
                expect(path).to_be_focused()
                expect(path).to_have_attribute("aria-invalid", "true")
            page.keyboard.press("Escape")
            expect(dialog).to_have_count(0)

            trigger = page.get_by_title("Go to Line/Column")
            trigger.click()
            dialog = page.get_by_role("dialog", name="Go to Line/Column")
            column = dialog.get_by_role("textbox", name="Column")
            column.fill("end")
            column.press("Enter")
            expect(dialog.get_by_role("alert")).to_have_text("Enter a whole number.")
            expect(column).to_have_attribute("aria-invalid", "true")
            column.fill("3")
            expect(dialog.get_by_role("alert")).to_have_count(0)
            column.press("Enter")
            expect(dialog).to_have_count(0)
            expect(trigger).to_have_text("Ln 1, Col 3")
        finally:
            page.close()

    def test_focus_returns_after_a_dialog_from_a_menu(self):
        page = self.open_page()
        try:
            row = page.locator('[data-file-path="/alpha.txt"]')
            # An item with a target of its own keeps the focus there.
            row.click(button="right")
            page.get_by_role("menuitem", name="Rename", exact=True).click()
            expect(row.locator("input")).to_be_focused()
            row.locator("input").press("Escape")
            for item, role in (("Permissions", "dialog"), ("Delete", "alertdialog")):
                row.click()
                before = page.evaluate_handle("document.activeElement")
                self.assertNotEqual(before.evaluate("element => element.tagName"), "BODY")
                row.click(button="right")
                page.get_by_role("menuitem", name=item, exact=True).click()
                dialog = page.get_by_role(role, name=item)
                if item == "Permissions":
                    expect(dialog).to_have_accessible_description("Path: /alpha.txt")
                page.keyboard.press("Escape")
                expect(dialog).to_have_count(0)
                page.wait_for_function("element => document.activeElement === element", arg=before, timeout=5000)

            page.evaluate("fileFixture.setView('editor')")
            page.get_by_role("dialog", name="/one.md").wait_for()
            menu_button = page.get_by_role("button", name="File", exact=True)
            menu_button.focus()
            page.keyboard.press("Enter")
            page.evaluate("""() => addEventListener('focusout', ({ relatedTarget }) => {
                window.menuGaveFocusBack ||= Boolean(relatedTarget?.matches('[aria-haspopup=menu]'));
            })""")
            page.get_by_role("menuitem", name="Go to File").press("Enter")
            dialog = page.get_by_role("dialog", name="Go to File")
            # Once the menu has faded out, it gives the focus back to its button. The dialog has to
            # survive that, and closing it any earlier would not show where it returns the focus to.
            page.wait_for_function("window.menuGaveFocusBack", timeout=10000)
            expect(dialog.get_by_role("combobox")).to_be_focused()
            page.keyboard.press("Escape")
            expect(dialog).to_have_count(0)
            expect(menu_button).to_be_focused()
        finally:
            page.close()

    def test_focus_stays_nearby_when_the_opener_is_gone(self):
        page = self.open_page()
        try:
            page.locator('[data-file-path="/alpha.txt"]').click()
            trigger = page.get_by_title("Delete", exact=True).first
            trigger.focus()
            page.keyboard.press("Enter")
            dialog = page.get_by_role("alertdialog", name="Delete")
            dialog.get_by_role("button", name="Delete").press("Enter")
            expect(dialog).to_have_count(0)
            expect(trigger).to_be_disabled()
            expect(page.get_by_role("group", name="File Manager")).to_be_focused()

            page.evaluate("fileFixture.setView('editor')")
            editor = page.get_by_role("dialog", name="/one.md")
            monaco = page.locator(".monaco-editor [role=textbox][aria-roledescription=editor]")
            monaco.wait_for(state="attached", timeout=20000)
            monaco.focus()
            page.keyboard.type("X")
            editor.locator('[title="/one.md"]').get_by_role("button").last.click()
            page.get_by_role("alertdialog", name="Save changes?").get_by_role("button", name="Don't Save").click()
            expect(page.locator('.km-file-editor [title="/one.md"]')).to_have_count(0)
            expect(page.locator(".km-file-editor")).to_be_focused()
        finally:
            page.close()

    def test_tree_keeps_the_focus_when_the_deleted_row_goes(self):
        page = self.open_page()
        try:
            page.locator('[data-file-path="/alpha.txt"]').dblclick()
            row = page.locator('[data-tree-path="/drafts"]')
            row.click(button="right")
            page.get_by_role("menuitem", name="Delete", exact=True).click()
            # The new listing arrives after the dialog has returned the focus to the row.
            page.evaluate("fileFixture.holdList('A', '/')")
            page.get_by_role("alertdialog", name="Delete").get_by_role("button", name="Delete").press("Enter")
            expect(row).to_be_focused()
            page.wait_for_function("fileFixture.pendingList('A', '/')")
            page.evaluate("fileFixture.resolveList('A', '/', ['alpha.txt'])")
            expect(row).to_have_count(0)
            expect(page.get_by_role("group", name="Explorer")).to_be_focused()
        finally:
            page.close()

    def test_quick_open_announces_a_list_once_it_is_there(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.setView('editor')")
            page.locator('[data-tree-path="/alpha.txt"]').wait_for()
            page.evaluate("fileFixture.holdList('A', '/')")
            page.keyboard.press("Control+p")
            status = page.get_by_role("dialog", name="Go to File").get_by_role("status")
            page.wait_for_function("fileFixture.pendingList('A', '/')")
            # Longer than the dialog waits before it announces anything.
            page.wait_for_timeout(800)
            expect(status).to_have_text("")
            page.evaluate("fileFixture.resolveList('A', '/', ['one.md', 'one.md.bak'])")
            expect(status).to_have_text("2 results")
        finally:
            page.close()

    def test_rename_and_delete_refresh_the_actual_directory(self):
        page = self.open_page()
        try:
            page.locator('[data-file-path="/alpha.txt"]').click()
            page.get_by_title("Rename", exact=True).first.click()
            rename = page.locator('[data-file-path="/alpha.txt"] input')
            rename.fill("renamed.txt")
            rename.press("Enter")
            page.locator('[data-file-path="/renamed.txt"]').wait_for()
            self.assertEqual(
                [entry["params"] for entry in page.evaluate("fileFixture.calls()")
                 if entry["method"] == "admin:fileMove"],
                [{"uuid": "A", "source": "/alpha.txt", "destination": "/renamed.txt"}],
            )

            page.locator('[data-file-path="/renamed.txt"]').click()
            page.get_by_title("Delete", exact=True).first.click()
            dialog = page.get_by_role("alertdialog", name="Delete")
            dialog.get_by_text("Delete renamed.txt?").wait_for()
            dialog.get_by_role("button", name="Delete").click()
            page.locator('[data-file-path="/renamed.txt"]').wait_for(state="detached")
            self.assertEqual(
                [entry["params"] for entry in page.evaluate("fileFixture.calls()")
                 if entry["method"] == "admin:fileDelete"],
                [{"uuid": "A", "path": "/renamed.txt"}],
            )
            self.assertGreaterEqual(
                len([entry for entry in page.evaluate("fileFixture.calls()")
                     if entry["method"] == "admin:fileList" and entry["params"] == {"uuid": "A", "path": "/"}]),
                3,
            )
        finally:
            page.close()

    def test_ctrl_deselect_keeps_only_the_remaining_file_selected(self):
        page = self.open_page()
        try:
            alpha = page.locator('[data-file-path="/alpha.txt"]')
            drafts = page.locator('[data-file-path="/drafts"]')
            alpha.click()
            drafts.click(modifiers=["Control"])
            self.assertIn("bg-[#37373d]", alpha.get_attribute("class"))
            self.assertIn("bg-[#37373d]", drafts.get_attribute("class"))

            drafts.click(modifiers=["Control"])
            self.assertIn("bg-[#37373d]", alpha.get_attribute("class"))
            self.assertNotIn("bg-[#37373d]", drafts.get_attribute("class"))
            self.assertTrue(page.get_by_title("Rename", exact=True).first.is_enabled())

            alpha.click(button="right")
            menu = page.get_by_role("menu")
            menu.wait_for()
            self.assertEqual(menu.get_by_role("menuitem", name="Delete", exact=True).count(), 1)
            self.assertEqual(menu.get_by_role("menuitem", name="Rename", exact=True).count(), 1)
            menu.get_by_role("menuitem", name="Delete", exact=True).click()
            dialog = page.get_by_role("alertdialog", name="Delete")
            dialog.get_by_text("Delete alpha.txt?").wait_for()
            dialog.get_by_role("button", name="Delete").click()
            alpha.wait_for(state="detached")
            self.assertEqual(
                [entry["params"] for entry in page.evaluate("fileFixture.calls()")
                 if entry["method"] == "admin:fileDelete"],
                [{"uuid": "A", "path": "/alpha.txt"}],
            )
            self.assertEqual(drafts.count(), 1)
        finally:
            page.close()

    def test_old_directory_response_cannot_replace_new_node(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.holdList('A', '/slow')")
            path = page.get_by_role("textbox", name="Path")
            path.fill("/slow")
            path.press("Enter")
            page.wait_for_function("fileFixture.pendingList('A', '/slow')")
            page.evaluate("fileFixture.setNode('B')")
            page.locator('[data-file-path="/beta.txt"]').wait_for()
            page.evaluate("""async () => {
                fileFixture.resolveList('A', '/slow', ['stale.txt']);
                await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
            }""")
            self.assertEqual(path.input_value(), "/")
            self.assertEqual(page.locator('[data-file-path="/beta.txt"]').count(), 1)
            self.assertEqual(page.locator('[data-file-path="/slow/stale.txt"]').count(), 0)
        finally:
            page.close()

    def test_delayed_read_updates_its_tab_without_reactivating_it(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.holdRead('/one.md')")
            page.evaluate("fileFixture.setView('editor')")
            page.wait_for_function("fileFixture.pendingRead('/one.md')")
            page.locator('.km-file-editor [title="/one.md"] .animate-spin').wait_for()
            page.evaluate("fileFixture.setEditorFile('/two.md')")
            dialog = page.get_by_role("dialog", name="/two.md")
            dialog.wait_for()
            page.evaluate("fileFixture.resolveRead('/one.md', 'late first document')")
            page.locator('.km-file-editor [title="/one.md"] .animate-spin').wait_for(state="detached")
            self.assertEqual(dialog.get_attribute("aria-label"), "/two.md")
            self.assertEqual(page.locator('.km-file-editor [title="/one.md"]').count(), 1)
            self.assertEqual(page.locator('.km-file-editor [title="/two.md"]').count(), 1)
        finally:
            page.close()

    def test_refresh_after_reconnect_ignores_a_prior_connection_response(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.holdList('A', '/')")
            page.get_by_title("Refresh", exact=True).first.click()
            page.wait_for_function("fileFixture.pendingList('A', '/')")
            page.evaluate("fileFixture.setConnected(false)")
            page.wait_for_function("document.querySelector('[data-testid=rpc-connection]').dataset.state === 'disconnected'")
            self.assertEqual(page.get_by_test_id("rpc-connection").get_attribute("data-state"), "disconnected")
            page.evaluate("""() => {
                fileFixture.setDirectory('A', '/', ['reconnected.txt']);
                fileFixture.setConnected(true);
            }""")
            page.wait_for_function("document.querySelector('[data-testid=rpc-connection]').dataset.state === 'connected'")
            page.get_by_title("Refresh", exact=True).first.click()
            page.locator('[data-file-path="/reconnected.txt"]').wait_for()
            page.evaluate("""async () => {
                fileFixture.resolveList('A', '/', ['stale.txt']);
                await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
            }""")
            self.assertEqual(page.locator('[data-file-path="/reconnected.txt"]').count(), 1)
            self.assertEqual(page.locator('[data-file-path="/stale.txt"]').count(), 0)
        finally:
            page.close()


if __name__ == "__main__":
    unittest.main()
