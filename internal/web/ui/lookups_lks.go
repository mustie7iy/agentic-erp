package ui

import (
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the fields that waited for a kind (product owner
// 2026-12-29: "for the 30 remaining fix it and create list"; ADR-0087,
// lane lks): the kinds the API's lookup took for them, each a row of the
// workspace's sources, and the fields their forms share.
const (
	LookupItemKey         = "item-key"            // the item keys in use: the materials' numbers, the catalog's and the price records' keys
	LookupGroupYear       = "group-fiscal-year"   // a consolidation group's fiscal years (its parent's), asked with the group
	LookupGroupPeriod     = "group-fiscal-period" // the numbers of a group's regular periods (3), asked with the group
	LookupGroupAccount    = "group-account"       // the accounts of the tenant's group chart
	LookupMetric          = "analytics-metric"    // the metrics of the analytics model whose data the person may read
	LookupAssetClass      = "asset-class"         // the tenant's asset classes
	LookupNumberRangeType = "number-range-type"   // the document types number ranges exist for
	LookupTaxScheme       = "tax-number-scheme"   // the tax number schemes a new number may be given under, of a country when one is named (ADR-0088)
	LookupLanguageTag     = "language-tag"        // the language tags a material's texts take, the workspace's own list, named in the person's language
	LookupModelAlias      = "model-alias"         // the model aliases an agent may run on
)

// GroupPicks are the lists a consolidation group's fiscal year and
// period are chosen from: the group's years, and the numbers of its
// regular periods. A list that holds nothing leaves its field typed.
type GroupPicks struct {
	Years, Periods Lookup
}

// metricListed is a metric's field (metricChoice) for a person the
// analytics model could not be read for (model nil), who reads the
// metrics' pick list: the list's drop-down, holding value, in place of
// the typed code.
// The model's own choice stays where it was read: it is the read the
// page makes for its dimensions anyway and names every metric the
// person may query. In a filter bar (bar) a person who reads neither
// keeps the plain field (filtered); a form says why it is typed.
func metricListed(f ds.Field, model []Option, list Lookup, value string, bar bool) ds.Field {
	if model != nil {
		return f
	}
	pick := list.Choose(value, false, "")
	if bar {
		return filtered(f, pick)
	}
	return picked(f, pick)
}

// listFilter is a filter bar's field with the drop-down of a short list
// read for the page, every entry (all) its empty choice; the field as
// it was for a person who may not read the list (filtered).
func listFilter(f ds.Field, l Lookup, all i18n.Key) ds.Field {
	return filtered(f, l.Filter(f.Value, all))
}
