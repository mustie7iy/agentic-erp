package web

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the Controlling screens (lookup roll-out, wave 3,
// lane lc: product owner 2026-12-27 and 2026-12-28, ADR-0087). A fiscal
// year and a period are chosen from the company's, a cost center, a
// profit center, an account and an internal order searched in the
// company's pick list; everything is read from the API's pick lists
// (lookups_sources.go), as the signed-in person, under the lookup's
// permissions, and a picker's value goes through pickedEntry.

// periodPicks are the lists a form's or a filter's fiscal year and
// period are chosen from, the company's: its fiscal years, and the
// numbers of the year's periods with their days, or, with no year (a
// form, whose year the person still chooses), every number its years
// hold. Without a company (a filter of every company) the years and
// the numbers are those the companies offered hold, each once
// (fiscalYears, periodsAmong).
func (s *Server) periodPicks(ctx context.Context, m me, company, year string, companies []ui.Option) ui.PeriodPicks {
	return ui.PeriodPicks{Years: s.fiscalYears(ctx, m, company, companies), Periods: s.periodsAmong(ctx, m, company, year, companies)}
}

// periodsAmong is fiscalPeriods for a filter that may name no company:
// the period numbers the companies offered hold, each once and unnamed
// (a period's days are a company's), read a call a company as the years
// are, and typed past maxYearCompanies of them.
func (s *Server) periodsAmong(ctx context.Context, m me, company, year string, companies []ui.Option) ui.Lookup {
	if uuidOr(company) != uuid.Nil || len(companies) == 0 || len(companies) > maxYearCompanies {
		return s.fiscalPeriods(ctx, m, company, year)
	}
	l := s.lookupOf(m, ui.LookupFiscalPeriod)
	if l.Unread {
		return l
	}
	var all []ds.Entry
	for _, c := range companies {
		one := s.lookupList(ctx, m, ui.LookupFiscalPeriod, uuidOr(c.Value))
		if one.Unread {
			return one
		}
		all = append(all, one.Entries...)
	}
	l.Entries = periodNumbers(all, "")
	return listedOrTyped(l)
}

// allocPicks are the pick lists of an allocation form in the company:
// its cost centers and its accounts, searched as the person types.
func (s *Server) allocPicks(m me, company uuid.UUID) ui.AllocPicks {
	return ui.AllocPicks{Company: company.String(), Centers: s.lookupOf(m, ui.LookupCostCenter), Accounts: s.lookupOf(m, ui.LookupAccount)}
}

// allocCenters are the company's cost centers as a form of the lane
// finds the codes it sends: the pick list's for a person who reads it
// (pickedCodes), else the cost centers' own list, as before.
func (s *Server) allocCenters(ctx context.Context, m me, company uuid.UUID) (book, finder) {
	return s.pickedCodes(ctx, m, ui.LookupCostCenter, company, func() (book, finder) { return s.costCenters(ctx, company) })
}

// pickedFilter are a kind's book and finder for a filter that names an
// entry by its code: the pick list's finder for a person who reads it,
// which finds an entry no longer chosen anew as well (pickedBy: what
// exists may still name it), else the records' own (own), as before.
func (s *Server) pickedFilter(ctx context.Context, m me, kind string, company uuid.UUID, own func() (book, finder)) (book, finder) {
	if find, picks := s.pickedBy(ctx, m, kind, company, true); picks {
		return book{more: true}, find
	}
	return own()
}

// costPlanPicks are the pick lists of the plans' forms and filters in
// the company ("" while none is chosen): its fiscal years, the numbers
// of its periods when the form's lines name one (periods), and its cost
// centers, profit centers and accounts, searched as the person types.
func (s *Server) costPlanPicks(ctx context.Context, m me, company string, periods bool) ui.CostPlanPicks {
	p := ui.CostPlanPicks{Company: company, Centers: s.lookupOf(m, ui.LookupCostCenter), Profits: s.lookupOf(m, ui.LookupProfitCenter),
		Accounts: s.lookupOf(m, ui.LookupAccount)}
	p.Period.Years = s.fiscalYears(ctx, m, company, nil)
	if periods {
		p.Period.Periods = s.fiscalPeriods(ctx, m, company, "")
	}
	return p
}

// listAmong is a company's short list for a filter that may name no
// company: the company's, or the entries the companies offered hold,
// each code once, read a call a company as the years are (fiscalYears);
// typed past maxYearCompanies of them and for a list that holds nothing.
func (s *Server) listAmong(ctx context.Context, m me, kind, company string, companies []ui.Option) ui.Lookup {
	if id := uuidOr(company); id != uuid.Nil {
		return listedOrTyped(s.lookupList(ctx, m, kind, id))
	}
	l := s.lookupOf(m, kind)
	if l.Unread {
		return l
	}
	if len(companies) > maxYearCompanies {
		return ui.Lookup{Kind: l.Kind}
	}
	seen := map[string]bool{}
	for _, c := range companies {
		one := s.lookupList(ctx, m, kind, uuidOr(c.Value))
		if one.Unread {
			return one
		}
		for _, e := range one.Entries {
			if !seen[e.Code] {
				seen[e.Code] = true
				l.Entries = append(l.Entries, e)
			}
		}
	}
	slices.SortFunc(l.Entries, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return listedOrTyped(l)
}

// intOrderNewPicks are the pick lists of a new internal order in the
// company ("" while none is chosen: the types are asked for when one
// is): its cost centers, searched, and its order types.
func (s *Server) intOrderNewPicks(ctx context.Context, m me, company string) ui.IntOrderPicks {
	p := ui.IntOrderPicks{Centers: s.lookupOf(m, ui.LookupCostCenter), Types: s.lookupOf(m, ui.LookupInternalOrderType)}
	if id := uuidOr(company); id != uuid.Nil {
		p.Types = s.lookupList(ctx, m, ui.LookupInternalOrderType, id)
	}
	return p
}

// intOrderPicks are the pick lists of an order's form in the order's
// company: its cost centers for the settlement rule's receiver, and for
// a budget's forms its fiscal years and its internal orders.
func (s *Server) intOrderPicks(ctx context.Context, m me, company uuid.UUID, rule bool) ui.IntOrderPicks {
	p := ui.IntOrderPicks{Company: company.String()}
	if rule {
		p.Centers = s.lookupOf(m, ui.LookupCostCenter)
		return p
	}
	p.Orders, p.Years = s.lookupOf(m, ui.LookupInternalOrder), s.fiscalYears(ctx, m, p.Company, nil)
	return p
}

// centerCategoryListed holds the category a cost center's form sends,
// chosen from the tenant's categories, to the picker's rule
// (pickedCode): one that is no entry of the list is said on its field
// and nothing is sent. A person who may not read the list typed it, and
// the API judges it as before.
func (s *Server) centerCategoryListed(ctx context.Context, m me, d *supplierDraft) {
	code := d.values[ui.FieldCenterCategory]
	if code == "" || d.errs[ui.FieldCenterCategory] != "" {
		return
	}
	if why := s.pickedCode(ctx, m, ui.LookupCostCenterCategory, uuid.Nil, code, false); why != "" {
		d.errs[ui.FieldCenterCategory] = why
	}
}
