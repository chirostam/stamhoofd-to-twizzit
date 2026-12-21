// stamhoofd-twizzit exports Stamhoofd members to the Twizzit contact import CSV
// (template "contact_import.csv").
//
// Usage:
//
//	# Put these in a .env file next to the script (see .env.example) ...
//	STAMHOOFD_API_KEY=...        # Instellingen > Experimenten > API-keys
//	STAMHOOFD_ORG_ID=...         # the organization UUID (subdomain of <id>.api.stamhoofd.app)
//	# ... or export them in your shell (real environment variables win over .env)
//	go run ./src -out contact_import.csv
//
// With -upload the CSV is also imported into Twizzit through a headless
// browser. This needs TWIZZIT_USER and TWIZZIT_PASS (and optionally
// TWIZZIT_ORG_ID, UPDATE_LICENCE_ID, TWIZZIT_SESSION_DIR,
// PLAYWRIGHT_SCREENSHOTS_DIR, HEADLESS=0) in the .env file, plus a
// one-time browser install:
//
//	go run github.com/playwright-community/playwright-go/cmd/playwright install --with-deps chromium
//
// Dependencies: github.com/joho/godotenv (.env),
// github.com/nyaruka/phonenumbers (phone parsing) and
// github.com/playwright-community/playwright-go (-upload). Run `go mod tidy` once.
//
// File layout:
//
//	main.go     flags and the overall flow
//	flags.go    repeatable flag helpers
//	env.go      .env loading (godotenv)
//	client.go   Stamhoofd HTTP client and pagination
//	types.go    Stamhoofd API types
//	template.go Twizzit header + column-by-name row builder
//	mapping.go  value maps (gender, language, country)
//	phone.go    phone (libphonenumber) and house/bus number parsing
//	options.go  options, stats and registration helpers
//	row.go      member -> CSV row mapping
//	report.go   end-of-run summary
//	upload.go   Twizzit import through Playwright (-upload)
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // embed tz database so -tz works on any machine (incl. Windows)
)

func main() {
	// Load .env before the flags are declared, because some flag defaults
	// (e.g. -org) read from the environment. -env is pre-scanned for that reason.
	envPath := ".env"
	for i, a := range os.Args[1:] {
		switch {
		case (a == "-env" || a == "--env") && i+1 < len(os.Args)-1:
			envPath = os.Args[i+2]
		case strings.HasPrefix(a, "-env=") || strings.HasPrefix(a, "--env="):
			envPath = a[strings.Index(a, "=")+1:]
		}
	}
	if err := loadEnvFile(envPath); err != nil {
		fatal("reading %s: %v", envPath, err)
	}

	var (
		out            = flag.String("out", "contact_import.csv", "output CSV file")
		orgID          = flag.String("org", envOr("STAMHOOFD_ORG_ID", ""), "organization ID (or STAMHOOFD_ORG_ID)")
		apiKey         = flag.String("key", "", "API key (prefer the STAMHOOFD_API_KEY env var)")
		baseURL        = flag.String("base-url", "", "override API base URL (default https://<org>.api.stamhoofd.app)")
		version        = flag.String("api-version", "v398", "API version path segment")
		filter         = flag.String("filter", "", `Stamhoofd filter as JSON, e.g. '{"registrations":{"$elemMatch":{"periodId":"<id>"}}}'`)
		limit          = flag.Int("limit", 100, "members per request (100 is the maximum for organization API keys)")
		delay          = flag.Duration("delay", 1100*time.Millisecond, "pause between page requests (API limit: 1 req/s sustained)")
		dateFormat     = flag.String("date-format", "02/01/2006", "Go layout for dates (02/01/2006 = dd/mm/yyyy, 2006-01-02 = ISO)")
		tz             = flag.String("tz", "Europe/Brussels", "time zone used to turn timestamps into a calendar date")
		defaultLang    = flag.String("default-language", "nl", "language used when a member has none set (nl/fr/en)")
		parentAddr     = flag.Bool("parent-address", true, "use the first parent's address when the member has none")
		parentCont     = flag.Bool("parent-contacts", true, "also include parents' e-mail addresses and phone numbers")
		includeRRN     = flag.Bool("rrn", true, "fill Rijksregisternummer (when known); use -rrn=false to leave it empty")
		period         = flag.String("period", "", "registration period ID for the 'afdeling' columns (default: the organization's current period, if the API reports it)")
		countryFmt     = flag.String("country-format", "nl", `how "Land" is written: nl (België), en (Belgium), code (BE) or none (leave empty). Twizzit rejected "Belgium" and "BE"`)
		countryPfx     = flag.String("country-prefix", "", `prefix for calling codes in landnummer/landcode columns ("" gives 32, "+" gives +32)`)
		emailTypeM     = flag.String("email-type-member", "", `value for "E-mail n type" when the address is the member's own`)
		emailTypeP     = flag.String("email-type-parent", "", `value for "E-mail n type" when the address is a parent's`)
		mobileType     = flag.String("mobile-type", "Persoonlijk", `value for "Mobiel n type"`)
		memberFunc     = flag.String("member-function", "", `value for "Contactfunctie afdeling n" (Twizzit requires one whenever an afdeling is filled; must match a contact function in Twizzit exactly)`)
		seasonFlag     = flag.String("season", "", `value for "Chirojeugd Vlaanderen Lidmaatschap seizoen" (default: derived from today's date, e.g. 2026-2027)`)
		memStart       = flag.String("membership-start", "", `membership start date, written as-is (default: 16 September of the season, in -date-format)`)
		memEnd         = flag.String("membership-end", "", `membership end date, written as-is (default: 31 August of the season, in -date-format)`)
		socialYes      = flag.String("social-yes", "1", `"Sociaal tarief" value for members with verminderd lidgeld in Stamhoofd`)
		socialNo       = flag.String("social-no", "0", `"Sociaal tarief" value for all other members`)
		afdelingen     = flag.Bool("afdelingen", false, `also fill "Naam afdeling", "Contactfunctie afdeling" and "Datum toegevoegd aan afdeling" (off by default; needs matching afdelingen and contact functions in Twizzit)`)
		leaderGroup    = flag.String("leader-group", "Leiding", `Stamhoofd group whose members are leaders (case-insensitive)`)
		leaderType     = flag.String("leader-type", "Leiding", `"Type lidmaatschap" for members of the leader group`)
		memberType     = flag.String("member-type", "Lid", `"Type lidmaatschap" for everyone else`)
		bom            = flag.Bool("bom", false, "write a UTF-8 BOM (helps Excel recognise accents)")
		semicolon      = flag.Bool("semicolon", false, "use ; as separator instead of ,")
		sessionDir     = flag.String("session-dir", envOr("TWIZZIT_SESSION_DIR", ""), "directory for the saved Twizzit session (or TWIZZIT_SESSION_DIR)")
		screenshotsDir = flag.String("screenshots-dir", envOr("PLAYWRIGHT_SCREENSHOTS_DIR", ""), "directory for Playwright screenshots (or PLAYWRIGHT_SCREENSHOTS_DIR)")
		upload         = flag.Bool("upload", false, "after writing the CSV, upload it to Twizzit with a headless browser (needs TWIZZIT_USER / TWIZZIT_PASS)")
	)
	var skipGroups, renameGroups, groupFuncs listFlag
	flag.Var(&skipGroups, "skip-group", `Stamhoofd group to leave out of the afdeling columns, e.g. -skip-group Leiding (repeatable)`)
	flag.Var(&renameGroups, "group-map", `rename a Stamhoofd group to the afdeling name used in Twizzit, e.g. -group-map "Ribbels=Ribbels (6-8)" (repeatable)`)
	flag.Var(&groupFuncs, "group-function", `contact function for one Stamhoofd group, e.g. -group-function "Leiding=Leiding" (repeatable; others use -member-function)`)
	flag.String("env", ".env", "path to a .env file with STAMHOOFD_API_KEY / STAMHOOFD_ORG_ID (a missing file is ignored)")
	flag.Parse()

	key := *apiKey
	if key == "" {
		key = os.Getenv("STAMHOOFD_API_KEY")
	}
	if key == "" {
		fatal("missing API key: set STAMHOOFD_API_KEY")
	}
	base := *baseURL
	if base == "" {
		if *orgID == "" {
			fatal("missing organization ID: use -org or STAMHOOFD_ORG_ID")
		}
		base = fmt.Sprintf("https://%s.api.stamhoofd.app", *orgID)
	}
	base = strings.TrimRight(base, "/")

	loc, err := time.LoadLocation(*tz)
	if err != nil {
		fatal("invalid -tz: %v", err)
	}
	switch *countryFmt {
	case "code", "nl", "en", "none":
	default:
		fatal("-country-format must be nl, en, code or none")
	}
	if *filter != "" && !json.Valid([]byte(*filter)) {
		fatal("-filter is not valid JSON")
	}
	if *limit < 1 || *limit > 1000 {
		fatal("-limit must be between 1 and 1000")
	}

	c := &client{
		baseURL: base,
		apiKey:  key,
		version: *version,
		http:    &http.Client{Timeout: 60 * time.Second},
		delay:   *delay,
	}

	members, currentPeriod, err := c.fetchAllMembers(*filter, *limit)
	if err != nil {
		fatal("fetching members: %v", err)
	}

	periodID := *period
	switch {
	case periodID != "":
		fmt.Fprintf(os.Stderr, "afdeling columns: using period %s (-period)\n", periodID)
	case currentPeriod != "":
		periodID = currentPeriod
		fmt.Fprintf(os.Stderr, "afdeling columns: using the organization's current period %s\n", periodID)
	default:
		fmt.Fprintln(os.Stderr, "afdeling columns: current period unknown, using ALL active registrations (pass -period to restrict)")
	}

	opts := options{
		dateFormat:      *dateFormat,
		loc:             loc,
		defaultLanguage: strings.ToLower(*defaultLang),
		parentAddress:   *parentAddr,
		parentContacts:  *parentCont,
		includeRRN:      *includeRRN,
		countryFormat:   *countryFmt,
		countryPrefix:   *countryPfx,
		periodID:        periodID,
		emailTypeMember: *emailTypeM,
		emailTypeParent: *emailTypeP,
		mobileType:      *mobileType,
		defaultFunction: *memberFunc,
		afdelingen:      *afdelingen,
		groupRename:     pairs("group-map", renameGroups),
		leaderGroup:     *leaderGroup,
		leaderType:      *leaderType,
		memberType:      *memberType,
		socialYes:       *socialYes,
		socialNo:        *socialNo,
		groupFunction:   pairs("group-function", groupFuncs),
		skipGroups:      map[string]bool{},
	}
	for _, g := range skipGroups {
		opts.skipGroups[strings.ToLower(strings.TrimSpace(g))] = true
	}
	// Season defaults: a season runs 16 Sep - 31 Aug (matches the Twizzit export
	// "16/09/2026 - 31/08/2027, 2026-2027"). Months Sep-Dec belong to the season
	// that starts this year, Jan-Aug to the one that started last year.
	now := time.Now().In(loc)
	startYear := now.Year()
	if now.Month() < time.September {
		startYear--
	}
	opts.season = *seasonFlag
	if opts.season == "" {
		opts.season = fmt.Sprintf("%d-%d", startYear, startYear+1)
	}
	opts.membershipStart = *memStart
	if opts.membershipStart == "" {
		opts.membershipStart = time.Date(startYear, time.September, 16, 12, 0, 0, 0, loc).Format(opts.dateFormat)
	}
	opts.membershipEnd = *memEnd
	if opts.membershipEnd == "" {
		opts.membershipEnd = time.Date(startYear+1, time.August, 31, 12, 0, 0, 0, loc).Format(opts.dateFormat)
	}
	fmt.Fprintf(os.Stderr, "membership: season %s, %s - %s\n", opts.season, opts.membershipStart, opts.membershipEnd)

	st := &stats{unmappedGenders: map[string]int{}, groupCounts: map[string]int{}, membershipCounts: map[string]int{}}

	f, err := os.Create(*out)
	if err != nil {
		fatal("creating %s: %v", *out, err)
	}
	defer f.Close()
	if *bom {
		f.Write([]byte{0xEF, 0xBB, 0xBF})
	}

	w := csv.NewWriter(f)
	w.UseCRLF = true
	if *semicolon {
		w.Comma = ';'
	}
	if err := w.Write(header); err != nil {
		fatal("writing header: %v", err)
	}
	for i, m := range members {
		before := st.noAddress
		row := toRow(m, opts, st)
		if st.noAddress > before {
			st.noAddressRows = append(st.noAddressRows, i+2)
		}
		if err := w.Write(row); err != nil {
			fatal("writing row: %v", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		fatal("writing CSV: %v", err)
	}

	printSummary(st, opts, *out)

	if *upload {
		// Close explicitly so everything is on disk before the browser reads it.
		if err := f.Close(); err != nil {
			fatal("closing %s: %v", *out, err)
		}
		err := uploadToTwizzit(*out, uploadOptions{
			SessionDir:     *sessionDir,
			ScreenshotsDir: *screenshotsDir,
		})
		if err != nil {
			fatal("uploading to Twizzit: %v", err)
		}
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}
