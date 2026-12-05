"""Count the JavaScript requests a signed-in admin first open actually makes.

Point it at an already-running panel, as `panel-smoke.spec.py` does. Logs in
through the API, opens the admin shell as a person would, and reports how many
`*.js` responses that first open cost — then fails if the number exceeds the
budget.

Why this exists
---------------
`docs/LONG-TERM-PLAN.md` has carried "signed-in first open < 35 JS requests"
since 2026-10-20. The only numbers behind it were hand measurements against a
17-node production fixture (75 → 73 → 69 across three releases, recorded in
`docs/OPEN-WORK.md`). None of that could fail a build, so the target could drift
without anyone noticing. This turns it into a number CI prints and a ceiling CI
enforces.

Why the ceiling is a ratchet, not 35
------------------------------------
Against this harness the count is not comparable to the production figure: the
fixture has no nodes, so the per-row lazy chunks a real fleet pays for are never
requested. A literal `< 35` here would pass today and prove nothing about
production, which is the "plausible number that is worse than an error" failure
this repository warns about. So the assertion has two parts:

  * a hard ceiling (`BUDGET`, default 75) that fails on a real regression, and
  * a floor check that fails if the count collapses to something implausible,
    which is how a broken harness reports success.

Measured against this harness at the time of writing: **58** requests on a fresh
install with the embedded default theme. The ceiling sits at 75 rather than at 59
so an ordinary feature that pulls in a handful more chunks does not fail the
build — the assertion is for a regression that adds tens of requests (an
accidental eager import, a cache-busting change), not for counting every file.
Lower it when the count drops; raising it is a deliberate edit here, in the same
commit as whatever raised the count.

Usage:
    python script/js-request-budget.spec.py [base_url]

Environment:
    PANEL_USER, PANEL_PASSWORD   credentials (default admin/E2e-verify1)
    JS_REQUEST_BUDGET            override the ceiling
"""
import os
import sys

from playwright.sync_api import sync_playwright

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:25774").rstrip("/")
USER = os.environ.get("PANEL_USER", "admin")
PASSWORD = os.environ.get("PANEL_PASSWORD", "E2e-verify1")
BUDGET = int(os.environ.get("JS_REQUEST_BUDGET", "75"))
# Below this the harness is not measuring a real first open. Set well under the
# observed count rather than at it, so ordinary code changes do not trip it; a
# collapse to single digits means the page did not boot.
FLOOR = int(os.environ.get("JS_REQUEST_FLOOR", "10"))


def same_origin(url: str) -> bool:
    return url.startswith(BASE)


def main() -> int:
    js_requests: list[str] = []

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        # A fresh context is the point: the HTTP cache and the service worker are
        # per-context, so this is a cold first open and not a cache replay.
        context = browser.new_context()
        page = context.new_page()
        page.set_default_timeout(25000)

        def on_response(response):
            url = response.url
            # Only same-origin JavaScript counts: a third-party script is not
            # this panel's payload, and non-JS resources are a different budget.
            if same_origin(url) and ".js" in url.split("?")[0] and response.status < 400:
                js_requests.append(url)

        page.on("response", on_response)

        # A document has to be open before `fetch` has an origin to resolve
        # against; the login call below is relative for the same reason.
        page.goto(BASE + "/", wait_until="domcontentloaded", timeout=30000)

        # Sign in through the API, then let the SPA open itself: the login form is
        # a property of whichever theme is installed, and this measurement is not
        # about the form.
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

        # Reset the counter past the login bootstrap, then take one cold read of
        # the admin shell. `networkidle` is what makes the lazy chunks land inside
        # the measurement instead of after it.
        js_requests.clear()
        page.goto(BASE + "/admin/dashboard", wait_until="networkidle", timeout=30000)
        page.wait_for_timeout(1500)

        count = len(js_requests)
        unique = len(set(js_requests))
        browser.close()

    print(f"signed-in first open: {count} JS requests ({unique} distinct files)")
    for url in sorted(set(js_requests)):
        print(f"  {url}")

    failures = []
    if count > BUDGET:
        failures.append(
            f"{count} JS requests exceeds the budget of {BUDGET}; "
            f"if that is intended, raise JS_REQUEST_BUDGET in this file in the same commit"
        )
    if count < FLOOR:
        failures.append(
            f"only {count} JS requests were observed, below the floor of {FLOOR}: "
            f"the page probably did not boot, so this run does not measure anything"
        )
    if unique != count:
        # Duplicates mean the same file was fetched twice, which is a real
        # problem (a broken preload or a cache miss) rather than a budget one.
        failures.append(f"{count - unique} JS request(s) were duplicated")

    if failures:
        for line in failures:
            print(f"FAIL: {line}")
        return 1
    print(f"OK: within {BUDGET} JS requests and above the {FLOOR}-request floor")
    return 0


if __name__ == "__main__":
    sys.exit(main())
