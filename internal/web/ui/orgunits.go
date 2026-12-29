package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Org units and the companies' writes (batch 123, lane orgunits; ADR-0003,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with OrgUnit. The companies' list and page stay Finance's
// (accounts_companies.go, CompaniesPath, CompanyPath); this lane adds the
// forms that create and edit a company there and the decisions on its
// page.

// OrgUnitsPath is the org units' list, NewOrgUnitPath the form of a new
// one, NewCompanyPath the form of a new company.
const (
	OrgUnitsPath   = "/org-units"
	NewOrgUnitPath = OrgUnitsPath + "/new"
	NewCompanyPath = CompaniesPath + "/new"
)

// OrgUnitPath is an org unit's page with its children.
func OrgUnitPath(id string) string { return OrgUnitsPath + "/" + id }

// CompanyEditPath is the form that changes a company.
func CompanyEditPath(id string) string { return CompanyPath(id) + "/edit" }

// OrgUnitsFor is the org units' list with the filters q names.
func OrgUnitsFor(q url.Values) string { return listPath(OrgUnitsPath, q) }

// The segments after an org unit's or a company's page: its change form
// and its decisions, each a POST of its own (the verbs).
const (
	OrgUnitEdit     = "edit"
	OrgUnitActivate = "activate"
	OrgUnitBlock    = "block"
	OrgUnitUnblock  = "unblock"
)

// OrgUnitPart is a page under an org unit's: its change form or a
// decision.
func OrgUnitPart(id, segment string) string { return OrgUnitPath(id) + "/" + segment }

// CompanyFormPart is a decision under a company's page.
func CompanyFormPart(id, segment string) string { return CompanyPath(id) + "/" + segment }

// The fields of the org units' filters and forms, and of the company's
// forms, as the API names them.
const (
	FieldOrgUnitKind         = "kind"
	FieldOrgUnitCode         = "code"
	FieldOrgUnitName         = "name"
	FieldOrgUnitParent       = "parent_id"
	FieldOrgUnitRegion       = "region"
	FieldCompanyFormCountry  = "country_code"
	FieldCompanyFormCurrency = "local_currency"
	FieldCompanyFormCalendar = "fiscal_calendar_id"
)

// OrgUnitKinds are the kinds of unit the API names (an open enumeration),
// in the order the filter and the form offer them.
var OrgUnitKinds = []EnumValue{{"purchasing_org", i18n.OrgUnitKindPurchasing}, {"plant", i18n.OrgUnitKindPlant},
	{"storage_location", i18n.OrgUnitKindStorage}, {"sales_org", i18n.OrgUnitKindSales}}

// OrgUnitFilters are the list's filters as chosen: the company (its id),
// the kind and the status.
type OrgUnitFilters struct {
	Company, Kind, Status string
}

// OrgUnitRow is one org unit of a list: the list's or a unit's children.
type OrgUnitRow struct {
	Path, Code, Name, Company string
	Kind, Status              Label
}

// OrgUnitList is a page of org units by code.
type OrgUnitList struct {
	Filters   OrgUnitFilters
	Companies []Option
	New       string // the new unit's form; "" for a person who may not create one
	Rows      []OrgUnitRow
	More      string
	Invalid   bool // a filter in the address is not valid
	Refusal   *Refusal
}

// OrgUnitAction is a decision on an org unit or a company: its verb, the
// form's address, its CSRF token, the ETag it was read at and its own
// idempotency key; the reason typed and what is wrong with it, for a
// block sent and refused. Company marks a company's.
type OrgUnitAction struct {
	Verb, Action, CSRF, ETag, Key string
	Text                          string
	TextError                     i18n.Key
	Company                       bool
}

// OrgUnitPage is one org unit: what the API returns of it, its company
// and its parent by name (each linked), and its children.
type OrgUnitPage struct {
	Code, Name, Region   string
	Company, CompanyPath string
	Parent, ParentPath   string // "" for none
	Kind, Status         Label
	UpdatedAt            time.Time
	Children             []OrgUnitRow
	ChildrenUnread       bool // the company's units could not be read
	Edit                 string
	Actions              []OrgUnitAction
	Done                 i18n.Key
	Refusal              *Refusal
}

// OrgUnitForm is the form of a new org unit or of a unit's change: what
// was typed, what is wrong with it and the API's refusal. A change (Unit
// set) asks for the name, the parent and the region alone.
type OrgUnitForm struct {
	Unit, Code   string // the unit's page and code, for a change
	Action, CSRF string
	ETag, Key    string
	Values       map[string]string
	Errors       map[string]FormSaid
	Companies    []Option
	Parents      []Option
	Regions      Lookup // the company's tax jurisdictions, a plant's region chosen from them
	Refusal      *Refusal
	Barred       bool // the person may not change org units: no form
}

// CompanyFormManage is what a company's page and the companies' list
// offer a person who may manage companies: the new company's form, the
// company's change form, its org units, its decisions in its status,
// what was just done and the API's refusal of a decision.
type CompanyFormManage struct {
	New, Edit, Units string
	Actions          []OrgUnitAction
	Done             i18n.Key
	Refusal          *Refusal
}

// CompanyFormNew is the form of a new company: what was typed, what is
// wrong with it, the fiscal calendars the companies keep, and the API's
// refusal.
type CompanyFormNew struct {
	CSRF, Key string
	Values    map[string]string
	Errors    map[string]FormSaid
	Calendars []Option
	// Countries and Currencies are the lists the country and the local
	// currency are chosen from.
	Countries, Currencies Lookup
	Refusal               *Refusal
	Barred                bool
}

// CompanyFormEdit is the form that changes a company's name.
type CompanyFormEdit struct {
	Company, Code string // the company's page and code
	Action, CSRF  string
	ETag, Key     string
	Values        map[string]string
	Errors        map[string]FormSaid
	Refusal       *Refusal
	Barred        bool
}
