package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// numberingComponents are the lane numbering's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every branch.
func numberingComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"NumberRanges":            NumberRanges(signedIn(), numberingRangeList()),
		"ranges invalid":          NumberRanges(signedIn(), NumberingRangeList{Invalid: true, DocTypeError: i18n.NumberingDocTypeInvalid}),
		"ranges refused":          NumberRanges(signedIn(), NumberingRangeList{Refusal: &r}),
		"ranges picked":           NumberRanges(signedIn(), laRangesPicked()),
		"packs picked":            CountryPacks(signedIn(), NumberingPackList{Country: "AE", Countries: laCountries}),
		"NumberRange":             NumberRange(signedIn(), numberingRangePage(true)),
		"range plain":             NumberRange(signedIn(), numberingRangePage(false)),
		"ConfigVersions":          ConfigVersions(signedIn(), numberingVersionList()),
		"versions invalid":        ConfigVersions(signedIn(), NumberingVersionList{Invalid: true, Active: NumberingInactive}),
		"versions refused":        ConfigVersions(signedIn(), NumberingVersionList{Refusal: &r}),
		"ConfigVersion":           ConfigVersion(signedIn(), numberingVersionPage(true)),
		"version plain":           ConfigVersion(signedIn(), numberingVersionPage(false)),
		"CustomFields":            CustomFields(signedIn(), numberingCustomPage()),
		"CountryPacks":            CountryPacks(signedIn(), NumberingPackList{Country: "AE", Rows: []NumberingPackRow{numberingPackRow(true), numberingPackRow(false)}}),
		"packs invalid":           CountryPacks(signedIn(), NumberingPackList{Country: "A1", Invalid: true, CountryError: i18n.NumberingCountryInvalid}),
		"packs refused":           CountryPacks(signedIn(), NumberingPackList{Refusal: &r}),
		"CountryPack":             CountryPack(signedIn(), numberingPackPage(true)),
		"pack without a sign-off": CountryPack(signedIn(), numberingPackPage(false)),
	}
}

func numberingAt() time.Time { return time.Date(2026, 10, 9, 14, 3, 11, 0, time.UTC) }

// numberingRangeList is a range of each state, the companies offered.
func numberingRangeList() NumberingRangeList {
	row := func(state string, gapless bool) NumberingRangeRow {
		return NumberingRangeRow{Path: NumberRangePath("r"), Company: "2000", DocType: "supplier_invoice", Prefix: "51", Year: 2026, First: 5100000000,
			Last: 5199999999, Next: 5100000042, Gapless: gapless, State: state}
	}
	return NumberingRangeList{Companies: []Option{{Value: "c", Text: "2000 Acme GmbH", Selected: true}}, DocType: "supplier_invoice", Year: "2026",
		Rows: []NumberingRangeRow{row(NumberingUnused, true), row(NumberingInUse, false), row(NumberingExhausted, true)}, More: "/number-ranges?page=t2"}
}

// numberingRangePage is a range with its company named and linked and the
// change requests' way, or with neither.
func numberingRangePage(full bool) NumberingRangePage {
	rp := NumberingRangePage{Row: numberingRangeList().Rows[1], Version: 3, Created: numberingAt(), Updated: numberingAt(), CreatedBy: Name{Text: "Priya"}}
	if full {
		rp.CompanyName, rp.CompanyLink, rp.Changes = "Acme GmbH", CompanyPath("c"), ChangeRequestsPath
	}
	return rp
}

// numberingVersionList is the active version from a change request and an
// older one of a source the workspace does not know.
func numberingVersionList() NumberingVersionList {
	return NumberingVersionList{Number: "2", Active: NumberingActive, NumberError: i18n.NumberingVersionNumberInvalid, More: "/config-versions?page=t2",
		Rows: []NumberingVersionRow{
			{Path: ConfigVersionPath("v2"), Number: 2, Source: Label{Key: i18n.NumberingSourceChange}, Active: true, ActivatedAt: numberingAt(),
				ActivatedBy: Name{Text: "Priya"}, Change: ChangeRequestPath("cr")},
			{Path: ConfigVersionPath("v1"), Number: 1, Source: Label{Raw: "imported"}, ActivatedAt: numberingAt(), ActivatedBy: Name{Text: "Ben"}},
		}}
}

// numberingVersionPage is a version restored from another with a section
// chosen, its settings paged, and custom fields declared; or a version
// without any of it.
func numberingVersionPage(full bool) NumberingVersionPage {
	vp := NumberingVersionPage{Row: numberingVersionList().Rows[1]}
	if !full {
		return vp
	}
	vp.Row = numberingVersionList().Rows[0]
	vp.RestoredFrom, vp.Restored = 1, ConfigVersionsFor(nil)
	vp.Sections = []NumberingSection{{Name: "companies", Settings: 30, Path: "/config-versions/v2?section=companies", Current: true},
		{Name: "tenant", Settings: 1, Path: "/config-versions/v2?section=tenant"}}
	vp.Section, vp.At, vp.Total = "companies", 25, 30
	vp.Settings = []NumberingSetting{{Path: "companies[0].code", Value: "2000"}, {Path: "companies[0].tax_rate", Value: "0.05"}}
	vp.Prev, vp.Next = "/config-versions/v2?section=companies&at=0", "/config-versions/v2?section=companies&at=50"
	vp.Custom = []NumberingCustomLink{{Entity: "purchase_order", Path: CustomFieldsOf("purchase_order")}}
	return vp
}

// numberingCustomPage is a field of every kind of limit, one with a title
// alone, one with a title and a description, and one with neither.
func numberingCustomPage() NumberingCustomPage {
	return NumberingCustomPage{Entity: "purchase_order", Version: 2, ConfigVersion: 4, Versions: ConfigVersionsFor(nil), Fields: []NumberingField{
		{Name: "budget_code", Title: "Budget code", Description: "As finance gives it", Type: "string", MaxLength: 20, Required: true, PII: "none"},
		{Name: "contact", Title: "Contact", Type: "string", Format: "email", PII: "personal"},
		{Name: "cost_center", Type: "string", Format: "cost_object", CostObject: "cost_center", PII: "sensitive"},
		{Name: "priority", Type: "integer", Minimum: "1", Maximum: "5", Enum: []string{"1", "5"}, PII: "unknown_class"},
		{Name: "note", Type: "string"},
	}}
}

// numberingPackRow is a pack signed off or not.
func numberingPackRow(signed bool) NumberingPackRow {
	return NumberingPackRow{Path: CountryPackPath("AE", "2026.6"), Country: "AE", Version: "2026.6", Name: "United Arab Emirates",
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), SignedOff: signed}
}

// numberingPackPage is a pack with its sign-off, a source and a period, or
// one without any.
func numberingPackPage(signed bool) NumberingPackPage {
	pp := NumberingPackPage{Row: numberingPackRow(signed), Hash: "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
		Contents: NumberingContents{Accounts: 42, TaxCodes: 6, Holidays: 11, NumberRanges: 4, PaymentTerms: 3, RetentionRules: 1}}
	if signed {
		pp.Specialist, pp.Signed = "A. Specialist", "2026-11-09"
		pp.Sources = []NumberingSource{{Title: "Federal Decree-Law No. 8 of 2017", URL: "https://example.invalid/vat", Retrieved: "2026-09-01"}}
		pp.Retention = []NumberingRetention{{Kind: "journal_entry", Years: 5, Source: "Article 78"}}
	}
	return pp
}
