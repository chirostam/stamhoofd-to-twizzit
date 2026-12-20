package main

import (
	"fmt"
	"os"
	"sort"
)

// printSummary writes the end-of-run statistics and warnings to stderr.
func printSummary(st *stats, opts options, out string) {
	fmt.Fprintf(os.Stderr, "\nWrote %d members to %s\n", st.members, out)
	warn := func(n int, msg string) {
		if n > 0 {
			fmt.Fprintf(os.Stderr, "  warning: %d %s\n", n, msg)
		}
	}
	warn(st.noBirthDate, "members without birth date")
	warn(st.noAddress, "members without address")
	if n := len(st.noAddressRows); n > 0 {
		shown := st.noAddressRows
		if n > 20 {
			shown = shown[:20]
		}
		fmt.Fprintf(os.Stderr, "    rows without address (CSV row numbers): %v", shown)
		if n > 20 {
			fmt.Fprintf(os.Stderr, " ... and %d more", n-20)
		}
		fmt.Fprintln(os.Stderr)
	}
	if len(st.membershipCounts) > 0 {
		names := sortedKeys(st.membershipCounts)
		fmt.Fprintln(os.Stderr, "  membership types written (each must exist in Twizzit):")
		for _, g := range names {
			fmt.Fprintf(os.Stderr, "    %-30s %d members\n", g, st.membershipCounts[g])
		}
		fmt.Fprintf(os.Stderr, "  sociaal tarief: %d of %d memberships\n", st.socialRate, st.members-st.noMembership)
	}
	warn(st.noMembership, "members without an active registration (no Chirojeugd Vlaanderen membership written)")
	if len(st.groupCounts) > 0 {
		names := sortedKeys(st.groupCounts)
		fmt.Fprintln(os.Stderr, "  afdeling names written (each must exist in Twizzit for the current season):")
		for _, g := range names {
			fmt.Fprintf(os.Stderr, "    %-30s %d members\n", g, st.groupCounts[g])
		}
	}
	if opts.defaultFunction == "" && len(opts.groupFunction) == 0 && len(st.groupCounts) > 0 {
		fmt.Fprintln(os.Stderr, "  warning: no contact function set (-member-function / -group-function); Twizzit rejects an afdeling without one")
	}
	warn(st.noGroup, "members without an active registration (empty afdeling columns)")
	warn(st.droppedGroups, "registrations did not fit in the 3 afdeling columns")
	warn(st.droppedEmails, "e-mail addresses did not fit in the 3 e-mail columns")
	warn(st.droppedMobiles, "mobile numbers did not fit in the 3 mobile columns")
	warn(st.droppedLandlines, "extra landline numbers dropped (only one Telefoon column)")
	for g, n := range st.unmappedGenders {
		fmt.Fprintf(os.Stderr, "  warning: %d members with unmapped gender %q (edit genderMap)\n", n, g)
	}
}

func sortedKeys(m map[string]int) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
