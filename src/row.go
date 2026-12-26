package main

import "strings"

// toRow maps one Stamhoofd member to one Twizzit CSV row. Only the name,
// birth date, membership and language (required by Twizzit) are transferred;
// all other columns stay empty.
func toRow(m member, o options, st *stats) []string {
	d := m.Details
	row := newRow()

	row.set("Naam", strings.TrimSpace(d.LastName))
	row.set("Voornaam", strings.TrimSpace(d.FirstName))

	// Language: Twizzit requires one of nl, fr or en.
	lang, ok := languageMap[strings.ToLower(deref(d.Language))]
	if !ok {
		lang = languageMap[o.defaultLanguage]
	}
	if lang == "" {
		lang = "nl"
	}
	row.set("Taal", lang)

	// Birth date
	if d.BirthDay != nil && !d.BirthDay.IsZero() {
		row.set("Geboortedatum", d.BirthDay.In(o.loc).Format(o.dateFormat))
	} else {
		st.noBirthDate++
	}

	setMembership(row, m, o, st)

	st.members++
	return row
}

// setMembership fills the Chirojeugd Vlaanderen membership columns. Type:
// "Leiding" when the member has an active registration in the leader group
// (-leader-group), "Lid" otherwise.
func setMembership(row rowBuilder, m member, o options, st *stats) {
	regs := activeRegistrations(m.Registrations, o.periodID)
	if len(regs) == 0 {
		st.noMembership++
		return
	}
	typ := o.memberType
	for _, r := range regs {
		if strings.EqualFold(strings.TrimSpace(string(r.Group.Settings.Name)), strings.TrimSpace(o.leaderGroup)) {
			typ = o.leaderType
			break
		}
	}
	row.set("Chirojeugd Vlaanderen Type lidmaatschap", typ)
	row.set("Chirojeugd Vlaanderen Lidmaatschap startdatum", o.membershipStart)
	row.set("Chirojeugd Vlaanderen Lidmaatschap einddatum", o.membershipEnd)
	row.set("Chirojeugd Vlaanderen Lidmaatschap seizoen", o.season)
	if m.Details.FinancialSupport != nil && m.Details.FinancialSupport.Value {
		row.set("Chirojeugd Vlaanderen Sociaal tarief", o.socialYes)
		st.socialRate++
	} else {
		row.set("Chirojeugd Vlaanderen Sociaal tarief", o.socialNo)
	}
	st.membershipCounts[typ]++
}
