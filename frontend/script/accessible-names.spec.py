"""Audit that the panel's interactive elements have accessible names.

Point it at a running panel, as `panel-smoke.spec.py` does. It signs in through
the API, walks the pages a signed-in admin actually uses, and fails if any
interactive element is reachable but nameless.

Why this exists
---------------
`docs/OPEN-WORK.md` records "no screen-reader pass over the node-detail chart or
the dashboard — `chart-a11y.spec.py` is keyboard-only". That gap is real and
this does not close it: a real assistive-technology session needs a person. What
it closes is the part that *can* be automated and that a screen reader would
trip over first — a button or link with no name at all, which announces as
"button" and nothing else.

Scope and honesty
-----------------
This is an **accessible-name audit**, not a screen-reader pass:

  * it checks that every `button`, `[role=button]`, `a[href]`, `input`, `select`
    and `textarea` that is visible has a name from aria-label, aria-labelledby,
    visible text, an associated `<label>`, or a `title`;
  * it does **not** judge whether the name is *good*, whether reading order is
    sensible, whether focus order matches visual order, or whether a live region
    announces the right thing. Those need a human with a screen reader.

Recording that distinction matters: "a11y checked in CI" would be a claim this
cannot support, and the OPEN-WORK entry stays open for the human pass.

Usage:
    python script/accessible-names.spec.py [base_url]

Environment:
    PANEL_USER, PANEL_PASSWORD   credentials (default admin/E2e-verify1)
    A11Y_ROUTES                  comma-separated routes to audit (default below)
"""
import os
import sys

from playwright.sync_api import sync_playwright

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:25774").rstrip("/")
USER = os.environ.get("PANEL_USER", "admin")
PASSWORD = os.environ.get("PANEL_PASSWORD", "E2e-verify1")

DEFAULT_ROUTES = "/admin/dashboard,/admin/servers,/admin/account,/admin/about"
ROUTES = [r.strip() for r in os.environ.get("A11Y_ROUTES", DEFAULT_ROUTES).split(",") if r.strip()]

# Kept in page context: it has to run against the rendered DOM.
AUDIT = """
() => {
  const NAMED_BY_TEXT = new Set(['button', 'a', 'summary', 'option']);
  const interactive = [
    ...document.querySelectorAll(
      'button, [role="button"], a[href], input:not([type="hidden"]), select, textarea, summary'
    ),
  ];

  // "Reachable" for a screen reader, not "large enough to see". A control with
  // zero height is still in the accessibility tree and still announces — this
  // audit originally required width and height > 0, and that skipped an empty
  // `<button><span/></button>` I had injected to test it. Hidden by display,
  // visibility or opacity is excluded, because those really do remove it.
  const visible = (el) => {
    const style = window.getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden' || Number(style.opacity) === 0) return false;
    // A control inside a collapsed ancestor has no box at all: still reachable if
    // the ancestor is only clipped, not display:none, so do not require a box.
    return true;
  };

  const name = (el) => {
    const aria = el.getAttribute('aria-label');
    if (aria && aria.trim()) return aria.trim();

    const labelledBy = el.getAttribute('aria-labelledby');
    if (labelledBy) {
      const text = labelledBy
        .split(/\\s+/)
        .map((id) => document.getElementById(id)?.textContent ?? '')
        .join(' ')
        .trim();
      if (text) return text;
    }

    const title = el.getAttribute('title');
    if (title && title.trim()) return title.trim();

    if (el.id) {
      const explicit = document.querySelector(`label[for="${CSS.escape(el.id)}"]`);
      const text = explicit?.textContent?.trim();
      if (text) return text;
    }
    const wrapping = el.closest('label');
    if (wrapping) {
      const text = wrapping.textContent?.trim();
      if (text) return text;
    }

    if (NAMED_BY_TEXT.has(el.tagName.toLowerCase())) {
      const text = (el.innerText || el.textContent || '').trim();
      if (text) return text;
      const img = el.querySelector('img[alt]');
      if (img?.alt?.trim()) return img.alt.trim();
    }

    if (el.tagName.toLowerCase() === 'input') {
      const type = (el.getAttribute('type') || 'text').toLowerCase();
      if (type === 'submit' || type === 'button') {
        const value = el.value?.trim();
        if (value) return value;
        // A submit button with a default label is named by the platform.
        if (type === 'submit') return 'Submit';
      }
      if (type === 'image') {
        const alt = el.getAttribute('alt');
        if (alt?.trim()) return alt.trim();
      }
      const placeholder = el.getAttribute('placeholder');
      // A placeholder is not a label; it disappears on input and is not
      // announced as the control's name by every reader. Count it as unnamed.
      void placeholder;
    }
    return '';
  };

  const unnamed = [];
  for (const el of interactive) {
    if (!visible(el)) continue;
    if (el.closest('[aria-hidden="true"]')) continue;
    if (name(el)) continue;
    unnamed.push({
      tag: el.tagName.toLowerCase(),
      type: el.getAttribute('type') || '',
      id: el.id || '',
      role: el.getAttribute('role') || '',
      testid: el.getAttribute('data-testid') || '',
      html: el.outerHTML.slice(0, 120),
    });
  }
  return unnamed;
}
"""


def describe(entry):
    parts = [f"<{entry['tag']}"]
    if entry["type"]:
        parts.append(f' type="{entry["type"]}"')
    if entry["role"]:
        parts.append(f' role="{entry["role"]}"')
    parts.append(">")
    label = entry["testid"] or entry["id"] or entry["html"]
    return f"{''.join(parts)}  {label}"


def main() -> int:
    problems = []
    audited = 0

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        context = browser.new_context()
        page = context.new_page()
        page.set_default_timeout(25000)

        page.goto(BASE + "/", wait_until="domcontentloaded", timeout=30000)
        login = page.evaluate(
            """async ([user, password]) => {
                 const response = await fetch("/api/login", {
                   method: "POST",
                   headers: { "Content-Type": "application/json" },
                   credentials: "same-origin",
                   body: JSON.stringify({ username: user, password }),
                 });
                 return { status: response.status };
               }""",
            [USER, PASSWORD],
        )
        if login["status"] != 200:
            print(f"FAIL: could not sign in: {login}")
            browser.close()
            return 1

        for route in ROUTES:
            page.goto(BASE + route, wait_until="networkidle", timeout=30000)
            # Lazy panels mount after the network settles.
            page.wait_for_timeout(1200)
            found = page.evaluate(AUDIT)
            audited += 1
            for entry in found:
                problems.append(f"{route}: {describe(entry)}")

        browser.close()

    if audited == 0:
        print("FAIL: no route was audited; the harness measured nothing")
        return 1

    print(f"audited {audited} route(s): {', '.join(ROUTES)}")
    if problems:
        print(f"FAIL: {len(problems)} interactive element(s) have no accessible name")
        for line in problems:
            print(f"  {line}")
        print(
            "\nAdd an aria-label, aria-labelledby, visible text, or an associated <label>. "
            "A placeholder is not a name."
        )
        return 1

    print(
        "OK: every visible interactive element has an accessible name.\n"
        "This is not a screen-reader pass: reading order, announcement quality and\n"
        "focus order still need a human with real assistive technology."
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
