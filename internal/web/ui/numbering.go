package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Number ranges, configuration versions and country packs, read only
// (batch 123, lane numbering; ADR-0004, ADR-0048, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Numbering.
// The ranges' views are in numbering_ranges.go, the versions' and the
// custom fields' in numbering_versions.go, the packs' in
// numbering_packs.go. Nothing here changes anything: a range or a
// version changes through a change request, and a pack is not applied
// from these pages.

// NumberRangesPath is the number ranges' list, ConfigVersionsPath the
// configuration versions', CountryPacksPath the country packs'.
const (
	NumberRangesPath   = "/number-ranges"
	ConfigVersionsPath = "/config-versions"
	CountryPacksPath   = "/country-packs"
	// CustomFieldsPath is the start of an entity's custom fields' page.
	CustomFieldsPath = "/custom-fields"
)

// ConfigVersionPath is a configuration version's page.
func ConfigVersionPath(id string) string { return ConfigVersionsPath + "/" + id }

// NumberRangePath is a number range's page.
func NumberRangePath(id string) string { return NumberRangesPath + "/" + id }

// CustomFieldsOf is an entity's custom fields (getSchema).
func CustomFieldsOf(entity string) string { return CustomFieldsPath + "/" + url.PathEscape(entity) }

// CountryPackPath is a released country pack's page, by its country and
// version.
func CountryPackPath(country, version string) string {
	return CountryPacksPath + "/" + url.PathEscape(country) + "/" + url.PathEscape(version)
}

// NumberRangesFor is the number ranges' list with the query.
func NumberRangesFor(q url.Values) string { return listPath(NumberRangesPath, q) }

// ConfigVersionsFor is the configuration versions' list with the query.
func ConfigVersionsFor(q url.Values) string { return listPath(ConfigVersionsPath, q) }

// CountryPacksFor is the country packs' list with the query.
func CountryPacksFor(q url.Values) string { return listPath(CountryPacksPath, q) }

// The lane's query names besides FieldCompany, FieldYear, FieldNumber and
// FieldPage: a range's document type, a version's state, a pack's
// country, and a version's section and the first of its settings shown.
const (
	FieldNumberingDocType = "document_type"
	FieldNumberingActive  = "active"
	FieldNumberingCountry = "country"
	FieldNumberingSection = "section"
	FieldNumberingAt      = "at"
)

// The states the versions' list chooses between (FieldNumberingActive).
const (
	NumberingActive   = "true"
	NumberingInactive = "false"
)

// The states of a number range, as its numbers tell them.
const (
	NumberingUnused    = "unused"
	NumberingInUse     = "in_use"
	NumberingExhausted = "exhausted"
)

// NumberingRangeRow is a number range: its company's code, document type,
// fiscal year, prefix, interval and next number, whether it is gapless,
// and its state (NumberingUnused, NumberingInUse, NumberingExhausted).
type NumberingRangeRow struct {
	Path, Company, DocType, Prefix string
	Year                           int32
	First, Last, Next              int64
	Gapless                        bool
	State                          string
}

// NumberingRangeList is a page of number ranges with its filters: what
// was chosen or typed, what is wrong with a typed one, and the API's
// refusal.
type NumberingRangeList struct {
	Companies               []Option
	Years                   Lookup // the fiscal years the filter offers
	Types                   Lookup // the document types number ranges exist for, the company's where one is chosen
	DocType, Year           string
	DocTypeError, YearError i18n.Key
	Invalid                 bool
	Rows                    []NumberingRangeRow
	More                    string
	Refusal                 *Refusal
}

// NumberingRangePage is one number range with its company's name, its
// version and when and by whom it was set up and last changed; Changes is
// the change requests' list and CompanyLink the company's page, each for
// a person who reads them.
type NumberingRangePage struct {
	Row                  NumberingRangeRow
	CompanyName          string
	Version              int32
	Created, Updated     time.Time
	CreatedBy            Name
	Changes, CompanyLink string
}

// NumberingVersionRow is a configuration version: its number, how it
// came about, whether it is the active one, when and by whom it was
// activated, and the change request behind it for a person who reads
// them.
type NumberingVersionRow struct {
	Path        string
	Number      int32
	Source      Label
	Active      bool
	ActivatedAt time.Time
	ActivatedBy Name
	Change      string
}

// NumberingVersionList is a page of configuration versions with its
// filters.
type NumberingVersionList struct {
	Number, Active string
	NumberError    i18n.Key
	Invalid        bool
	Rows           []NumberingVersionRow
	More           string
	Refusal        *Refusal
}

// NumberingSection is one section of a configuration document: its name,
// how many settings it holds and the address that shows them.
type NumberingSection struct {
	Name     string
	Settings int
	Path     string
	Current  bool
}

// NumberingSetting is one setting of a section: where it is in the
// document and its value as the document writes it.
type NumberingSetting struct{ Path, Value string }

// NumberingCustomLink is an entity whose custom fields the person may
// read, and the address of its page.
type NumberingCustomLink struct{ Entity, Path string }

// NumberingVersionPage is a configuration version: its row, the version
// it restores, its document's sections, the chosen section's settings
// from At (counted from 0) of Total with the pages before and after, and
// the entities whose custom fields the active version declares.
type NumberingVersionPage struct {
	Row          NumberingVersionRow
	RestoredFrom int32
	Restored     string
	Sections     []NumberingSection
	Section      string
	Settings     []NumberingSetting
	At, Total    int
	Prev, Next   string
	Custom       []NumberingCustomLink
}

// NumberingField is a custom field as its schema declares it: its name,
// title and description, its type and format, whether it is required,
// its privacy class, what it names (a cost object field) and its limits.
type NumberingField struct {
	Name, Title, Description, Type, Format string
	Required                               bool
	PII, CostObject                        string
	MaxLength                              int
	Minimum, Maximum                       string
	Enum                                   []string
}

// NumberingCustomPage is an entity's custom field schema in the active
// configuration version, which Versions lists.
type NumberingCustomPage struct {
	Entity        string
	Version       int32
	ConfigVersion int32
	Versions      string
	Fields        []NumberingField
}

// NumberingPackRow is a released country pack.
type NumberingPackRow struct {
	Path, Country, Version, Name string
	ValidFrom                    time.Time
	SignedOff                    bool
}

// NumberingPackList is a page of country packs with the country chosen.
type NumberingPackList struct {
	Country      string
	Countries    Lookup // the countries the filter offers
	CountryError i18n.Key
	Invalid      bool
	Rows         []NumberingPackRow
	More         string
	Refusal      *Refusal
}

// NumberingSource is a legal source a pack rests on.
type NumberingSource struct{ Title, URL, Retrieved string }

// NumberingRetention is a retention period a pack suggests.
type NumberingRetention struct {
	Kind   string
	Years  int32
	Source string
}

// NumberingContents are how many settings of each kind a pack has.
type NumberingContents struct {
	Accounts, TaxCodes, Holidays, NumberRanges, PaymentTerms, RetentionRules int32
}

// NumberingPackPage is one released country pack: its row, its hash, who
// signed it off and when, what it holds, the sources it rests on and the
// retention periods it suggests.
type NumberingPackPage struct {
	Row                NumberingPackRow
	Hash               string
	Specialist, Signed string
	Contents           NumberingContents
	Sources            []NumberingSource
	Retention          []NumberingRetention
}
