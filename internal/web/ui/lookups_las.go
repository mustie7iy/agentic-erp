package ui

import (
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the assets', the leases', the revenue recognition's
// and the analytics' screens (lookup roll-out, wave 3, lane las: product
// owner 2026-12-27 and 2026-12-28, ADR-0087): the kinds their fields
// take besides those of lookups.go and lookups_ledger.go, and the fields
// several of them share.

// The kinds of list, each one of the API's kinds and a row of the
// workspace's sources. A fixed asset is one of a company's, by its
// number (a retired or cancelled one is chosen no longer); a plan
// version is one of the tenant's plan categories.
const (
	LookupFixedAsset  = "fixed-asset"
	LookupPlanVersion = "plan-version"
)

// FiscalPicks are the lists a field of a fiscal year and one of a period
// choose from: the company's years, and the numbers of its periods.
type FiscalPicks struct {
	Years, Periods Lookup
}

// yearChosen is a form's field of a fiscal year as a drop-down of the
// company's years, asked for again when the company's field (a
// selector; "" for a company that is fixed) changes.
func yearChosen(f ds.Field, years Lookup, company string) ds.Field {
	return picked(f, years.Choose(f.Value, f.Optional, company))
}

// periodChosen is a form's field of a period as a drop-down of the
// numbers the company's periods have. A hint that says which period is
// meant holds for a drop-down as for a typed field, and is kept.
func periodChosen(f ds.Field, periods Lookup) ds.Field {
	return listedField(f, periods.Choose(f.Value, f.Optional, ""))
}

// yearFilter is a filter bar's field of a fiscal year: a drop-down of
// the company's years, every year its empty choice (all) where the
// filter narrows by the year, the drop-down's own ("") where the page
// needs one.
func yearFilter(f ds.Field, years Lookup, all i18n.Key, company string) ds.Field {
	if all != "" {
		return filtered(f, years.Filter(f.Value, all))
	}
	return filtered(f, years.Choose(f.Value, false, company))
}

// currencyChosen is a form's field of a currency as a drop-down of the
// currencies.
func currencyChosen(f ds.Field, currencies Lookup, value string) ds.Field {
	return picked(f, currencies.Choose(value, f.Optional, ""))
}

// searchOf is the field with the search picker of a company's list: of
// the company the form's field (selector) holds, or of a document's own
// company (id) on a form that has no such field (companySearch). The
// suggestions the field took while it was typed go (offered).
func searchOf(f ds.Field, l Lookup, selector, id string) ds.Field {
	return offered(f, companySearch(l, selector, id))
}

// rehinted is the field of a person who picks from the list (l) with the
// hint a picker takes (pick; "" for none) in place of the one that says
// how its code is typed; anyone else keeps the field's own.
func rehinted(f ds.Field, l Lookup, pick i18n.Key) ds.Field {
	switch {
	case !l.searched():
	case pick == "":
		f.Help = ds.Msg{}
	default:
		f.Help = ds.M(pick)
	}
	return f
}
