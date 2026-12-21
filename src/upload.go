package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mxschmitt/playwright-go"
)

// Twizzit import through a headless browser (Playwright). Port of the former
// Python uploader: Contacts > "+" > add multiple contacts > upload CSV >
// validate > import.
//
// Settings (.env or real environment variables):
//
//	TWIZZIT_USER, TWIZZIT_PASS   required
//	TWIZZIT_ORG_ID               default 54059
//	UPDATE_LICENCE_ID            default 53047; checkbox "Lidmaatschappen aanvragen"
//	                             for matching contacts (#import-update-licence-<id>).
//	                             If the import fails on that step, re-record it with
//	                             `playwright codegen` and set it here.
//	TWIZZIT_SESSION_DIR          directory for persisted session (default: uses TWIZZIT_SESSION or cwd)
//	TWIZZIT_SESSION              saved login session file, default twizzit-session.json (keep private)
//	PLAYWRIGHT_SCREENSHOTS_DIR   directory for screenshots, default screenshots
//	HEADLESS=0                   watch the browser while debugging

const twizzitLoginURL = "https://app.twizzit.com/v2/login?locale=nl"

type uploadOptions struct {
	SessionDir     string
	ScreenshotsDir string
}

// stepError is panicked by must() and turned back into an error by
// uploadToTwizzit, so the long Playwright sequence stays readable.
type stepError struct{ err error }

func must(err error, what string) {
	if err != nil {
		panic(stepError{fmt.Errorf("%s: %w", what, err)})
	}
}

func mustVal[T any](v T, err error, what string) T {
	must(err, what)
	return v
}

func ulog(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

func resolveSessionPath(sessionDir string) string {
	if sessionDir != "" {
		if strings.HasSuffix(strings.ToLower(sessionDir), ".json") {
			return sessionDir
		}
		return filepath.Join(sessionDir, "twizzit-session.json")
	}
	return envOr("TWIZZIT_SESSION", "twizzit-session.json")
}

func resolveScreenshotsDir(screenshotsDir string) string {
	if screenshotsDir != "" {
		return screenshotsDir
	}
	return "screenshots"
}

func uploadScreenshot(page playwright.Page, screenshotsDir, label string) {
	if page == nil {
		return
	}
	dir := resolveScreenshotsDir(screenshotsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		ulog("could not create %s: %v", dir, err)
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("%s-%s.png", label, time.Now().Format("20060102-150405")))
	if _, err := page.Screenshot(playwright.PageScreenshotOptions{
		Path:     playwright.String(path),
		FullPage: playwright.Bool(true),
	}); err != nil {
		ulog("could not take screenshot: %v", err) // never hide the real error
		return
	}
	ulog("screenshot saved: %s", path)
}

// describePage logs where the browser is and which clickable things exist.
func describePage(page playwright.Page) {
	ulog("page url:   %s", page.URL())
	if title, err := page.Title(); err == nil {
		ulog("page title: %q", title)
	}
	texts, err := page.Locator("button, a, [role=button]").AllInnerTexts()
	if err != nil {
		ulog("could not describe page: %v", err)
		return
	}
	var clean []string
	for _, t := range texts {
		if t = strings.Join(strings.Fields(t), " "); t != "" {
			clean = append(clean, t)
		}
	}
	if len(clean) > 40 {
		clean = clean[:40]
	}
	ulog("clickable texts: %q", clean)
}

func isLoginPage(page playwright.Page) bool {
	n, err := page.Locator(`input[name="password"]`).Count()
	return err == nil && n > 0
}

func requireEnv(name string) string {
	v := os.Getenv(name)
	if v == "" {
		panic(stepError{fmt.Errorf("missing %s", name)})
	}
	return v
}

func uploadToTwizzit(csvPath string, opts uploadOptions) (err error) {
	info, serr := os.Stat(csvPath)
	if serr != nil {
		return fmt.Errorf("%s not found: %w", csvPath, serr)
	}
	if info.Size() < 200 {
		return fmt.Errorf("%s looks empty, refusing to upload", csvPath)
	}
	absCSV, aerr := filepath.Abs(csvPath)
	if aerr != nil {
		return aerr
	}

	statePath := resolveSessionPath(opts.SessionDir)
	screenshotsDir := resolveScreenshotsDir(opts.ScreenshotsDir)
	headless := os.Getenv("HEADLESS") != "0"

	pw, rerr := playwright.Run()
	if rerr != nil {
		return fmt.Errorf("starting playwright (did you run the browser install?): %w", rerr)
	}
	defer pw.Stop()

	browser, lerr := pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{
		Headless: playwright.Bool(headless),
	})
	if lerr != nil {
		return fmt.Errorf("launching chromium: %w", lerr)
	}
	defer browser.Close()

	ctxOpts := playwright.BrowserNewContextOptions{
		Locale: playwright.String("nl-BE"), // the recorded selectors are Dutch labels
	}
	if _, statErr := os.Stat(statePath); statErr == nil {
		ctxOpts.StorageStatePath = playwright.String(statePath)
	}
	context, cerr := browser.NewContext(ctxOpts)
	if cerr != nil {
		return fmt.Errorf("creating browser context: %w", cerr)
	}
	context.SetDefaultTimeout(30_000)

	page, perr := context.NewPage()
	if perr != nil {
		return fmt.Errorf("opening page: %w", perr)
	}

	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(stepError)
			if !ok {
				panic(r)
			}
			err = se.err
			ulog("FAILED: %v", err)
			uploadScreenshot(page, screenshotsDir, "fail")
		}
	}()

	twizzitLogin(page, context, statePath)
	twizzitRunImport(page, absCSV, screenshotsDir)
	ulog("import finished")
	return nil
}

func twizzitLogin(page playwright.Page, context playwright.BrowserContext, statePath string) {
	_, err := page.Goto(twizzitLoginURL, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	must(err, "opening login page")
	must(page.WaitForLoadState(playwright.PageWaitForLoadStateOptions{State: playwright.LoadStateNetworkidle}), "waiting for login page")

	if !isLoginPage(page) {
		ulog("saved session still valid, skipping login")
		return
	}

	ulog("logging in")
	must(page.Fill(`input[name="username"]`, requireEnv("TWIZZIT_USER")), "filling username")
	// Leaving the username field makes the page ask the server whether the
	// account needs an auth code; if so, #auth-code becomes visible.
	must(page.Press(`input[name="username"]`, "Tab"), "leaving username field")
	page.WaitForTimeout(1500)
	if visible, _ := page.Locator("#auth-code").IsVisible(); visible {
		must(errors.New("this account has 2FA enabled; only accounts without it are supported"), "login")
	}
	must(page.Fill(`input[name="password"]`, requireEnv("TWIZZIT_PASS")), "filling password")
	must(page.Click(`button[type="submit"]`), "submitting login")
	must(page.WaitForLoadState(playwright.PageWaitForLoadStateOptions{State: playwright.LoadStateNetworkidle}), "waiting after login")

	if isLoginPage(page) {
		must(errors.New("wrong username or password"), "login failed")
	}

	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		must(err, "creating session directory")
	}
	_, err = context.StorageState(playwright.BrowserContextStorageStateOptions{
		Path: playwright.String(statePath),
	})
	must(err, "saving session")
	must(os.Chmod(statePath, 0o600), "protecting session file")
	ulog("login OK, session saved to %s", statePath)
}

// twizzitRunImport drives the import wizard. Selectors come from
// `playwright codegen`. The counts in the labels ("Maak N nieuwe contacten
// aan", "N overeenkomende contacten") change from day to day, so they are
// matched with a regex instead of the recorded number.
func twizzitRunImport(page playwright.Page, csvPath, screenshotsDir string) {
	orgID := envOr("TWIZZIT_ORG_ID", "54059")
	licenceID := envOr("UPDATE_LICENCE_ID", "53047")
	url := "https://app.twizzit.com/v2/clubmanager?organization-id=" + orgID

	_, err := page.Goto(url, playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded})
	must(err, "opening club manager")
	must(page.WaitForLoadState(playwright.PageWaitForLoadStateOptions{State: playwright.LoadStateNetworkidle}), "waiting for club manager")
	if isLoginPage(page) {
		must(errors.New("redirected to the login page"), "opening club manager")
	}
	ulog("opened %s", page.URL())

	addButton := page.GetByRole(*playwright.AriaRoleButton, playwright.PageGetByRoleOptions{
		Name: "+ Contact Meerdere contacten",
	})
	if err := addButton.WaitFor(playwright.LocatorWaitForOptions{Timeout: playwright.Float(20_000)}); err != nil {
		describePage(page)
		must(err, fmt.Sprintf("'+ Contact Meerdere contacten' button not found on %s (see the screenshot and clickable texts above)", page.URL()))
	}
	must(addButton.Click(), "clicking add contacts")
	must(page.GetByRole(*playwright.AriaRoleLink, playwright.PageGetByRoleOptions{Name: "Meerdere contacten toevoegen"}).Click(), "choosing multiple contacts")
	must(page.GetByRole(*playwright.AriaRoleButton, playwright.PageGetByRoleOptions{Name: "Selecteer een .csv bestand ("}).SetInputFiles(csvPath), "selecting the CSV")
	must(page.GetByRole(*playwright.AriaRoleButton, playwright.PageGetByRoleOptions{Name: "Lijst valideren"}).Click(), "validating the list")

	newLabel := regexp.MustCompile(`Maak \d+ nieuwe contacten aan`)
	matchLabel := regexp.MustCompile(`\d+ overeenkomende contacten`)

	checkbox := func(name any, exact bool) playwright.Locator {
		return page.GetByRole(*playwright.AriaRoleCheckbox, playwright.PageGetByRoleOptions{
			Name:  name,
			Exact: playwright.Bool(exact),
		})
	}

	// Validation of the list can take a moment.
	must(checkbox(newLabel, false).WaitFor(playwright.LocatorWaitForOptions{Timeout: playwright.Float(90_000)}), "waiting for validation")

	// New contacts: create them and request the Chirojeugd Vlaanderen membership.
	must(page.GetByText(newLabel).Click(), "opening new-contacts options")
	must(checkbox(newLabel, false).Check(), "ticking new contacts")
	must(page.Locator("#create-options").GetByText("Lidmaatschappen aanvragen bij").Click(), "opening membership options (new)")
	must(checkbox("Lidmaatschappen aanvragen bij Chirojeugd Vlaanderen", true).Check(), "ticking membership (new)")

	// Matching (existing) contacts: update them and request the membership.
	must(page.GetByText(matchLabel).Click(), "opening matching-contacts options")
	must(checkbox(matchLabel, false).Check(), "ticking matching contacts")
	must(page.Locator("#update-options").GetByText("Lidmaatschappen aanvragen bij").Click(), "opening membership options (update)")
	must(page.Locator("#import-update-licence-"+licenceID).Check(), "ticking membership (update); re-record UPDATE_LICENCE_ID if the number changed")

	must(page.GetByRole(*playwright.AriaRoleButton, playwright.PageGetByRoleOptions{Name: "Importeren starten"}).Click(), "starting import")
	must(page.GetByRole(*playwright.AriaRoleButton, playwright.PageGetByRoleOptions{Name: "Bevestig"}).Click(), "confirming import")

	// The import is done when the "Sluiten" link shows up. Keep a screenshot of
	// the result screen so you can check what happened on each run.
	closeLink := page.GetByRole(*playwright.AriaRoleLink, playwright.PageGetByRoleOptions{Name: "Sluiten"})
	must(closeLink.WaitFor(playwright.LocatorWaitForOptions{Timeout: playwright.Float(180_000)}), "waiting for import to finish")
	uploadScreenshot(page, screenshotsDir, "import-result")
	must(closeLink.Click(), "closing result screen")
}
