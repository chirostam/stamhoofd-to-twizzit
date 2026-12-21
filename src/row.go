package main

import (
	"strconv"
	"strings"
)

type email struct {
	addr   string
	parent bool
}

// toRow maps one Stamhoofd member to one Twizzit CSV row.
func toRow(m member, o options, st *stats) []string {
	d := m.Details
	row := newRow()

	row.set("Naam", strings.TrimSpace(d.LastName))
	row.set("Voornaam", strings.TrimSpace(d.FirstName))

	// Language
	lang := strings.ToLower(deref(d.Language))
	if lang == "" {
		lang = o.defaultLanguage
	}
	if mapped, ok := languageMap[lang]; ok {
		row.set("Taal", mapped)
	} else {
		row.set("Taal", lang)
	}

	// Gender
	if g, ok := genderMap[d.Gender]; ok {
		row.set("Geslacht", g)
	} else if d.Gender != "" {
		row.set("Geslacht", d.Gender)
		st.unmappedGenders[d.Gender]++
	}

	// Birth date
	if d.BirthDay != nil && !d.BirthDay.IsZero() {
		row.set("Geboortedatum", d.BirthDay.In(o.loc).Format(o.dateFormat))
	} else {
		st.noBirthDate++
	}

	// Address (member first; minors often only have it on a parent)
	addr := d.Address
	if addr.empty() && o.parentAddress {
		for i := range d.Parents {
			if !d.Parents[i].Address.empty() {
				addr = d.Parents[i].Address
				break
			}
		}
	}
	if addr.empty() {
		st.noAddress++
	} else {
		house, bus := splitNumber(addr.Number)
		row.set("Straat", strings.TrimSpace(addr.Street))
		row.set("Huisnummer", house)
		row.set("Busnummer", bus)
		row.set("Postcode", strings.TrimSpace(addr.PostalCode))
		row.set("Gemeente", strings.TrimSpace(addr.City))
		row.set("Land", o.country(addr.Country))
	}

	if o.includeRRN {
		row.set("Rijksregisternummer", nationalNumber(d.NationalRegisterNumber))
	}

	// E-mails: member, member alternatives, then parents (case-insensitive de-dupe).
	var emails []email
	seenMail := map[string]bool{}
	addMail := func(a string, parent bool) {
		a = strings.TrimSpace(a)
		k := strings.ToLower(a)
		if a == "" || seenMail[k] {
			return
		}
		seenMail[k] = true
		emails = append(emails, email{a, parent})
	}
	addMail(deref(d.Email), false)
	for _, e := range d.AlternativeEmails {
		addMail(e, false)
	}
	if o.parentContacts {
		for _, p := range d.Parents {
			addMail(deref(p.Email), true)
		}
		for _, p := range d.Parents {
			for _, e := range p.AlternativeEmails {
				addMail(e, true)
			}
		}
	}
	for i, e := range emails {
		if i >= 3 {
			st.droppedEmails++
			continue
		}
		n := strconv.Itoa(i + 1)
		row.set("E-mail "+n, e.addr)
		if e.parent {
			row.set("E-mail "+n+" type", o.emailTypeParent)
		} else {
			row.set("E-mail "+n+" type", o.emailTypeMember)
		}
	}

	// Phones: member, then parents. Mobiles go to "Mobiel 1-3", the first
	// landline to "Telefoon". Everything is digits only.
	var mobiles, landlines []phone
	seenPhone := map[string]bool{}
	addPhone := func(raw string) {
		p, ok := parsePhone(raw)
		if !ok || seenPhone[p.key()] {
			return
		}
		seenPhone[p.key()] = true
		if p.isMobile() {
			mobiles = append(mobiles, p)
		} else {
			landlines = append(landlines, p)
		}
	}
	addPhone(deref(d.Phone))
	if o.parentContacts {
		for _, p := range d.Parents {
			addPhone(deref(p.Phone))
		}
	}
	for i, p := range mobiles {
		if i >= 3 {
			st.droppedMobiles++
			continue
		}
		n := strconv.Itoa(i + 1)
		row.set("Mobiel "+n+" type", o.mobileType)
		row.set("Mobiel "+n+" landnummer", o.landnummer(p))
		row.set("Mobiel "+n, p.Number)
	}
	if len(landlines) > 0 {
		row.set("Telefoon", landlines[0].Number)
		st.droppedLandlines += len(landlines) - 1
	}

	// Emergency contact: the first one with a name.
	for _, ec := range d.EmergencyContacts {
		if strings.TrimSpace(ec.Name) == "" {
			continue
		}
		row.set("Noodcontact Naam", strings.TrimSpace(ec.Name))
		if p, ok := parsePhone(deref(ec.Phone)); ok {
			row.set("Noodcontact Telefoonnummer landcode", o.landnummer(p))
			row.set("Noodcontact Telefoonnummer", p.Number)
		}
		break
	}

	if o.afdelingen {
		setAfdelingen(row, m, o, st)
	}
	setMembership(row, m, o, st)

	st.members++
	return row
}

// setAfdelingen fills the optional "afdeling" columns: active registrations of
// this period (max 3), after applying the skip / rename / contact-function rules.
func setAfdelingen(row rowBuilder, m member, o options, st *stats) {
	type afdeling struct{ name, function, date string }
	var afd []afdeling
	for _, r := range activeRegistrations(m.Registrations, o.periodID) {
		orig := strings.TrimSpace(string(r.Group.Settings.Name))
		key := strings.ToLower(orig)
		if o.skipGroups[key] {
			continue
		}
		name := orig
		if v, ok := o.groupRename[key]; ok {
			name = v
		}
		fn := o.defaultFunction
		if v, ok := o.groupFunction[key]; ok {
			fn = v
		}
		afd = append(afd, afdeling{name, fn, r.RegisteredAt.In(o.loc).Format(o.dateFormat)})
	}
	if len(afd) == 0 {
		st.noGroup++
	}
	for i, a := range afd {
		if i >= 3 {
			st.droppedGroups++
			continue
		}
		n := strconv.Itoa(i + 1)
		row.set("Naam afdeling "+n, a.name)
		row.set("Contactfunctie afdeling "+n, a.function)
		row.set("Datum toegevoegd aan afdeling "+n, a.date)
		st.groupCounts[a.name]++
	}
}

// setMembership fills the Chirojeugd Vlaanderen membership columns. Type:
// "Leiding" when the member has an active registration in the leader group
// (-leader-group), "Lid" otherwise. -skip-group / -group-map only affect the
// optional afdeling columns.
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
