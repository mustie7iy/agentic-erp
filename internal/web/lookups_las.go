package web

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the assets', the leases', the revenue recognition's
// and the analytics' screens (lookup roll-out, wave 3, lane las: product
// owner 2026-12-27 and 2026-12-28, ADR-0087). Everything is read from
// the API's pick lists (lookups_sources.go), as the signed-in person,
// under the lookup's permissions, and a picker's value goes through
// pickedEntry.

// pickedAsset is the asset a form or a filter names by its number in a
// company, or why there is none: the one picked from the company's
// assets, found there under the lookup's permissions by a person who
// reads that list (pickedBy: a number that is no entry of it says so, a
// form refuses an asset retired or cancelled, which a filter still
// finds); for a person who does not, the asset with the number by the
// assets' own read (assetByNumber, unknown its word for none), as
// before the lists.
func (s *Server) pickedAsset(ctx context.Context, m me, company uuid.UUID, number string, unknown i18n.Key, filter bool) (uuid.UUID, i18n.Key) {
	find, picks := s.pickedBy(ctx, m, ui.LookupFixedAsset, company, filter)
	if !picks {
		return s.assetByNumber(ctx, company, number, unknown)
	}
	id, _, why := find(number)
	return id, why
}

// fiscalPicks are the lists a run's form chooses its fiscal year and
// its period from: the company's years and the numbers of its regular
// periods (a run posts through a regular period; the API refuses a
// special one). With no company chosen yet they are those of the
// companies offered, each year and number once (fiscalYears' rule: with
// too many companies, or none that has periods, the fields stay typed);
// the year's list is asked for again when the company is chosen.
func (s *Server) fiscalPicks(ctx context.Context, m me, company string, companies []ui.Option) ui.FiscalPicks {
	p := ui.FiscalPicks{Years: s.fiscalYears(ctx, m, company, companies)}
	if uuidOr(company) != uuid.Nil {
		p.Periods = regularPeriods(s.fiscalPeriods(ctx, m, company, ""))
		return p
	}
	l := s.lookupOf(m, ui.LookupFiscalPeriod)
	if l.Unread || len(companies) > maxYearCompanies {
		p.Periods = ui.Lookup{Kind: l.Kind, Listed: l.Unread, Unread: l.Unread}
		return p
	}
	seen := map[string]bool{}
	for _, c := range companies {
		one := s.fiscalPeriods(ctx, m, c.Value, "")
		if one.Unread {
			p.Periods = one
			return p
		}
		for _, e := range one.Entries {
			if !seen[e.Code] {
				seen[e.Code] = true
				l.Entries = append(l.Entries, ds.Entry{Code: e.Code})
			}
		}
	}
	p.Periods = listedOrTyped(regularPeriods(l))
	slices.SortFunc(p.Periods.Entries, func(a, b ds.Entry) int {
		x, _ := strconv.Atoi(a.Code) // regularPeriods keeps the codes that are numbers alone
		y, _ := strconv.Atoi(b.Code) // as above
		return cmp.Compare(x, y)
	})
	return p
}
