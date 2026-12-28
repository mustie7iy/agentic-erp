package web

import (
	"context"
	"iter"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Where each kind of pick list comes from (ADR-0087). A kind is one of
// the API's pick lists (GET /v1/lookups/{kind}: code and name only,
// searched by the start of either, by code), read as the signed-in
// person under the lookup's own two permissions and never under the full
// read of the records behind it, or a list the workspace ships
// (lookups_static.go: countries and languages, named in the person's
// language). lookupSources is the one table: a form's new kind is a row
// naming the API's kind.

// The lookup's permissions (ADR-0087 §3): permLookupCodes reads every
// kind, and a kind naming persons or trading partners asks
// permLookupParties besides.
const (
	permLookupCodes   = "lookup.code.read"
	permLookupParties = "lookup.party.read"
)

// lookupPageSize is how many entries a drop-down reads, the lookup's
// largest page: a list that long is no drop-down, so one that is longer
// is shown to there and the log says so.
const lookupPageSize = 500

// opPickList is the read behind every pick list of the API's.
var opPickList = Operation{ID: "listLookupEntries", HiddenBy: permLookupCodes}

// lookupSource is a kind's source: the API's kind (kind), whether its
// entries name persons or trading partners (party) and whether the list
// is a company's (company); or the list the workspace ships (shipped).
type lookupSource struct {
	kind    string
	party   bool
	company bool
	shipped func(context.Context) []ds.Entry
}

// readable reports whether the person may read the source: anyone a
// list the workspace ships, the holder of the lookup's permissions the
// API's.
func (l lookupSource) readable(m me) bool {
	if l.shipped != nil {
		return true
	}
	return m.may(permLookupCodes) && (!l.party || m.may(permLookupParties))
}

// lookupSources are the kinds' sources. An employee is whom an expense
// report names and pays, a business partner in the supplier role (the
// API's employee kind); an expense's tax code is an input tax code.
var lookupSources = map[string]lookupSource{
	ui.LookupCostCenter:      {kind: "cost_center", company: true},
	ui.LookupProfitCenter:    {kind: "profit_center", company: true},
	ui.LookupAccount:         {kind: "account", company: true},
	ui.LookupSupplier:        {kind: "supplier", party: true},
	ui.LookupCustomer:        {kind: "customer", party: true},
	ui.LookupEmployee:        {kind: "employee", party: true},
	ui.LookupMaterial:        {kind: "material"},
	ui.LookupUnit:            {kind: "unit_of_measure"},
	ui.LookupPlant:           {kind: "plant", company: true},
	ui.LookupStorageLocation: {kind: "storage_location", company: true},
	ui.LookupCurrency:        {kind: "currency"},
	ui.LookupTaxCode:         {kind: "tax_code", company: true},
	ui.LookupInputTaxCode:    {kind: "input_tax_code", company: true},
	ui.LookupExpenseType:     {kind: "expense_type", company: true},
	ui.LookupCountry:         {shipped: countries},
	ui.LookupLanguage:        {shipped: languages},
	// The ledger and close screens' kinds (lookups_ledger.go). A partner
	// is any business partner, by number, whatever its role.
	ui.LookupFiscalYear:      {kind: "fiscal_year", company: true},
	ui.LookupFiscalPeriod:    {kind: "fiscal_period", company: true},
	ui.LookupDocumentType:    {kind: "journal_document_type", company: true},
	ui.LookupSegment:         {kind: "segment"},
	ui.LookupPartner:         {kind: "business_partner", party: true},
	ui.LookupTaxJurisdiction: {kind: "tax_jurisdiction", company: true},
	ui.LookupTaxAuthority:    {kind: "tax_authority"},
}

// lookupKinds are the kinds the table holds.
func lookupKinds() iter.Seq[string] { return maps.Keys(lookupSources) }

// lookupRead reads a kind's entries from the API's lookup, which
// searches and orders them itself: a search's first lookupMatches
// matches, or a drop-down's whole list, one page of lookupPageSize. read
// is false when the list could not be read, which the log says.
func (s *Server) lookupRead(ctx context.Context, src lookupSource, asked lookupQuery) (entries []ds.Entry, read bool) {
	params := gen.ListLookupEntriesParams{Kind: src.kind, PageSize: gen.NewOptInt32(lookupMatches)}
	if asked.company != uuid.Nil {
		params.LegalEntityID = gen.NewOptUUID(asked.company)
	}
	if asked.prefix != "" {
		params.Q = gen.NewOptString(asked.prefix)
	}
	if asked.all {
		params.PageSize = gen.NewOptInt32(lookupPageSize)
	}
	res, err := s.API.ListLookupEntries(ctx, params)
	page, ok := res.(*gen.LookupEntryPage)
	if !ok {
		s.warnUnread(ctx, "web: a pick list could not be read", opPickList.ID, res, err)
		return nil, false
	}
	entries = make([]ds.Entry, 0, len(page.Items))
	for _, e := range page.Items {
		entries = append(entries, ds.Entry{Code: e.Code, Name: e.Name})
	}
	if asked.all && page.NextPageToken.Set {
		s.Log.WarnContext(ctx, "web: a pick list is longer than a drop-down shows", "kind", src.kind, "shown", len(entries))
	}
	return entries, true
}

// lookupLongestCode is the longest text the API's lookup searches by
// (its q): a longer one is the code of no entry.
const lookupLongestCode = 100

// pickedFinder finds the entry of a kind by its code, for the id a form
// sends, through the API's lookup: a person offered a list under the
// lookup's permissions sends what they picked under the same
// permissions, whatever read of the records themselves their role
// lacks (ADR-0087, the permission trap). picks is false for a person
// who may not read the kind's list, whose form resolves the code it was
// typed with by the record's own read as before. The company narrows a
// company's list (uuid.Nil: the tenant's).
func (s *Server) pickedFinder(ctx context.Context, m me, kind string, company uuid.UUID) (find finder, picks bool) {
	src := lookupSources[kind]
	if src.kind == "" || !src.readable(m) {
		return nil, false
	}
	return func(code string) (uuid.UUID, bool, i18n.Key) {
		if n := utf8.RuneCountInString(code); n == 0 || n > lookupLongestCode {
			return uuid.Nil, false, ""
		}
		params := gen.ListLookupEntriesParams{Kind: src.kind, Q: gen.NewOptString(code), PageSize: gen.NewOptInt32(lookupPageSize)}
		if company != uuid.Nil {
			params.LegalEntityID = gen.NewOptUUID(company)
		}
		res, err := s.API.ListLookupEntries(ctx, params)
		page, ok := res.(*gen.LookupEntryPage)
		if !ok {
			return uuid.Nil, false, s.lookupUnread(ctx, opPickList.ID, res, err)
		}
		for _, e := range page.Items {
			if e.ID.Set && strings.EqualFold(e.Code, code) {
				return e.ID.Value, true, ""
			}
		}
		return uuid.Nil, false, ""
	}, true
}
