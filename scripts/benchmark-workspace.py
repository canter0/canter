"""Opt-in Playwright benchmark using only a local Go fixture and Next production build.

Build and serve web with CANTER_API_ORIGIN=http://127.0.0.1:18680 on port 3131.
With Playwright and Chromium installed, set CANTER_TEST_DATABASE_URL to a
disposable PostgreSQL database (the integration fixture TRUNCATES tables), then run
CANTER_BENCH_WEB=1 go test -v -count=1 -run '^TestWorkspaceBrowserPerformance$' ./internal/controlplane
"""

import os
import shutil
from statistics import median

from playwright.sync_api import sync_playwright

ORIGIN = "http://127.0.0.1:3131"
CHAT = "/app/conversations/conv_test"
TWO_FRAMES = "() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => r(0))))"


def measure(context, path):
    if path.startswith("/app"):
        context.add_cookies([dict(url=ORIGIN, name="canter_session", value=os.environ["CANTER_TEST_SESSION"])])
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    session = context.new_cdp_session(page)
    session.send("Performance.enable")

    def metric(name):
        return next(item["value"] for item in session.send("Performance.getMetrics")["metrics"]
                    if item["name"] == name)

    response = page.goto(ORIGIN + path)
    assert response.status == 200 and page.url == ORIGIN + path
    composer = page.get_by_label("Message Canter", exact=True).first
    if path == CHAT:
        # All five batches must be reflected in the 25 action summaries.
        page.wait_for_function("""document.querySelectorAll('button[aria-label^="60 actions"]').length === 25""")
        page.get_by_text("assistant run_20000", exact=True).wait_for()
    elif path == "/app":
        composer.wait_for()
    else:
        page.locator("h1").first.wait_for()
    page.evaluate(TWO_FRAMES)
    result = page.evaluate("""() => ({
        ready_ms: performance.now(),
        fcp_ms: performance.getEntriesByName('first-contentful-paint')[0].startTime,
        script_bytes: performance.getEntriesByType('resource')
            .filter(r => r.initiatorType === 'script').reduce((sum, r) => sum + r.encodedBodySize, 0),
        elements: document.querySelectorAll('*').length
    })""")
    result["task_ms"] = metric("TaskDuration") * 1000
    session.send("HeapProfiler.collectGarbage")
    result["heap_bytes"] = metric("JSHeapUsedSize")

    if path == CHAT:
        start = metric("TaskDuration")
        composer.press_sequentially("hello world")
        page.evaluate(TWO_FRAMES)
        result["typing_task_ms"] = (metric("TaskDuration") - start) * 1000
        assert composer.input_value() == "hello world"
        button = page.locator('button[aria-label^="60 actions"]').last
        button.click()
        page.locator('[title="canter_list_apps"]').last.wait_for()
        assert button.get_attribute("aria-expanded") == "true"
        button.click()
        assert button.get_attribute("aria-expanded") == "false"
        page.get_by_label("Show workspace panel", exact=True).click()
        page.get_by_label("Open workspace view", exact=True).click()
        page.get_by_role("menuitem", name="Activity").click()
        page.get_by_text("No recorded actions yet.", exact=True).wait_for()
    assert not errors, errors
    return result


if __name__ == "__main__":
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=shutil.which("chromium"))
        for path in [CHAT, "/app", "/", "/pricing", "/docs"]:
            samples = []
            for _ in range(6):
                with browser.new_context(viewport={"width": 1440, "height": 900}) as context:
                    samples.append(measure(context, path))
            print(path, {k: round(median(s[k] for s in samples[1:]), 2) for k in samples[0]}, flush=True)
        browser.close()
