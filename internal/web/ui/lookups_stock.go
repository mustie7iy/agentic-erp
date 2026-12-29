package ui

import (
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the Stock and supply screens (lookup roll-out, wave
// 2, lane lst: product owner 2026-12-27 and 2026-12-28, ADR-0087): the
// kinds their fields take besides those of lookups.go, and a material's
// search picker, which most of them share.

// The kinds of list, each one of the API's kinds and a row of the
// workspace's sources. A material group and a plant status are the
// tenant's; a valuation class is one of a company's account
// determination; a movement reason is a reason of any movement type (a
// count's difference among them), each code once; a shortfall reason is
// why a delivery is closed short.
const (
	LookupMaterialGroup   = "material-group"
	LookupPlantStatus     = "plant-status"
	LookupValuationClass  = "valuation-class"
	LookupMovementReason  = "movement-reason"
	LookupShortfallReason = "shortfall-reason"
)

// materialSearch is a form's field of a material with the search picker
// of the tenant's materials: a person who reads the list is told to
// choose from it, in place of the hint that says how a number is typed;
// one who does not keeps the field typed, with its hint and the words
// that say so.
func materialSearch(f ds.Field, materials Lookup) ds.Field {
	if materials.searched() {
		f.Help = ds.M(i18n.StockMaterialPickHint)
	}
	f.Pick = materials.Search("")
	return f
}

// materialFilter is a filter bar's field of a material with the same
// picker. The bar's fields stand on one line, so the picker says nothing
// about typing (its hint is dropped), and a person who may not read the
// list keeps the field as it was (filtered).
func materialFilter(f ds.Field, materials Lookup) ds.Field {
	if materials.searched() {
		f.Help = ds.Msg{}
	}
	return filtered(f, materials.Search(""))
}

// listedField is the field with a drop-down of its list that keeps its hint:
// one that says what the field means, not how its code is typed. The
// attributes that say how a code is typed go, as picked takes them.
func listedField(f ds.Field, pick *ds.Pick) ds.Field {
	help := f.Help
	f = picked(f, pick)
	f.Help = help
	return f
}
