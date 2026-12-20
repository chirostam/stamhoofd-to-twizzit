package main

import "strings"

// templateHeader is the header row of the Twizzit template, copied 1:1.
// Columns are addressed by NAME (see rowBuilder.set), so there are no index
// constants to keep in sync: if Twizzit changes the template, update this line.
const templateHeader = "Naam,Voornaam,Taal,Geslacht,Geboortedatum,Straat,Huisnummer,Busnummer,Postcode,Gemeente,Land,Nationaliteit,E-mail 1 type,E-mail 1,E-mail 2 type,E-mail 2,E-mail 3 type,E-mail 3,Mobiel 1 type,Mobiel 1 landnummer,Mobiel 1,Mobiel 2 type,Mobiel 2 landnummer,Mobiel 2,Mobiel 3 type,Mobiel 3 landnummer,Mobiel 3,Telefooncode,Telefoon,Rijksregisternummer,Chiroleeftijd,Leiding (van de huidige afdeling),Vegetarisch,Halal,Ander,Snel moe,Zwemmen,Sociale media,Website,Stamblad,Flyers of affiches,Noodcontact Naam,Noodcontact Telefoonnummer target,Noodcontact Telefoonnummer landcode,Noodcontact Telefoonnummer,Huisarts Naam,Huisarts Telefoonnummer target,Huisarts Telefoonnummer landcode,Huisarts Telefoonnummer,Info,Vroeger,Tetanus,Geneesmiddelen,Naam afdeling 1,Naam afdeling 2,Naam afdeling 3,Contactfunctie afdeling 1,Contactfunctie afdeling 2,Contactfunctie afdeling 3,Datum toegevoegd aan afdeling 1,Datum toegevoegd aan afdeling 2,Datum toegevoegd aan afdeling 3,Type lidmaatschap,Lidmaatschap startdatum,Lidmaatschap einddatum,Lidmaatschap seizoen,Chirojeugd Vlaanderen Type lidmaatschap,Chirojeugd Vlaanderen Lidmaatschap startdatum,Chirojeugd Vlaanderen Lidmaatschap einddatum,Chirojeugd Vlaanderen Lidmaatschap seizoen,Chirojeugd Vlaanderen Sociaal tarief,Chirojeugd Vlaanderen Extra verzekering loonverlies,Familie contact functie,Naam bedrijf,Bedrijfscontact functie"

var (
	header   = strings.Split(templateHeader, ",")
	colIndex = func() map[string]int {
		m := make(map[string]int, len(header))
		for i, name := range header {
			if _, dup := m[name]; dup {
				panic("duplicate column in template: " + name)
			}
			m[name] = i
		}
		return m
	}()
)

// rowBuilder is one CSV row, filled by column name.
type rowBuilder []string

func newRow() rowBuilder { return make(rowBuilder, len(header)) }

func (r rowBuilder) set(column, value string) {
	i, ok := colIndex[column]
	if !ok {
		panic("unknown column: " + column) // programming error, caught by the first run
	}
	r[i] = value
}
