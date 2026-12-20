package main

// Value mapping. The template only contains headers, so the exact values
// Twizzit accepts are a best guess: adjust here (or via flags) if the import
// complains.

var genderMap = map[string]string{
	"Male":   "M",
	"Female": "V",
	"Other":  "X",
}

var languageMap = map[string]string{
	"nl": "nl", // lowercase, as in a real Twizzit export
	"fr": "fr",
	"en": "en",
}

// Country names for -country-format nl / en. Twizzit's import rejected both
// "Belgium" and the ISO code "BE", so the Dutch name is the default.
var countryNamesNL = map[string]string{
	"BE": "België", "NL": "Nederland", "FR": "Frankrijk",
	"DE": "Duitsland", "LU": "Luxemburg", "GB": "Verenigd Koninkrijk",
}

var countryNamesEN = map[string]string{
	"BE": "Belgium", "NL": "Netherlands", "FR": "France",
	"DE": "Germany", "LU": "Luxembourg", "GB": "United Kingdom",
}
