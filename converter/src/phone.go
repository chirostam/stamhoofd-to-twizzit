package main

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/nyaruka/phonenumbers"
)

// Address-number and phone-number parsing.

var busRe = regexp.MustCompile(`(?i)^(.*?)\s*(?:\b(?:bus|bte|box)\b\.?|/)\s*(.+)$`)

// splitNumber splits Stamhoofd's single "number" field into huisnummer and
// busnummer: "12 bus 3" -> ("12","3"), "12/3" -> ("12","3"), "12A" -> ("12A","").
func splitNumber(n string) (house, bus string) {
	n = strings.TrimSpace(n)
	if m := busRe.FindStringSubmatch(n); m != nil && strings.TrimSpace(m[1]) != "" {
		return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
	}
	return n, ""
}

var nonDigits = regexp.MustCompile(`\D+`)

// phone is a number split into calling code and national number, both digits only.
type phone struct {
	CC     string // "32", "31", ...
	Number string // Belgian: local format with leading 0 (0470123456)
	mobile bool
}

// parsePhone parses any notation (numbers without a country code are assumed
// to be Belgian) using libphonenumber and splits off the calling code.
// Belgian numbers end up in local format (04xxxxxxxx):
//
//	+32 470 12 34 56 | 0032470123456 | 0470/12.34.56 | 470123456 -> {32, 0470123456}
//	+31 6 12345678                                               -> {31, 612345678}
//
// Numbers libphonenumber cannot parse or considers impossible are rejected.
func parsePhone(s string) (phone, bool) {
	n, err := phonenumbers.Parse(strings.TrimSpace(s), "BE")
	if err != nil || !phonenumbers.IsPossibleNumber(n) {
		return phone{}, false
	}
	cc := strconv.Itoa(int(n.GetCountryCode()))
	nat := phonenumbers.GetNationalSignificantNumber(n)
	t := phonenumbers.GetNumberType(n)

	p := phone{CC: cc, Number: nat}
	if cc == "32" {
		p.Number = "0" + nat // Twizzit wants Belgian numbers in local format
		p.mobile = t == phonenumbers.MOBILE
	} else {
		p.mobile = t != phonenumbers.FIXED_LINE // foreign numbers count as mobile unless clearly landlines
	}
	return p, true
}

// isMobile reports whether the number goes into a "Mobiel" column (as opposed
// to the single "Telefoon" column).
func (p phone) isMobile() bool { return p.mobile }

func (p phone) key() string { return p.CC + "/" + p.Number }
