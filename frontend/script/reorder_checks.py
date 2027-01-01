"""Steps and texts for the specs of lists whose rows can be moved (nodes and ping tasks)."""

import json
from pathlib import Path

LOCALES = Path(__file__).resolve().parents[1] / "src/i18n/locales"
LANGUAGES = sorted(path.stem for path in LOCALES.glob("*.json"))
LIVE_REGION = "[id^=DndLiveRegion]"


def reorder_texts(language):
    """The `reorder` texts of a language, ready for `str.format`."""
    texts = json.loads((LOCALES / f"{language}.json").read_text(encoding="utf-8"))["reorder"]
    return {key: text.replace("{{", "{").replace("}}", "}") for key, text in texts.items()}


def record_announcements(page):
    """Keep everything dnd-kit has a screen reader say, also what is replaced at once."""
    page.add_init_script("""
        window.announcements = [];
        new MutationObserver(() => {
            const text = document.querySelector('%s')?.textContent;
            if (text && text !== window.announcements.at(-1)) window.announcements.push(text);
        }).observe(document, {childList: true, characterData: true, subtree: true});
    """ % LIVE_REGION)


def say(page, text):
    """Wait until `text` is the last announcement."""
    try:
        page.wait_for_function("text => window.announcements.at(-1) === text", arg=text, timeout=5000)
    except Exception as error:
        raise AssertionError(
            f"expected {text!r}, heard {page.evaluate('() => window.announcements')}") from error


def move_with_keyboard(page, handle, *keys):
    """Pick a row up and press `keys`. It is still held afterwards."""
    handle.focus()
    page.keyboard.press("Space")
    # dnd-kit listens for the keys a moment after that, and a key within 20 ms can be lost.
    page.wait_for_timeout(250)
    for key in keys:
        page.keyboard.press(key)
        page.wait_for_timeout(250)


def drag_with_mouse(page, source, target):
    start, end = source.bounding_box(), target.bounding_box()
    page.mouse.move(start["x"] + start["width"] / 2, start["y"] + start["height"] / 2)
    page.mouse.down()
    page.mouse.move(end["x"] + end["width"] / 2, end["y"] + end["height"] / 2, steps=12)
    page.wait_for_timeout(250)
    page.mouse.up()
    page.wait_for_timeout(300)
