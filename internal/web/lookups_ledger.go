package web

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the ledger and close screens (lookup roll-out,
// Finance: product owner 2026-12-28, ADR-0087): the fiscal years and
// the periods a filter or a form offers, and the ids of what an entry's
// lines picked. Everything is read from the API's pick lists
// (lookups_sources.go), as the signed-in person, under the lookup's
// permissions.

// maxYearCompanies is the most companies whose fiscal years a filter of
// every company reads, a call a company: with more, the year is typed.
const maxYearCompanies = 8

// fiscalYears is the list of fiscal years a field offers: the
// company's, or, with no company chosen (a filter of every company),
// the years of the companies offered, each once and by its number
// alone, since a year's days are a company's. A list that holds no
// year (no company to read it for, too many of them, a company without
// periods) leaves the field typed: a drop-down of nothing chooses
// nothing.
func (s *Server) fiscalYears(ctx context.Context, m me, company string, companies []ui.Option) ui.Lookup {
	l := s.lookupOf(m, ui.LookupFiscalYear)
	if l.Unread {
		return l
	}
	if id := uuidOr(company); id != uuid.Nil {
		return listedOrTyped(s.lookupList(ctx, m, ui.LookupFiscalYear, id))
	}
	if len(companies) > maxYearCompanies {
		return ui.Lookup{Kind: l.Kind}
	}
	seen := map[string]bool{}
	for _, c := range companies {
		one := s.lookupList(ctx, m, ui.LookupFiscalYear, uuidOr(c.Value))
		if one.Unread {
			return one
		}
		for _, e := range one.Entries {
			if !seen[e.Code] {
				seen[e.Code] = true
				l.Entries = append(l.Entries, ds.Entry{Code: e.Code})
			}
		}
	}
	slices.SortFunc(l.Entries, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return listedOrTyped(l)
}

// formCompany is the company a form's choice of company shows: the one
// chosen, else the first, which the browser shows of a choice without an
// empty one; "" without a company.
func formCompany(options []ui.Option) string {
	for _, o := range options {
		if o.Selected {
			return o.Value
		}
	}
	if len(options) > 0 {
		return options[0].Value
	}
	return ""
}

// listedOrTyped is the list, or the typed field of a list that holds
// nothing.
func listedOrTyped(l ui.Lookup) ui.Lookup {
	if !l.Unread && len(l.Entries) == 0 {
		return ui.Lookup{Kind: l.Kind}
	}
	return l
}

// fiscalPeriods is the list of period numbers a field offers: the
// company's periods of the year, each with its days, or, with no year,
// the numbers the company's years hold, each once. The field holds the
// number alone (3), as the screens' addresses and forms always did; the
// API's list names a period with its year (2026-03).
func (s *Server) fiscalPeriods(ctx context.Context, m me, company, year string) ui.Lookup {
	l := s.lookupList(ctx, m, ui.LookupFiscalPeriod, uuidOr(company))
	l.Entries = periodNumbers(l.Entries, strings.TrimSpace(year))
	return listedOrTyped(l)
}

// periodNumbers are the periods' numbers out of the API's entries, by
// number: those of the year with their names, or every year's, each
// number once and unnamed.
func periodNumbers(entries []ds.Entry, year string) []ds.Entry {
	type numbered struct {
		no    int
		entry ds.Entry
	}
	var out []numbered
	seen := map[int]bool{}
	for _, e := range entries {
		of, period, cut := strings.Cut(e.Code, "-")
		no, err := strconv.Atoi(period)
		if !cut || err != nil || seen[no] || (year != "" && of != year) {
			continue
		}
		seen[no] = true
		entry := ds.Entry{Code: strconv.Itoa(no)}
		if year != "" {
			entry.Name = e.Name
		}
		out = append(out, numbered{no, entry})
	}
	slices.SortFunc(out, func(a, b numbered) int { return cmp.Compare(a.no, b.no) })
	list := make([]ds.Entry, 0, len(out))
	for _, n := range out {
		list = append(list, n.entry)
	}
	return list
}

// entryPicks are the entry form's pick lists in the company: every
// field's as the person may read its kind, and, unless the lines alone
// are drawn again (lists false: the lists drawn with the form stay in
// the page), the lists read: the company's document types and the
// currencies for the header's drop-downs, and the segments, the
// company's tax codes and tax jurisdictions and the units for the lines'
// columns. A company that numbers no document type leaves the type
// typed.
func (s *Server) entryPicks(ctx context.Context, m me, company uuid.UUID, lists bool) ui.EntryPicks {
	p := ui.EntryPicks{Accounts: s.lookupOf(m, ui.LookupAccount), CostCenters: s.lookupOf(m, ui.LookupCostCenter),
		ProfitCenters: s.lookupOf(m, ui.LookupProfitCenter), Partners: s.lookupOf(m, ui.LookupPartner),
		Segments: s.lookupOf(m, ui.LookupSegment), TaxCodes: s.lookupOf(m, ui.LookupTaxCode),
		TaxAreas: s.lookupOf(m, ui.LookupTaxJurisdiction), Units: s.lookupOf(m, ui.LookupUnit)}
	if !lists {
		return p
	}
	p.DocTypes = listedOrTyped(s.lookupList(ctx, m, ui.LookupDocumentType, company))
	p.Currency = s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)
	p.Segments = s.lookupList(ctx, m, ui.LookupSegment, uuid.Nil)
	p.TaxCodes = s.lookupList(ctx, m, ui.LookupTaxCode, company)
	p.TaxAreas = s.lookupList(ctx, m, ui.LookupTaxJurisdiction, company)
	p.Units = s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil)
	return p
}

// pickedCodes are a kind's codes for a send that names several: for a
// person who reads the kind's pick list, the list's first page with the
// ids a document takes (pickedPage), and its finder for a code the page
// does not hold (pickedFinder), so that what the form offered is found
// under the lookup's permissions, whatever read of the records the
// person lacks; for anyone else the records' own list (own), as before
// the lists. The book holds the entries chosen anew alone and always
// leaves a code it lacks to the finder, which refuses it in the picker's
// words (pickedEntry): an inactive entry, and a code of no entry.
func (s *Server) pickedCodes(ctx context.Context, m me, kind string, company uuid.UUID, own func() (book, finder)) (book, finder) {
	find, picks := s.pickedFinder(ctx, m, kind, company)
	if !picks {
		return own()
	}
	items, _, _ := s.pickedPage(ctx, m, kind, company)
	b := book{ids: make(map[string]uuid.UUID, len(items)), more: true}
	for _, e := range items {
		if e.ID.Set && !e.Inactive.Or(false) {
			b.ids[e.Code] = e.ID.Value
		}
	}
	return b, find
}

// pickedPage is the first page of a kind's pick list, a company's or
// the tenant's (uuid.Nil), as the API's lookup answers it under the
// lookup's permissions: the entries with their ids, by which a page
// shows what a document names (its code and name in place of an id) for
// a person who reads the list and not the records. more is true when
// the list is longer than the page or could not be read (logged); picks
// is false, nothing read, for a person who may not read the list.
func (s *Server) pickedPage(ctx context.Context, m me, kind string, company uuid.UUID) (items []gen.LookupEntry, more, picks bool) {
	src := lookupSources[kind]
	if src.kind == "" || !src.readable(m) {
		return nil, false, false
	}
	params := gen.ListLookupEntriesParams{Kind: src.kind, PageSize: gen.NewOptInt32(lookupPageSize)}
	if company != uuid.Nil {
		params.LegalEntityID = gen.NewOptUUID(company)
	}
	res, err := s.API.ListLookupEntries(ctx, params)
	page, ok := res.(*gen.LookupEntryPage)
	if !ok {
		s.lookupUnread(ctx, opPickList.ID, res, err)
		return nil, true, true
	}
	return page.Items, page.NextPageToken.Set, true
}

// pickedNames are a kind's entries of pickedPage by their ids: the code
// and the name a page shows for an id.
func (s *Server) pickedNames(ctx context.Context, m me, kind string, company uuid.UUID) map[uuid.UUID]gen.LookupEntry {
	items, _, _ := s.pickedPage(ctx, m, kind, company)
	out := make(map[uuid.UUID]gen.LookupEntry, len(items))
	for _, e := range items {
		if e.ID.Set {
			out[e.ID.Value] = e
		}
	}
	return out
}

// partnerNamed is the partner a filter names by number, with its number
// and name, or why there is none: the one picked from the kind's list
// (the suppliers', or every partner's), found there by a person who
// reads it, under the lookup's permissions; for a person who does not,
// the partner with the number by the partners' own read (supplierOf);
// and for one who holds neither, refused: said, rather than every
// partner's items listed under a filter that was dropped (a link
// shared).
func (s *Server) partnerNamed(ctx context.Context, m me, kind, number string) (uuid.UUID, string, i18n.Key) {
	src := lookupSources[kind]
	switch {
	case src.readable(m):
	case m.may(permReadSuppliers):
		return s.supplierOf(ctx, number)
	default:
		return uuid.Nil, "", i18n.EntryLookupRefused
	}
	if utf8.RuneCountInString(number) > lookupLongestCode {
		return uuid.Nil, "", i18n.OpenItemsSupplierUnknown
	}
	res, err := s.API.ListLookupEntries(ctx, gen.ListLookupEntriesParams{Kind: src.kind, Q: gen.NewOptString(number), PageSize: gen.NewOptInt32(lookupPageSize)})
	page, ok := res.(*gen.LookupEntryPage)
	if !ok {
		if s.lookupUnread(ctx, opPickList.ID, res, err) == i18n.EntryLookupRefused {
			return uuid.Nil, "", i18n.EntryLookupRefused
		}
		return uuid.Nil, "", i18n.OpenItemsSupplierUnread
	}
	for _, e := range page.Items {
		if e.ID.Set && strings.EqualFold(e.Code, number) {
			return e.ID.Value, strings.TrimSpace(e.Code + " " + e.Name), ""
		}
	}
	return uuid.Nil, "", i18n.OpenItemsSupplierUnknown
}
