#!/usr/bin/env python3
"""Uploads contact_import.csv to Twizzit through a headless browser.

Run from cron AFTER the Go exporter (see run.sh). Settings come from a .env file
next to this script (or real environment variables, which win):

    TWIZZIT_USER=...
    TWIZZIT_PASS=...
    CSV_PATH=/opt/stamhoofd-twizzit/contact_import.csv   # optional
    HEADLESS=1                   # set to 0 to watch the browser while debugging

Setup:
    python3 -m venv venv
    ./venv/bin/pip install playwright
    ./venv/bin/playwright install --with-deps chromium

Exit code is non-zero on any failure, so cron/run.sh can notify you.
"""
import datetime
import os
import pathlib
import re
import sys

from playwright.sync_api import TimeoutError as PlaywrightTimeout
from playwright.sync_api import sync_playwright

BASE_DIR = pathlib.Path(__file__).resolve().parent
LOGIN_URL = "https://app.twizzit.com/v2/login?locale=nl"
CLUBMANAGER_URL = "https://app.twizzit.com/v2/clubmanager?organization-id=54059"
# Checkbox "Lidmaatschappen aanvragen" for matching contacts, as recorded by codegen
# (#import-update-licence-<id>). The number may change per season or organisation:
# if the import fails on that step, re-record it and set UPDATE_LICENCE_ID in .env.
UPDATE_LICENCE_ID = os.environ.get("UPDATE_LICENCE_ID", "53047")


def load_env(path):
    """Minimal .env reader. Real environment variables win over the file."""
    if not path.exists():
        return
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, _, value = line.partition("=")
        value = value.strip().strip('"').strip("'")
        os.environ.setdefault(key.strip(), value)


load_env(BASE_DIR / ".env")

CSV_PATH = pathlib.Path(os.environ.get("CSV_PATH", BASE_DIR / "contact_import.csv"))
STATE_PATH = BASE_DIR / "twizzit-session.json"  # saved login session (keep private)
SHOTS_DIR = BASE_DIR / "screenshots"
HEADLESS = os.environ.get("HEADLESS", "1") != "0"


def log(msg):
    print(f"{datetime.datetime.now():%Y-%m-%d %H:%M:%S} {msg}", flush=True)


def require_env(name):
    value = os.environ.get(name, "")
    if not value:
        sys.exit(f"error: missing {name}")
    return value


def screenshot(page, label):
    SHOTS_DIR.mkdir(exist_ok=True)
    path = SHOTS_DIR / f"{label}-{datetime.datetime.now():%Y%m%d-%H%M%S}.png"
    try:
        page.screenshot(path=str(path), full_page=True)
        log(f"screenshot saved: {path}")
    except Exception as exc:  # never let a failed screenshot hide the real error
        log(f"could not take screenshot: {exc}")


def describe_page(page):
    """Logs where the browser is and what clickable things are on the page."""
    try:
        log(f"page url:   {page.url}")
        log(f"page title: {page.title()!r}")
        texts = page.locator("button, a, [role=button]").all_inner_texts()
        texts = [" ".join(t.split()) for t in texts if t.strip()]
        log(f"clickable texts ({len(texts)}): {texts[:40]}")
    except Exception as exc:
        log(f"could not describe page: {exc}")


def is_login_page(page):
    return page.locator('input[name="password"]').count() > 0


def login(page, context):
    """Logs in unless the saved session is still valid."""
    page.goto(LOGIN_URL, wait_until="domcontentloaded")
    page.wait_for_load_state("networkidle")

    if not is_login_page(page):
        log("saved session still valid, skipping login")
        return

    log("logging in")
    page.fill('input[name="username"]', require_env("TWIZZIT_USER"))
    # Leaving the username field makes the page ask the server whether the
    # account needs an auth code; if so, #auth-code becomes visible.
    page.press('input[name="username"]', "Tab")
    page.wait_for_timeout(1500)
    if page.locator("#auth-code").is_visible():
        raise RuntimeError("this account has 2FA enabled; this script only supports accounts without it")
    page.fill('input[name="password"]', require_env("TWIZZIT_PASS"))

    page.click('button[type="submit"]')
    page.wait_for_load_state("networkidle")

    if is_login_page(page):
        raise RuntimeError("login failed: wrong username or password")

    context.storage_state(path=str(STATE_PATH))
    os.chmod(STATE_PATH, 0o600)
    log("login OK, session saved")


def run_import(page):
    """Contacts > '+' > add multiple contacts > upload CSV > validate > import.

    Selectors come from `playwright codegen`. The two counts in the labels
    ("Maak N nieuwe contacten aan", "N overeenkomende contacten") change from
    day to day, so they are matched with a regex instead of the recorded number.
    """
    page.goto(CLUBMANAGER_URL, wait_until="domcontentloaded")
    page.wait_for_load_state("networkidle")
    if is_login_page(page):
        raise RuntimeError("redirected to the login page when opening the club manager")

    log(f"opened {page.url}")

    add_button = page.get_by_role("button", name="+ Contact Meerdere contacten")
    try:
        add_button.wait_for(timeout=20_000)
    except PlaywrightTimeout:
        describe_page(page)
        raise RuntimeError(
            f"'+ Contact Meerdere contacten' button not found on {page.url} "
            "(see the screenshot and the clickable texts above)"
        )
    add_button.click()
    page.get_by_role("link", name="Meerdere contacten toevoegen").click()
    page.get_by_role("button", name="Selecteer een .csv bestand (").set_input_files(str(CSV_PATH))
    page.get_by_role("button", name="Lijst valideren").click()

    new_label = re.compile(r"Maak \d+ nieuwe contacten aan")
    match_label = re.compile(r"\d+ overeenkomende contacten")

    # Validation of the list can take a moment.
    page.get_by_role("checkbox", name=new_label).wait_for(timeout=90_000)

    # New contacts: create them and request the Chirojeugd Vlaanderen membership.
    page.get_by_text(new_label).click()
    page.get_by_role("checkbox", name=new_label).check()
    page.locator("#create-options").get_by_text("Lidmaatschappen aanvragen bij").click()
    page.get_by_role(
        "checkbox", name="Lidmaatschappen aanvragen bij Chirojeugd Vlaanderen", exact=True
    ).check()

    # Matching (existing) contacts: update them and request the membership.
    page.get_by_text(match_label).click()
    page.get_by_role("checkbox", name=match_label).check()
    page.locator("#update-options").get_by_text("Lidmaatschappen aanvragen bij").click()
    page.locator(f"#import-update-licence-{UPDATE_LICENCE_ID}").check()

    page.get_by_role("button", name="Importeren starten").click()
    page.get_by_role("button", name="Bevestig").click()

    # The import is done when the "Sluiten" link shows up. Keep a screenshot of the
    # result screen so you can check what happened on each run.
    close = page.get_by_role("link", name="Sluiten")
    close.wait_for(timeout=180_000)
    screenshot(page, "import-result")
    close.click()


def main():
    if not CSV_PATH.exists():
        sys.exit(f"error: {CSV_PATH} not found (did the exporter run?)")
    if CSV_PATH.stat().st_size < 200:
        sys.exit(f"error: {CSV_PATH} looks empty, refusing to upload")

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=HEADLESS)
        context = browser.new_context(
            locale="nl-BE",  # the recorded selectors are Dutch labels
            storage_state=str(STATE_PATH) if STATE_PATH.exists() else None,
        )
        context.set_default_timeout(30_000)
        page = context.new_page()
        try:
            login(page, context)
            run_import(page)
            log("import finished")
        except (PlaywrightTimeout, RuntimeError, NotImplementedError) as exc:
            log(f"FAILED: {exc}")
            screenshot(page, "fail")
            sys.exit(1)
        except Exception:
            screenshot(page, "fail")
            raise
        finally:
            browser.close()


if __name__ == "__main__":
    main()
