"""Keyboard, focus and accessibility tests against the real mounted TerminalDialog."""

import json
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

# Whether an element, with the ring around it if it has the focus, is inside the window and
# inside what scrolls it, and nothing lies on top of it.
IN_VIEW = """element => {
    const box = element.getBoundingClientRect();
    const frame = element.closest('[role=listbox], [aria-modal=true]').getBoundingClientRect();
    const ring = element === document.activeElement ? 3 : 0;
    return box.left - ring >= Math.max(0, frame.left) && box.right + ring <= Math.min(innerWidth, frame.right) &&
        box.top - ring >= Math.max(0, frame.top) && box.bottom + ring <= Math.min(innerHeight, frame.bottom) &&
        element.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2));
}"""

# The WCAG contrast of a colour of an element with the background it is painted on. The
# canvas turns every notation, oklch() included, into sRGB and applies transparency.
CONTRAST = """async (element, { property, outside, pseudo }) => {
    await Promise.all(element.getAnimations().map(animation => animation.finished));
    const context = new OffscreenCanvas(1, 1).getContext('2d', { willReadFrequently: true });
    const luminance = colors => {
        for (const color of colors) {
            context.fillStyle = color;
            context.fillRect(0, 0, 1, 1);
        }
        const [r, g, b] = [...context.getImageData(0, 0, 1, 1).data].map(value => value / 255)
            .map(value => value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const layers = [];
    for (let node = outside ? element.parentElement : element; node; node = node.parentElement) {
        layers.unshift(getComputedStyle(node).backgroundColor);
    }
    const color = getComputedStyle(element, pseudo)[property];
    const [light, dark] = [luminance(layers), luminance([...layers, color])].sort((a, b) => b - a);
    return (light + 0.05) / (dark + 0.05);
}"""


class TerminalDialogBrowserTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.url = f"http://127.0.0.1:{port}/script/terminal-dialog.browser.html"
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
                    raise RuntimeError("Vite exited before the dialog fixture was ready")
                try:
                    with urlopen(cls.url, timeout=1) as response:
                        if response.status == 200:
                            break
                except (URLError, TimeoutError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("Dialog fixture did not become ready")
            cls.playwright = sync_playwright().start()
            cls.browser = cls.playwright.chromium.launch(headless=True)
        except Exception as error:
            cls.stop()
            cls.output.seek(0)
            log = cls.output.read()[-4000:]
            cls.output.close()
            raise RuntimeError(f"{error}\nVite log:\n{log}") from error

    @classmethod
    def stop(cls):
        if cls.browser is not None:
            cls.browser.close()
        if cls.playwright is not None:
            cls.playwright.stop()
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
        cls.stop()
        cls.output.close()

    def open_page(self, mobile=False, lang="en", width=1200, height=800, **options):
        viewport = {"width": 390, "height": 844} if mobile else {"width": width, "height": height}
        page = self.browser.new_page(viewport=viewport, **options)
        page.goto(f"{self.url}?lang={lang}")
        page.get_by_test_id("outside").wait_for()
        self.addCleanup(page.close)
        return page

    def test_highlighted_suggestions_do_not_hijack_cancel_enter(self):
        page = self.open_page()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        expect(dialog.get_by_placeholder("File path")).to_be_focused()
        dialog.get_by_role("button", name="Cancel").focus()
        page.keyboard.press("Enter")
        expect(dialog).to_have_count(0)
        expect(page.get_by_test_id("results")).to_have_attribute("data-cancel", "1")
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "0")
        expect(page.get_by_test_id("results")).to_have_attribute("data-selected", "")
        expect(page.get_by_test_id("outside")).to_be_focused()

    def test_click_activates_the_chosen_suggestion(self):
        page = self.open_page()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        dialog.get_by_role("option", name="beta.txt").click()
        expect(page.get_by_test_id("results")).to_have_attribute("data-selected", "beta.txt")
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "1")

    def test_suggestion_input_arrow_navigation_and_enter(self):
        page = self.open_page()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        field = dialog.get_by_role("combobox", name="File path")
        popup = dialog.get_by_role("listbox", name="File path")
        alpha = popup.get_by_role("option", name="alpha.txt")
        beta = popup.get_by_role("option", name="beta.txt")
        expect(field).to_be_focused()
        expect(field).to_have_attribute("aria-expanded", "true")
        expect(field).to_have_attribute("aria-controls", popup.get_attribute("id"))
        for key, option in ((None, alpha), ("ArrowDown", beta), ("ArrowUp", alpha), ("ArrowUp", beta)):
            if key:
                field.press(key)
            expect(field).to_have_attribute("aria-activedescendant", option.get_attribute("id"))
            expect(popup.get_by_role("option", selected=True)).to_have_text(option.inner_text())
            expect(field).to_be_focused()
            expect(field).to_have_value("")
        page.keyboard.press("Enter")
        expect(page.get_by_test_id("results")).to_have_attribute("data-selected", "beta.txt")
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "1")
        expect(field).to_have_value("beta.txt")

    def test_keyboard_highlight_scrolls_within_long_list(self):
        page = self.open_page(mobile=True)
        page.get_by_test_id("outside").click()
        field = page.get_by_role("combobox", name="File path")
        field.fill("many")
        field.press("ArrowUp")
        popup = page.get_by_role("listbox")
        last = popup.get_by_role("option", name="file-23", exact=True)
        expect(last).to_have_attribute("aria-selected", "true")
        self.assertGreater(popup.evaluate("element => element.scrollTop"), 0)
        self.assertTrue(last.evaluate("element => element.getBoundingClientRect().bottom <= element.parentElement.getBoundingClientRect().bottom"))
        expect(field).to_be_focused()

    def test_composition_keys_do_not_select_suggestions_or_close(self):
        page = self.open_page()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        field = dialog.get_by_placeholder("File path")
        expect(field).to_be_focused()
        for key in ("ArrowDown", "Enter", "Escape"):
            allowed = field.evaluate("""(element, key) => element.dispatchEvent(new KeyboardEvent('keydown', {
                key, bubbles: true, cancelable: true, isComposing: true,
            }))""", key)
            self.assertTrue(allowed, f"composing {key} must not be preventDefaulted")
        expect(dialog).to_be_visible()
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "0")
        expect(page.get_by_test_id("results")).to_have_attribute("data-selected", "")
        expect(page.get_by_test_id("results")).to_have_attribute("data-outer-escape", "0")
        field.press("Enter")
        expect(page.get_by_test_id("results")).to_have_attribute("data-selected", "alpha.txt")

    def test_destructive_default_focus_traps_and_restores(self):
        page = self.open_page()
        page.get_by_test_id("delete").click()
        dialog = page.get_by_role("alertdialog", name="Delete item")
        cancel = dialog.get_by_role("button", name="Cancel")
        delete = dialog.get_by_role("button", name="Delete")
        expect(cancel).to_be_focused()
        self.assertEqual(dialog.get_attribute("aria-modal"), "true")
        self.assertEqual(dialog.get_attribute("aria-describedby"), dialog.get_by_text("This cannot be undone.").get_attribute("id"))
        page.keyboard.press("Shift+Tab")
        expect(delete).to_be_focused()
        page.keyboard.press("Tab")
        expect(cancel).to_be_focused()
        page.keyboard.press("Enter")
        expect(dialog).to_have_count(0)
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "0")
        expect(page.get_by_test_id("delete")).to_be_focused()

    def test_enter_on_the_text_does_not_delete(self):
        page = self.open_page()
        results = page.get_by_test_id("results")
        page.get_by_test_id("delete").click()
        dialog = page.get_by_role("alertdialog", name="Delete item")
        dialog.get_by_text("This cannot be undone.").click()
        expect(dialog).to_be_focused()
        page.keyboard.press("Enter")
        # The keys that follow arrive after whatever Enter has done.
        page.keyboard.press("Tab")
        page.keyboard.press("Tab")
        expect(dialog.get_by_role("button", name="Delete")).to_be_focused()
        expect(results).to_have_attribute("data-submit", "0")
        page.keyboard.press("Enter")
        expect(dialog).to_have_count(0)
        expect(results).to_have_attribute("data-submit", "1")
        # What can be undone is still confirmed that way.
        page.get_by_test_id("save").click()
        dialog = page.get_by_role("alertdialog", name="Save changes?")
        dialog.get_by_role("heading").click()
        expect(dialog).to_be_focused()
        page.keyboard.press("Enter")
        expect(results).to_have_attribute("data-submit", "2")

    def test_button_gets_the_focus_back_from_a_screen_reader(self):
        page = self.open_page()
        opener = page.get_by_test_id("delete")
        for key, count in (("Enter", "1"), ("Escape", "2")):
            opener.click()
            dialog = page.get_by_role("alertdialog", name="Delete item")
            cancel = dialog.get_by_role("button", name="Cancel")
            expect(cancel).to_be_focused()
            # This is all the page sees when Orca moves its cursor to the title in Chromium.
            dialog.get_by_role("heading").evaluate("""title => {
                document.activeElement.blur();
                getSelection().setPosition(title.firstChild, 0);
            }""")
            expect(cancel).to_be_focused()
            self.assertEqual(page.evaluate("getSelection().anchorNode.textContent"), "Delete item")
            # Orca says where the focus has gone only if that happens a while after the dialog has.
            page.evaluate("""() => {
                const dialog = document.querySelector('[role=alertdialog]');
                let gone;
                new MutationObserver(() => { if (!dialog.isConnected) gone ??= performance.now(); })
                    .observe(document.body, { childList: true, subtree: true });
                window.pause = undefined;
                document.querySelector('[data-testid=delete]')
                    .addEventListener('focus', () => { window.pause = performance.now() - gone; }, { once: true });
            }""")
            page.keyboard.press(key)
            expect(opener).to_be_focused()
            self.assertGreaterEqual(page.evaluate("window.pause"), 90)
            expect(page.get_by_test_id("results")).to_have_attribute("data-cancel", count)
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "0")

        # The keyboard of a phone takes the focus off a field when it closes, and has to stay closed.
        page.get_by_test_id("permissions").click()
        dialog = page.get_by_role("dialog", name="Permissions")
        expect(dialog.get_by_role("textbox", name="Mode")).to_be_focused()
        page.evaluate("document.activeElement.blur()")
        page.wait_for_timeout(100)
        self.assertEqual(page.evaluate("document.activeElement.tagName"), "BODY")

    def test_reading_goes_on_where_it_was_when_a_button_gets_the_focus_back(self):
        page = self.open_page(width=320, height=256)
        # Firefox moves the text cursor along with the focus. With caret browsing nobody could
        # leave the button then.
        page.evaluate("""() => {
            const { focus } = HTMLElement.prototype;
            HTMLElement.prototype.focus = function (options) {
                focus.call(this, options);
                getSelection().setPosition(this.parentNode, 0);
            };
        }""")
        page.get_by_test_id("permissions").click()
        dialog = page.get_by_role("dialog", name="Permissions")
        confirm = dialog.get_by_role("button", name="Confirm")
        confirm.focus()
        self.assertTrue(confirm.evaluate(IN_VIEW))
        before = dialog.get_by_role("heading").evaluate("""title => {
            document.activeElement.blur();
            title.scrollIntoView();
            getSelection().setBaseAndExtent(title.firstChild, 6, title.firstChild, 2);
            return title.getBoundingClientRect().top;
        }""")
        expect(confirm).to_be_focused()
        self.assertFalse(confirm.evaluate(IN_VIEW))
        after = dialog.get_by_role("heading").evaluate("""title => {
            const { anchorNode, anchorOffset, focusNode, focusOffset } = getSelection();
            return [title.getBoundingClientRect().top, anchorNode === title.firstChild, anchorOffset,
                focusNode === title.firstChild, focusOffset];
        }""")
        self.assertEqual(after, [before, True, 6, True, 2])

    def test_escape_outside_click_and_mobile_focus(self):
        page = self.open_page(mobile=True)
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        field = dialog.get_by_placeholder("File path")
        expect(field).to_be_focused()
        page.mouse.click(5, 5)
        expect(dialog).to_be_visible()
        expect(field).to_be_focused()
        page.keyboard.press("Shift+Tab")
        expect(dialog.get_by_role("button", name="Confirm")).to_be_focused()
        page.keyboard.press("Tab")
        expect(field).to_be_focused()
        page.keyboard.press("Escape")
        expect(dialog).to_have_count(0)
        expect(page.get_by_test_id("outside")).to_be_focused()
        expect(page.get_by_test_id("results")).to_have_attribute("data-outer-escape", "0")
        # Without a dialog the key belongs to the page again, for example to a terminal.
        page.keyboard.press("Escape")
        expect(page.get_by_test_id("results")).to_have_attribute("data-outer-escape", "1")

    def test_submitting_disables_confirmation_but_cancel_works(self):
        page = self.open_page()
        page.get_by_test_id("busy").click()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        expect(dialog.get_by_role("button", name="Confirm")).to_be_disabled()
        expect(dialog.get_by_role("option", name="alpha.txt")).to_be_disabled()
        page.keyboard.press("Enter")
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "0")
        expect(page.get_by_test_id("results")).to_have_attribute("data-selected", "")
        expect(dialog.get_by_placeholder("File path")).to_have_value("")
        dialog.get_by_role("button", name="Cancel").focus()
        page.keyboard.press("Enter")
        expect(dialog).to_have_count(0)
        expect(page.get_by_test_id("results")).to_have_attribute("data-cancel", "1")
        # A confirmation that cannot be given yet starts on the button that works.
        page.get_by_test_id("save").click()
        expect(page.get_by_role("alertdialog", name="Save changes?").get_by_role("button", name="Cancel")).to_be_focused()

    def test_nested_dialog_escape_only_closes_top_and_restores_parent(self):
        page = self.open_page()
        page.get_by_test_id("nested").click()
        parent = page.get_by_role("alertdialog", name="Parent dialog")
        child_trigger = parent.get_by_role("button", name="Open child")
        child_trigger.click()
        child = page.get_by_role("alertdialog", name="Child dialog")
        expect(child.get_by_role("button", name="Cancel")).to_be_focused()
        page.keyboard.press("Escape")
        expect(child).to_have_count(0)
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "0")
        expect(parent).to_be_visible()
        expect(child_trigger).to_be_focused()
        page.wait_for_timeout(100)
        expect(parent).to_be_visible()
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "0")
        page.keyboard.press("Escape")
        expect(parent).to_have_count(0)
        expect(page.get_by_test_id("nested")).to_be_focused()

    def test_escape_at_first_child_focus_does_not_reach_parent(self):
        page = self.open_page()
        page.get_by_test_id("nested").click()
        parent = page.get_by_role("alertdialog", name="Parent dialog")
        child_trigger = parent.get_by_role("button", name="Open child")
        page.evaluate("""() => {
            const escapeOnFocus = event => {
                const target = event.target;
                if (target.textContent !== 'Cancel' || !target.closest('[role=alertdialog]')?.textContent.includes('Child dialog')) return;
                document.removeEventListener('focusin', escapeOnFocus, true);
                window.childEscapeSent = true;
                target.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}));
            };
            document.addEventListener('focusin', escapeOnFocus, true);
        }""")
        child_trigger.click()
        page.wait_for_function("window.childEscapeSent === true")
        expect(page.get_by_role("alertdialog", name="Child dialog")).to_have_count(0)
        expect(child_trigger).to_be_focused()
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "0")
        expect(page.get_by_test_id("results")).to_have_attribute("data-outer-escape", "0")

    def test_removed_trigger_does_not_leave_modal_or_block_focus(self):
        page = self.open_page()
        page.get_by_test_id("removed").click()
        dialog = page.get_by_role("alertdialog", name="Delete item")
        expect(dialog.get_by_role("button", name="Cancel")).to_be_focused()
        page.keyboard.press("Escape")
        expect(dialog).to_have_count(0)
        expect(page.get_by_test_id("removed")).to_have_count(0)
        expect(page.get_by_role("region", name="Files")).to_be_focused()
        page.get_by_test_id("outside").focus()
        expect(page.get_by_test_id("outside")).to_be_focused()

    def test_unmount_open_dialog_restores_focus(self):
        page = self.open_page()
        trigger = page.get_by_test_id("unmount")
        trigger.click()
        dialog = page.get_by_role("alertdialog", name="Unmount on confirm")
        expect(dialog.get_by_role("button", name="Confirm")).to_be_focused()
        page.keyboard.press("Enter")
        expect(dialog).to_have_count(0)
        expect(trigger).to_be_focused()
        page.get_by_test_id("outside").focus()
        expect(page.get_by_test_id("outside")).to_be_focused()

    def test_rapid_reopen_never_steals_focus_from_new_dialog(self):
        page = self.open_page()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        expect(dialog.get_by_placeholder("File path")).to_be_focused()
        page.evaluate("""() => {
            const clock = window.setTimeout.bind(window);
            window.setTimeout = (callback, delay, ...args) => {
              const stack = new Error().stack || '';
              return clock(callback, stack.includes('focus-scope') && delay === 0 ? 150 : delay, ...args);
            };
        }""")
        page.keyboard.press("Escape")
        expect(dialog).to_have_count(0)
        page.get_by_test_id("outside").click()
        expect(dialog.get_by_placeholder("File path")).to_be_focused()
        expect(page.get_by_test_id("results")).to_have_attribute("data-closed", "1")
        expect(dialog.get_by_placeholder("File path")).to_be_focused()
        page.keyboard.press("Escape")
        expect(dialog).to_have_count(0)
        expect(page.get_by_test_id("outside")).to_be_focused()

    def test_close_does_not_override_a_successful_action_focus(self):
        page = self.open_page()
        trigger = page.get_by_test_id("transfer")
        trigger.click()
        dialog = page.get_by_role("alertdialog", name="Submit and focus another control")
        expect(dialog.get_by_role("button", name="Confirm")).to_be_focused()
        page.evaluate("""() => {
            const clock = window.setTimeout.bind(window);
            window.setTimeout = (callback, delay, ...args) => {
              const stack = new Error().stack || '';
              return clock(callback, stack.includes('focus-scope') && delay === 0 ? 150 : delay, ...args);
            };
        }""")
        page.keyboard.press("Enter")
        expect(dialog).to_have_count(0)
        target = page.get_by_test_id("transfer-target")
        expect(target).to_be_focused()
        page.wait_for_timeout(250)
        expect(target).to_be_focused()

    def test_labels_and_announcements_in_every_language(self):
        for path in sorted((ROOT / "src/i18n/locales").glob("*.json")):
            text = json.loads(path.read_text(encoding="utf-8"))
            with self.subTest(language=path.stem):
                page = self.open_page(lang=path.stem, width=320, height=256)
                page.get_by_test_id("outside").click()
                dialog = page.get_by_role("dialog", name="Quick open")
                self.assertEqual(dialog.get_by_role("button").all_text_contents(),
                                 [text["common"]["cancel"], text["common"]["confirm"]])
                expect(dialog.get_by_role("status")).to_have_text(
                    text["file_manager"]["search_results"].replace("{{count}}", "2"))
                page.keyboard.press("Escape")
                expect(dialog).to_have_count(0)
                page.get_by_test_id("save").click()
                dialog = page.get_by_role("alertdialog", name="Save changes?")
                buttons = dialog.get_by_role("button")
                expect(buttons).to_have_count(3)
                for button in buttons.all():
                    self.assertTrue(button.evaluate(IN_VIEW), f"{button.text_content()} is cut off")
                page.keyboard.press("Enter")
                expect(dialog.get_by_role("status")).to_have_text(text["file_manager"]["working"])

    def test_status_counts_suggestions_without_talking_over_typing(self):
        page = self.open_page()
        # Every text of the live region, from the moment it exists. One that is added
        # together with its text is not announced by every screen reader.
        page.evaluate("""() => {
            window.announced = [];
            new MutationObserver(() => {
                const region = document.querySelector('[role=dialog] [role=status]');
                if (region && region.textContent !== announced.at(-1)) announced.push(region.textContent);
            }).observe(document.body, { subtree: true, childList: true, characterData: true });
        }""")
        page.get_by_test_id("outside").click()
        field = page.get_by_role("combobox", name="File path")
        page.wait_for_function("announced.length >= 2")
        # The first of these values is not there long enough to be told. The page waits by
        # itself, because its own timers keep their order on a slow machine.
        field.evaluate("""async element => {
            const { set } = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');
            for (const value of ['none', 'many']) {
                set.call(element, value);
                element.dispatchEvent(new Event('input', { bubbles: true }));
                await new Promise(resolve => setTimeout(resolve, 100));
            }
        }""")
        page.wait_for_function("announced.length >= 3")
        field.fill("loading")
        page.wait_for_function("announced.length >= 4")
        field.fill("none")
        page.wait_for_function("announced.length >= 5")
        self.assertEqual(page.evaluate("announced"), ["", "2 results", "24 results", "", "0 results"])

    def test_button_keeps_focus_and_runs_once_while_submitting(self):
        page = self.open_page()
        page.get_by_test_id("save").click()
        dialog = page.get_by_role("alertdialog", name="Save changes?")
        save = dialog.get_by_role("button", name="Save All")
        discard = dialog.get_by_role("button", name="Don't Save")
        expect(save).to_be_focused()
        page.keyboard.press("Enter")
        expect(save).to_be_disabled()
        expect(discard).to_be_disabled()
        expect(save).to_be_focused()
        expect(dialog.get_by_role("status")).to_have_text("Working...")
        page.keyboard.press("Enter")
        discard.click(force=True)
        save.click(force=True)
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "1")
        expect(page.get_by_test_id("results")).to_have_attribute("data-selected", "")
        page.evaluate("dispatchEvent(new Event('fixture-saved'))")
        expect(dialog).to_have_count(0)
        expect(page.get_by_test_id("save")).to_be_focused()

    def test_suggestions_close_when_focus_leaves_the_field(self):
        page = self.open_page()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        field = dialog.get_by_role("combobox", name="File path")
        field.fill("many")
        popup = dialog.get_by_role("listbox")
        expect(popup).to_be_visible()
        # What the browser sends when the whole window loses the focus.
        field.dispatch_event("focusout", {"bubbles": True})
        page.wait_for_timeout(100)
        expect(popup).to_be_visible()
        for name in ("Cancel", "Confirm"):
            page.keyboard.press("Tab")
            button = dialog.get_by_role("button", name=name)
            expect(button).to_be_focused()
            expect(popup).to_be_hidden()
            expect(field).to_have_attribute("aria-expanded", "false")
            self.assertTrue(button.evaluate(IN_VIEW), f"{name} is covered")
        page.keyboard.press("Tab")
        expect(field).to_be_focused()
        expect(popup).to_be_visible()

    def test_resting_pointer_leaves_the_highlight_to_the_keyboard(self):
        page = self.open_page()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        field = dialog.get_by_role("combobox", name="File path")
        box = field.bounding_box()
        x, y = box["x"] + 60, box["y"] + 130
        page.mouse.move(x, y)
        field.fill("many")
        highlighted = dialog.get_by_role("option", selected=True)
        for index in range(24):
            # The browser notices with a delay that something else is under the pointer.
            page.wait_for_timeout(120)
            expect(highlighted).to_have_text(f"file-{index}")
            page.keyboard.press("ArrowDown")
        expect(highlighted).to_have_text("file-0")
        page.mouse.move(x, y + 1)
        under = page.evaluate("([x, y]) => document.elementFromPoint(x, y).textContent", [x, y + 1])
        self.assertNotEqual(under, "file-0")
        expect(highlighted).to_have_text(under)

    def test_every_field_has_a_name(self):
        page = self.open_page()
        page.get_by_test_id("permissions").click()
        dialog = page.get_by_role("dialog", name="Permissions")
        for name in ("Mode", "Owner", "Group name", "Permissions"):
            expect(dialog.get_by_role("textbox", name=name, exact=True)).to_have_count(1)
        # A placeholder alone is a name only where the browser makes it one.
        expect(dialog.get_by_placeholder("Group name")).to_have_attribute("aria-label", "Group name")

    def test_refused_value_is_explained_at_the_field(self):
        page = self.open_page()
        page.get_by_test_id("permissions").click()
        dialog = page.get_by_role("dialog", name="Permissions")
        mode = dialog.get_by_role("textbox", name="Mode")
        owner = dialog.get_by_role("textbox", name="Owner")
        error = dialog.get_by_role("alert")
        results = page.get_by_test_id("results")
        owner.fill("root")
        expect(error).to_have_count(0)
        dialog.get_by_role("button", name="Confirm").click()
        expect(owner).to_be_focused()
        expect(error).to_have_text("Enter a number.")
        expect(owner).to_have_attribute("aria-invalid", "true")
        self.assertEqual(owner.get_attribute("aria-describedby"), error.get_attribute("id"))
        expect(mode).not_to_have_attribute("aria-invalid", "true")
        # The first field that is wrong, wherever Enter was pressed.
        mode.fill("rw")
        owner.press("Enter")
        expect(mode).to_be_focused()
        expect(mode).to_have_attribute("aria-invalid", "true")
        expect(error).to_have_count(1)
        # An old error does not come back with the dialog.
        page.keyboard.press("Escape")
        page.get_by_test_id("permissions").click()
        expect(mode).to_be_focused()
        expect(error).to_have_count(0)
        mode.fill("0600")
        owner.fill("0")
        expect(results).to_have_attribute("data-submit", "0")
        owner.press("Enter")
        expect(error).to_have_count(0)
        expect(results).to_have_attribute("data-submit", "1")

    def test_everything_can_be_reached_at_400_percent_zoom(self):
        # What is left of 1280 x 1024 pixels.
        page = self.open_page(width=320, height=256)
        page.get_by_test_id("permissions").click()
        dialog = page.get_by_role("dialog", name="Permissions")
        self.assertEqual(dialog.evaluate("element => element.scrollWidth - element.clientWidth"), 0)
        controls = [*dialog.get_by_role("textbox").all(), *dialog.get_by_role("button").all()]
        self.assertEqual(len(controls), 6)
        expect(controls[0]).to_be_focused()
        for control in (*controls[1:], controls[0]):
            page.keyboard.press("Tab")
            expect(control).to_be_focused()
            self.assertTrue(control.evaluate(IN_VIEW))
        page.keyboard.press("Shift+Tab")
        expect(controls[-1]).to_be_focused()
        self.assertTrue(controls[-1].evaluate(IN_VIEW))
        page.keyboard.press("Escape")

        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        field = dialog.get_by_role("combobox", name="File path")
        field.fill("many/")
        page.keyboard.press("Tab")
        page.keyboard.press("Tab")
        page.keyboard.press("Enter")
        expect(dialog.get_by_role("alert")).to_have_text("Choose a file.")
        page.keyboard.press("ArrowUp")
        last = dialog.get_by_role("option", name="file-23")
        expect(last).to_have_attribute("aria-selected", "true")
        self.assertTrue(last.evaluate(IN_VIEW))
        # The end of a path tells files apart, so it is wrapped and not cut.
        field.fill("long")
        option = dialog.get_by_role("option", selected=True)
        expect(option).to_have_text(re.compile("^/srv/"))
        self.assertEqual(option.evaluate("element => element.scrollWidth - element.clientWidth"), 0)

    def test_half_visible_button_takes_a_click(self):
        page = self.open_page(width=320, height=256)
        page.get_by_test_id("permissions").click()
        dialog = page.get_by_role("dialog", name="Permissions")
        button = dialog.get_by_role("button", name="Confirm")
        dialog.evaluate("""(dialog, button) => dialog.scrollBy(0,
            button.getBoundingClientRect().top + 14 - dialog.getBoundingClientRect().bottom)""", button.element_handle())
        self.assertFalse(button.evaluate(IN_VIEW))
        box = button.bounding_box()
        page.mouse.move(box["x"] + 20, box["y"] + 6)
        page.mouse.down()
        expect(button).to_be_focused()
        page.mouse.up()
        expect(page.get_by_test_id("results")).to_have_attribute("data-submit", "1")

    def assert_contrast(self, minimum, locator, property, outside=False, pseudo=None):
        ratio = locator.evaluate(CONTRAST, {"property": property, "outside": outside, "pseudo": pseudo})
        self.assertGreaterEqual(ratio, minimum, f"{property} of {locator}")

    def test_contrast(self):
        page = self.open_page()
        page.get_by_test_id("outside").click()
        dialog = page.get_by_role("dialog", name="Quick open")
        field = dialog.get_by_role("combobox", name="File path")
        selected = dialog.get_by_role("option", selected=True)
        other = dialog.get_by_role("option", selected=False)
        self.assert_contrast(4.5, dialog.get_by_role("heading"), "color")
        self.assert_contrast(4.5, dialog.get_by_text("Choose a file"), "color")
        self.assert_contrast(4.5, field, "color")
        self.assert_contrast(4.5, field, "color", pseudo="::placeholder")
        self.assert_contrast(3, field, "borderTopColor")
        self.assert_contrast(3, field, "borderTopColor", outside=True)
        self.assert_contrast(4.5, selected, "color")
        self.assert_contrast(3, selected, "outlineColor", outside=True)
        self.assert_contrast(4.5, other, "color")
        other.hover()
        self.assert_contrast(4.5, selected, "color")
        page.keyboard.press("Escape")

        page.get_by_test_id("permissions").click()
        dialog = page.get_by_role("dialog", name="Permissions")
        mode = dialog.get_by_role("textbox", name="Mode")
        confirm = dialog.get_by_role("button", name="Confirm")
        cancel = dialog.get_by_role("button", name="Cancel")
        self.assert_contrast(4.5, dialog.get_by_text("Mode", exact=True), "color")
        mode.fill("rw")
        page.keyboard.press("Enter")
        self.assert_contrast(4.5, dialog.get_by_role("alert"), "color")
        for control, tabs in ((mode, 0), (cancel, 4), (confirm, 1)):
            for _ in range(tabs):
                page.keyboard.press("Tab")
            expect(control).to_be_focused()
            style = control.evaluate("element => [getComputedStyle(element).outlineStyle, getComputedStyle(element).outlineWidth]")
            self.assertEqual(style, ["solid", "2px"])
            self.assert_contrast(3, control, "outlineColor", outside=True)
        for button in (cancel, confirm):
            self.assert_contrast(4.5, button, "color")
            button.hover()
            self.assert_contrast(4.5, button, "color")
        page.keyboard.press("Escape")

        page.get_by_test_id("delete").click()
        delete = page.get_by_role("alertdialog", name="Delete item").get_by_role("button", name="Delete")
        self.assert_contrast(4.5, delete, "color")
        delete.hover()
        self.assert_contrast(4.5, delete, "color")

    def test_highlight_shows_in_forced_colours(self):
        page = self.open_page(forced_colors="active")
        page.get_by_test_id("outside").click()
        alpha = page.get_by_role("option", name="alpha.txt")
        expect(alpha).to_have_attribute("aria-selected", "true")
        highlighted = alpha.screenshot(animations="disabled")
        page.keyboard.press("ArrowDown")
        expect(alpha).to_have_attribute("aria-selected", "false")
        plain = alpha.screenshot(animations="disabled")
        page.keyboard.press("ArrowDown")
        expect(alpha).to_have_attribute("aria-selected", "true")
        self.assertTrue(alpha.screenshot(animations="disabled") == highlighted, "the picture is not stable")
        self.assertTrue(plain != highlighted, "the highlighted option looks like the others")


if __name__ == "__main__":
    unittest.main(verbosity=2)
