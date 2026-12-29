package ui

import (
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the purchasing screens (lookup roll-out, wave 2,
// lane lp: product owner 2026-12-28, ADR-0087): the kinds their fields
// take besides those of lookups.go and lookups_ledger.go, each one of
// the API's kinds and a row of the workspace's sources, and what a
// storage location's list shows on a form whose plant is fixed.
const (
	LookupPurchasingOrg = "purchasing-organization" // a company's purchasing organizations
	LookupBatch         = "batch"                   // the tenant's batch numbers, each once
)

// companySearch is the search picker of a company's list: asked with the
// company's field (selector) on a form that chooses its company, with
// the document's own company (id) on a document's change, which has no
// such field.
func companySearch(l Lookup, selector, id string) *ds.Pick {
	if id != "" {
		return searchIn(l, id)
	}
	return l.Search(selector)
}

// LocationCode is a storage location's code in the API's pick list: its
// plant's code and its own (P100/FG01), since a location's code is
// unique in its plant only.
func LocationCode(plant, location string) string { return plant + "/" + location }
