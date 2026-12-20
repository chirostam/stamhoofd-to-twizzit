package main

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

type options struct {
	dateFormat      string
	loc             *time.Location
	defaultLanguage string
	parentAddress   bool
	parentContacts  bool
	includeRRN      bool
	countryFormat   string // "Land" as "code" (BE), "nl" (België) or "en" (Belgium)
	countryPrefix   string // prepended to the calling code in "landnummer"/"landcode" columns
	periodID        string // only registrations of this period become "afdeling"
	emailTypeMember string
	emailTypeParent string
	mobileType      string

	// Afdeling mapping (Stamhoofd group names -> what Twizzit knows). Keys are lower-case.
	skipGroups      map[string]bool
	groupRename     map[string]string
	groupFunction   map[string]string
	defaultFunction string
	afdelingen      bool // fill the "afdeling" columns (off by default)

	// Chirojeugd Vlaanderen membership columns
	leaderGroup     string // Stamhoofd group whose members are leaders
	leaderType      string // membership type written for leaders
	memberType      string // membership type written for everyone else
	season          string // "2026-2027"
	membershipStart string // already formatted with -date-format
	membershipEnd   string
	socialYes       string
	socialNo        string
}

type stats struct {
	members          int
	droppedEmails    int
	droppedMobiles   int
	droppedLandlines int
	droppedGroups    int
	noBirthDate      int
	noAddress        int
	noGroup          int
	noAddressRows    []int          // CSV row numbers (header = row 1)
	groupCounts      map[string]int // afdeling name as written -> members
	membershipCounts map[string]int // CJV membership type as written -> members
	noMembership     int            // members without an active registration (no CJV membership written)
	socialRate       int
	unmappedGenders  map[string]int
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// nationalNumber returns the national register number when it is a real one.
// The API may return null, or a marker string/object when the member opted out.
func nationalNumber(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	if len(nonDigits.ReplaceAllString(s, "")) != 11 {
		return ""
	}
	return strings.TrimSpace(s)
}

func (o options) landnummer(p phone) string {
	if p.CC == "" {
		return ""
	}
	return o.countryPrefix + p.CC
}

func (o options) country(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		code = "BE"
	}
	var names map[string]string
	switch o.countryFormat {
	case "none":
		return ""
	case "nl":
		names = countryNamesNL
	case "en":
		names = countryNamesEN
	default:
		return code
	}
	if n, ok := names[code]; ok {
		return n
	}
	return code
}

// activeRegistrations returns the member's current "afdelingen": registered,
// not deactivated, membership groups (no waiting lists / events), not deleted,
// and in the current period when known. Oldest registration first.
func activeRegistrations(regs []registration, periodID string) []registration {
	var out []registration
	for _, r := range regs {
		g := r.Group
		if g == nil || r.RegisteredAt == nil || r.RegisteredAt.IsZero() {
			continue
		}
		if r.DeactivatedAt != nil && !r.DeactivatedAt.IsZero() {
			continue
		}
		if g.DeletedAt != nil && !g.DeletedAt.IsZero() {
			continue
		}
		if g.Type != "" && g.Type != "Membership" {
			continue
		}
		if periodID != "" && g.PeriodID != periodID {
			continue
		}
		if strings.TrimSpace(string(g.Settings.Name)) == "" {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].RegisteredAt.Before(out[j].RegisteredAt.Time)
	})
	return out
}
