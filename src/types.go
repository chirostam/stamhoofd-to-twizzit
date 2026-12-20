package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Stamhoofd API types (only the fields we need).

// flexTime decodes Stamhoofd dates. The API encodes dates as millisecond
// timestamps (see "createdAt" in the docs), but ISO strings are accepted too.
type flexTime struct{ time.Time }

func (t *flexTime) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == `""` {
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
			if parsed, err := time.Parse(layout, str); err == nil {
				t.Time = parsed
				return nil
			}
		}
		return fmt.Errorf("unrecognised date %q", str)
	}
	ms, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil {
			return fmt.Errorf("unrecognised date %s", s)
		}
		ms = int64(f)
	}
	t.Time = time.UnixMilli(ms)
	return nil
}

type address struct {
	Street     string `json:"street"`
	Number     string `json:"number"`
	PostalCode string `json:"postalCode"`
	City       string `json:"city"`
	Country    string `json:"country"`
}

func (a *address) empty() bool {
	return a == nil || (strings.TrimSpace(a.Street) == "" && strings.TrimSpace(a.City) == "")
}

// nameValue decodes Stamhoofd's TranslatedString: either a plain string or an
// object keyed by language. An unknown shape yields "" instead of an error so
// one odd group never aborts the whole export.
type nameValue string

func (n *nameValue) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*n = nameValue(s)
		return nil
	}
	var m map[string]string
	if json.Unmarshal(b, &m) == nil {
		for _, k := range []string{"nl", "en", "fr"} {
			if m[k] != "" {
				*n = nameValue(m[k])
				return nil
			}
		}
		for _, v := range m {
			if v != "" {
				*n = nameValue(v)
				return nil
			}
		}
	}
	return nil
}

type group struct {
	Type      string    `json:"type"`
	PeriodID  string    `json:"periodId"`
	DeletedAt *flexTime `json:"deletedAt"`
	Settings  struct {
		Name nameValue `json:"name"`
	} `json:"settings"`
}

type registration struct {
	Group         *group    `json:"group"`
	RegisteredAt  *flexTime `json:"registeredAt"`
	DeactivatedAt *flexTime `json:"deactivatedAt"`
}

type emergencyContact struct {
	Name  string  `json:"name"`
	Phone *string `json:"phone"`
	Title string  `json:"title"`
}

type parent struct {
	FirstName         string   `json:"firstName"`
	LastName          string   `json:"lastName"`
	Phone             *string  `json:"phone"`
	Email             *string  `json:"email"`
	AlternativeEmails []string `json:"alternativeEmails"`
	Address           *address `json:"address"`
}

type memberDetails struct {
	FirstName              string             `json:"firstName"`
	LastName               string             `json:"lastName"`
	Gender                 string             `json:"gender"`
	Language               *string            `json:"language"`
	BirthDay               *flexTime          `json:"birthDay"`
	Phone                  *string            `json:"phone"`
	Email                  *string            `json:"email"`
	AlternativeEmails      []string           `json:"alternativeEmails"`
	Address                *address           `json:"address"`
	Parents                []parent           `json:"parents"`
	EmergencyContacts      []emergencyContact `json:"emergencyContacts"`
	NationalRegisterNumber json.RawMessage    `json:"nationalRegisterNumber"` // string, null, or an "opt-out" marker
	FinancialSupport       *struct {
		Value bool `json:"value"`
	} `json:"requiresFinancialSupport"` // "verminderd lidgeld" -> Sociaal tarief
}

type member struct {
	ID            string         `json:"id"`
	Details       memberDetails  `json:"details"`
	Registrations []registration `json:"registrations"`
}

// nextPage mirrors the "next" object of a paginated response. The values are
// kept raw because the API returns filter/pageFilter as JSON-in-a-string.
type nextPage struct {
	Filter     json.RawMessage `json:"filter"`
	PageFilter json.RawMessage `json:"pageFilter"`
	Sort       json.RawMessage `json:"sort"`
	Search     json.RawMessage `json:"search"`
	Limit      int             `json:"limit"`
}

type pageResponse struct {
	Results json.RawMessage `json:"results"`
	Next    *nextPage       `json:"next"`
}
