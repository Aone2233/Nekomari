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
# Chromium keeps Ctrl and Shift in the click that it makes of a space. Firefox does not.
SPACE_LIKE_FIREFOX = """() => addEventListener('click', (event) => {
    if (!event.isTrusted || event.detail || !(event.ctrlKey || event.shiftKey)) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    event.target.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
}, true)"""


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

    # The rest reaches the menus of the file manager without a mouse.

    def params(self, page, method):
        return [entry["params"] for entry in page.evaluate("fileFixture.calls()")
                if entry["method"] == f"admin:{method}"]

    def tab_to(self, page, target):
        for _ in range(40):
            page.keyboard.press("Tab")
            if target.evaluate("element => element === document.activeElement"):
                return
        self.fail(f"Tab does not reach {target}")

    def choose(self, page, name):
        entry = page.get_by_role("menuitem", name=name, exact=True)
        for _ in range(20):
            if entry.evaluate("element => element === document.activeElement"):
                page.keyboard.press("Enter")
                return
            page.keyboard.press("ArrowDown")
        self.fail(f"The arrow keys do not reach {name}")

    def test_every_action_of_a_file_works_without_a_mouse(self):
        page = self.open_page()
        try:
            page.evaluate("""() => {
                window.copied = [];
                window.downloaded = [];
                Object.defineProperty(navigator, 'clipboard', {
                  value: { writeText: async (text) => { copied.push(text); } },
                });
                HTMLAnchorElement.prototype.click = function () { downloaded.push(this.download); };
            }""")
            row = page.locator('[data-file-path="/alpha.txt"]')
            button = page.get_by_role("button", name="Actions for alpha.txt", exact=True)
            expect(button).to_have_css("opacity", "0")
            self.tab_to(page, button)
            expect(button).to_have_css("opacity", "1")
            expect(button).to_have_attribute("aria-haspopup", "menu")
            expect(button).to_have_attribute("aria-expanded", "false")

            page.keyboard.press("Enter")
            menu = page.get_by_role("menu", name="Actions for alpha.txt", exact=True)
            expect(menu.get_by_role("menuitem", name="Open in editor")).to_be_focused()
            expect(button).to_have_attribute("aria-expanded", "true")
            self.assertEqual(menu.get_by_role("menuitem").all_text_contents(), [
                "Open in editor", "Download", "Copy", "Copy path", "Cut", "Rename", "Permissions", "Delete",
            ])

            self.choose(page, "Download")
            expect(menu).to_have_count(0)
            expect(button).to_be_focused()
            page.wait_for_function("downloaded.length === 1")
            self.assertEqual(page.evaluate("downloaded"), ["alpha.txt"])

            page.keyboard.press("Enter")
            self.choose(page, "Copy path")
            expect(button).to_be_focused()
            self.assertEqual(page.evaluate("copied"), ["/alpha.txt"])

            page.keyboard.press("Enter")
            self.choose(page, "Permissions")
            dialog = page.get_by_role("dialog", name="Permissions")
            expect(dialog.get_by_role("textbox", name="Mode")).to_be_focused()
            page.keyboard.press("Escape")
            expect(button).to_be_focused()
            page.keyboard.press("Enter")
            self.choose(page, "Permissions")
            page.keyboard.press("Enter")
            expect(dialog).to_have_count(0)
            self.assertEqual(self.params(page, "fileChmod"), [{"uuid": "A", "path": "/alpha.txt", "mode": "0644"}])
            expect(button).to_be_focused()

            page.keyboard.press("Enter")
            self.choose(page, "Rename")
            field = row.get_by_role("textbox")
            expect(field).to_be_focused()
            field.press("Escape")
            # The field is gone, and the keyboard is still in the list, where the file is still selected.
            expect(page.get_by_role("group", name="/", exact=True)).to_be_focused()
            page.keyboard.press("Shift+F10")
            self.choose(page, "Rename")
            expect(field).to_be_focused()
            page.keyboard.press("Control+a")
            page.keyboard.type("renamed.txt")
            page.keyboard.press("Enter")
            page.locator('[data-file-path="/renamed.txt"]').wait_for()
            self.assertEqual(self.params(page, "fileMove"),
                             [{"uuid": "A", "source": "/alpha.txt", "destination": "/renamed.txt"}])
            expect(page.get_by_role("group", name="/", exact=True)).to_be_focused()

            self.tab_to(page, page.get_by_role("button", name="Actions for renamed.txt", exact=True))
            page.keyboard.press("Enter")
            self.choose(page, "Delete")
            dialog = page.get_by_role("alertdialog", name="Delete")
            expect(dialog.get_by_role("button", name="Cancel")).to_be_focused()
            page.keyboard.press("Tab")
            page.keyboard.press("Enter")
            page.locator('[data-file-path="/renamed.txt"]').wait_for(state="detached")
            self.assertEqual(self.params(page, "fileDelete"), [{"uuid": "A", "path": "/renamed.txt"}])
        finally:
            page.close()

    def test_files_move_between_folders_without_a_mouse(self):
        page = self.open_page()
        try:
            root = page.get_by_role("group", name="/", exact=True)
            inside = page.get_by_role("group", name="/drafts", exact=True)
            file_button = page.get_by_role("button", name="Actions for alpha.txt", exact=True)
            folder_button = page.get_by_role("button", name="Actions for drafts", exact=True)
            for action, paste in (("Copy", "Copy here"), ("Cut", "Move here")):
                self.tab_to(page, file_button)
                page.keyboard.press("Enter")
                self.choose(page, action)
                expect(file_button).to_be_focused()
                self.tab_to(page, folder_button)
                page.keyboard.press("Enter")
                expect(page.get_by_role("menuitem", name="Open", exact=True)).to_be_focused()
                page.keyboard.press("Enter")
                # The row that had the focus is gone with its folder. The new listing has it.
                expect(inside).to_be_focused()
                page.keyboard.press("Shift+F10")
                expect(page.get_by_role("menu", name="Folder actions", exact=True)).to_be_visible()
                self.choose(page, paste)
                expect(page.locator('[data-file-path="/drafts/alpha.txt"]')).to_have_count(1)
                expect(inside).to_be_focused()
                if action == "Copy":
                    page.evaluate("fileFixture.setDirectory('A', '/drafts', [])")
                    self.tab_to(page, page.get_by_title("Parent directory"))
                    page.keyboard.press("Enter")
                    expect(file_button).to_have_count(1)
                    self.assertEqual(root.count(), 1)
            moved = {"uuid": "A", "source": "/alpha.txt", "destination": "/drafts/alpha.txt"}
            self.assertEqual(self.params(page, "fileCopy"), [moved])
            self.assertEqual(self.params(page, "fileMove"), [moved])

            # What has no row to start from has a button of its own.
            self.tab_to(page, page.get_by_role("button", name="Folder actions", exact=True))
            page.keyboard.press("Enter")
            self.choose(page, "New Folder")
            field = page.locator("[data-create-entry] input")
            expect(field).to_be_focused()
            page.keyboard.press("Escape")
            expect(field).to_have_count(0)
            expect(inside).to_be_focused()
            page.keyboard.press("Shift+F10")
            self.choose(page, "New Folder")
            expect(field).to_be_focused()
            page.keyboard.type("old")
            page.keyboard.press("Enter")
            page.locator('[data-file-path="/drafts/old"]').wait_for()
            expect(inside).to_be_focused()
        finally:
            page.close()

    def test_a_folder_takes_files_without_being_opened(self):
        page = self.open_page()
        try:
            file_button = page.get_by_role("button", name="Actions for alpha.txt", exact=True)
            folder_button = page.get_by_role("button", name="Actions for drafts", exact=True)
            for action, paste, method in (("Copy", "Copy here", "fileCopy"), ("Cut", "Move here", "fileMove")):
                self.tab_to(page, file_button)
                page.keyboard.press("Enter")
                self.choose(page, action)
                self.tab_to(page, folder_button)
                page.keyboard.press("Enter")
                self.choose(page, paste)
                expect(folder_button).to_be_focused()
                self.assertEqual(self.params(page, method),
                                 [{"uuid": "A", "source": "/alpha.txt", "destination": "/drafts/alpha.txt"}])
            # The file is gone from the open folder, which is still the same one.
            expect(file_button).to_have_count(0)
            expect(page.get_by_role("group", name="/", exact=True)).to_have_count(1)
            expect(folder_button).to_be_focused()
        finally:
            page.close()

    def test_the_keys_of_a_menu(self):
        page = self.open_page()
        try:
            button = page.get_by_role("button", name="Actions for alpha.txt", exact=True)
            menu = page.get_by_role("menu", name="Actions for alpha.txt", exact=True)
            entry = lambda name: menu.get_by_role("menuitem", name=name, exact=True)
            self.tab_to(page, button)
            for key in ("Shift+F10", "ContextMenu", "Enter", "Space", "ArrowDown"):
                with self.subTest(key=key):
                    page.keyboard.press(key)
                    expect(entry("Open in editor")).to_be_focused()
                    page.keyboard.press("Escape")
                    expect(menu).to_have_count(0)
                    expect(button).to_be_focused()

            # Windows sends the browser's own `contextmenu` when the menu key is released. The
            # menu has the focus by then, without waiting for a frame, and keeps the browser's away.
            answer = button.evaluate("""async (element) => {
                element.dispatchEvent(new KeyboardEvent('keydown', { key: 'ContextMenu', bubbles: true, cancelable: true }));
                for (let turn = 0; turn < 20; turn += 1) await null;
                const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
                document.activeElement.dispatchEvent(event);
                return [document.activeElement.textContent, event.defaultPrevented];
            }""")
            self.assertEqual(answer, ["Open in editor", True])
            expect(menu).to_have_count(1)
            # The keys of an open menu are not for the list behind it.
            page.keyboard.press("F2")
            expect(page.locator('[data-file-path="/alpha.txt"] input')).to_have_count(0)

            page.keyboard.press("ArrowUp")
            expect(entry("Delete")).to_be_focused()
            page.keyboard.press("ArrowDown")
            expect(entry("Open in editor")).to_be_focused()
            page.keyboard.press("End")
            expect(entry("Delete")).to_be_focused()
            page.keyboard.press("Home")
            expect(entry("Open in editor")).to_be_focused()
            for name in ("Copy", "Copy path", "Cut", "Copy"):
                page.keyboard.press("c")
                expect(entry(name)).to_be_focused()
            self.assertNotEqual(entry("Copy").evaluate("element => getComputedStyle(element).outlineStyle"), "none")

            # Tab closes the menu as well, and the next one goes on from its button. Folders come first.
            drafts = page.get_by_role("button", name="Actions for drafts", exact=True)
            page.keyboard.press("Shift+Tab")
            expect(menu).to_have_count(0)
            expect(button).to_be_focused()
            page.keyboard.press("Shift+Tab")
            expect(drafts).to_be_focused()
            page.keyboard.press("Enter")
            expect(page.get_by_role("menuitem", name="Open", exact=True)).to_be_focused()
            page.keyboard.press("Tab")
            expect(page.get_by_role("menu")).to_have_count(0)
            expect(drafts).to_be_focused()
            page.keyboard.press("Tab")
            expect(button).to_be_focused()

            # A key that is held opens the menu and leaves it at that.
            for _ in range(4):
                page.keyboard.down("Enter")
                expect(entry("Open in editor")).to_be_focused()
            page.keyboard.up("Enter")
            page.keyboard.press("Escape")

            # A text field keeps the menu of the browser, with cut and paste.
            page.get_by_role("textbox", name="Path").focus()
            page.evaluate("""() => {
                window.kept = [];
                addEventListener('keydown', (event) => kept.push(event.defaultPrevented));
            }""")
            page.keyboard.press("Shift+F10")
            self.assertEqual(page.evaluate("kept.at(-1)"), False)
            expect(page.get_by_role("menu")).to_have_count(0)
        finally:
            page.close()

    def test_several_files_are_selected_and_deleted_without_a_mouse(self):
        page = self.open_page()
        try:
            alpha = page.get_by_role("button", name="Actions for alpha.txt", exact=True)
            drafts = page.get_by_role("button", name="Actions for drafts", exact=True)
            page.evaluate(SPACE_LIKE_FIREFOX)
            for button in (alpha, drafts):
                button.focus()
                page.keyboard.press("Control+Space")
                expect(page.get_by_role("menu")).to_have_count(0)
            page.keyboard.press("Enter")
            menu = page.get_by_role("menu", name="Actions for 2 selected items", exact=True)
            expect(menu).to_be_visible()
            self.choose(page, "Delete (2)")
            page.get_by_role("alertdialog", name="Delete").get_by_text("Delete 2 items?").wait_for()
            page.keyboard.press("Tab")
            page.keyboard.press("Enter")
            expect(page.locator("[data-file-path]")).to_have_count(0)
            self.assertCountEqual([entry["path"] for entry in self.params(page, "fileDelete")], ["/alpha.txt", "/drafts"])
        finally:
            page.close()

    def test_the_mouse_and_the_keyboard_share_a_menu(self):
        page = self.open_page()
        try:
            row = page.locator('[data-file-path="/alpha.txt"]')
            button = page.get_by_role("button", name="Actions for alpha.txt", exact=True)
            menu = page.get_by_role("menu", name="Actions for alpha.txt", exact=True)
            search = page.get_by_placeholder("Search files")
            search.focus()
            # A right click opens the menu without marking an entry, and the arrow keys start from there.
            row.dispatch_event("contextmenu", {"clientX": 300, "clientY": 200, "button": 2})
            expect(menu).to_be_focused()
            page.keyboard.press("ArrowDown")
            expect(menu.get_by_role("menuitem", name="Open in editor")).to_be_focused()
            page.keyboard.press("Escape")
            expect(menu).to_have_count(0)
            expect(search).to_be_focused()

            row.click(button="right")
            expect(menu).to_be_focused()
            # Where the mouse goes next, the focus goes too, and not back to where it was.
            page.get_by_role("textbox", name="Path").click()
            expect(menu).to_have_count(0)
            expect(page.get_by_role("textbox", name="Path")).to_be_focused()

            row.hover()
            expect(button).to_have_css("opacity", "1")
            button.click()
            expect(menu).to_be_focused()
            button.click()
            expect(menu).to_have_count(0)
            # Two quick clicks are not a double click on the row, which opens the file.
            button.dblclick()
            expect(menu).to_have_count(0)
            page.wait_for_timeout(300)
            expect(page.locator(".km-file-editor")).to_have_count(0)
        finally:
            page.close()

    def test_a_menu_does_not_cover_its_button(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.setDirectory('A', '/', [...Array(40).keys()].map(index => `${index}.txt`))")
            page.get_by_title("Refresh", exact=True).first.click()
            button = page.get_by_role("button", name="Actions for 20.txt", exact=True)
            button.focus()
            for edge in ("start", "end"):
                button.evaluate("(element, block) => element.scrollIntoView({ block })", edge)
                page.keyboard.press("Enter")
                expect(page.get_by_role("menuitem", name="Open in editor")).to_be_focused()
                menu, box = page.get_by_role("menu").bounding_box(), button.bounding_box()
                self.assertGreaterEqual(menu["y"], 0)
                self.assertLessEqual(menu["y"] + menu["height"], 800)
                if edge == "start":
                    self.assertGreaterEqual(menu["y"], box["y"] + box["height"])
                else:
                    self.assertLessEqual(menu["y"] + menu["height"], box["y"])
                page.keyboard.press("Escape")
                expect(button).to_be_focused()

            # The menu of a selected file that is out of sight brings the file back.
            first = page.locator('[data-file-path="/0.txt"]')
            first.click()
            page.locator('[data-file-path="/9.txt"]').scroll_into_view_if_needed()
            page.get_by_role("group", name="/", exact=True).evaluate("element => element.focus({ preventScroll: true })")
            expect(first).not_to_be_in_viewport()
            page.keyboard.press("Shift+F10")
            expect(page.get_by_role("menu", name="Actions for 0.txt", exact=True)).to_be_visible()
            expect(first).to_be_in_viewport()
        finally:
            page.close()

    def test_the_menus_of_the_editor_work_without_a_mouse(self):
        page = self.open_page()
        try:
            page.evaluate("fileFixture.setView('editor')")
            page.get_by_role("dialog", name="/one.md").wait_for()
            tree_row = page.locator('[data-tree-path="/alpha.txt"]')
            tree_row.focus()
            page.keyboard.press("Shift+F10")
            expect(page.get_by_role("menu", name="Actions for alpha.txt", exact=True)).to_be_visible()
            self.choose(page, "Open in editor")
            page.get_by_role("dialog", name="/alpha.txt").wait_for()
            expect(tree_row).to_be_focused()

            tab = page.locator('.km-file-editor [role=button][title="/alpha.txt"]')
            tab.focus()
            page.keyboard.press("Shift+F10")
            menu = page.get_by_role("menu", name="Actions for alpha.txt", exact=True)
            submenu = page.get_by_role("menu", name="Close Others", exact=True)
            # There is nothing to save.
            expect(menu.get_by_role("menuitem", name="Download")).to_be_focused()
            others = menu.get_by_role("menuitem", name="Close Others").first
            page.keyboard.press("c")
            page.keyboard.press("c")
            expect(others).to_be_focused()
            for key in ("ArrowLeft", "Escape"):
                page.keyboard.press("ArrowRight")
                expect(submenu.get_by_role("menuitem", name="Close Others")).to_be_focused()
                page.keyboard.press(key)
                expect(submenu).to_have_count(0)
                expect(others).to_be_focused()
            page.keyboard.press("Enter")
            page.keyboard.press("ArrowDown")
            expect(submenu.get_by_role("menuitem", name="Close Left")).to_be_focused()
            page.keyboard.press("Enter")
            expect(menu).to_have_count(0)
            expect(page.locator('.km-file-editor [role=button][title="/one.md"]')).to_have_count(0)
            expect(tab).to_be_focused()

            monaco = page.locator(".monaco-editor [role=textbox][aria-roledescription=editor]")
            monaco.wait_for(state="attached", timeout=20000)
            monaco.focus()
            menu = page.get_by_role("menu", name="Edit", exact=True)
            for key in ("Shift+F10", "ContextMenu"):
                page.keyboard.press(key)
                expect(menu.get_by_role("menuitem", name="Paste")).to_be_focused()
                page.keyboard.press("Escape")
                expect(menu).to_have_count(0)
                expect(monaco).to_be_focused()
            page.keyboard.press("Shift+F10")
            page.keyboard.press("End")
            page.keyboard.press("Enter")
            expect(monaco).to_be_focused()
            page.keyboard.press("Shift+F10")
            expect(menu.get_by_role("menuitem", name="Cut")).to_be_focused()
            page.keyboard.press("Escape")

            spaces = page.get_by_role("button", name="Spaces: 2", exact=True)
            spaces.focus()
            page.keyboard.press("Enter")
            menu = page.get_by_role("menu", name="Spaces: 2", exact=True)
            expect(menu.get_by_role("menuitem", name="2 spaces")).to_be_focused()
            expect(page.get_by_role("menu")).to_have_count(1)
            self.assertLessEqual(menu.bounding_box()["y"] + menu.bounding_box()["height"], spaces.bounding_box()["y"])
            page.keyboard.press("ArrowDown")
            page.keyboard.press("Enter")
            expect(page.get_by_role("button", name="Spaces: 4", exact=True)).to_be_focused()
        finally:
            page.close()


if __name__ == "__main__":
    unittest.main()
