package web

import (
	"context"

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
