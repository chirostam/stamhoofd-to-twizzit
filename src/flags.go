package main

import "strings"

// listFlag is a repeatable string flag: -skip-group A -skip-group B.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ", ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// pairs parses "Stamhoofd name=Twizzit value" entries into a map keyed by the
// lower-cased Stamhoofd name.
func pairs(flagName string, list listFlag) map[string]string {
	m := map[string]string{}
	for _, e := range list {
		k, v, ok := strings.Cut(e, "=")
		if !ok || strings.TrimSpace(k) == "" {
			fatal("-%s: expected \"Stamhoofd name=Twizzit value\", got %q", flagName, e)
		}
		m[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	return m
}
