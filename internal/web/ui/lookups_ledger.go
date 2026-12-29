package ui

import (
	"slices"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the ledger and close screens (lookup roll-out,
// Finance: product owner 2026-12-28, ADR-0087): the kinds their fields
// take besides those of lookups.go, and a filter's drop-down.

// The kinds of list. A fiscal year is one of a company's (its code the
// year); a fiscal period one of a company's posting periods (the API's
// code is the year and the period, 2026-03: a field that holds the
// period's number alone takes its list from the handler, which reads
// the numbers out of it). A document type is one a company's number
// ranges number journal entries for; a partner any business partner, by
// number; a tax jurisdiction one the company's tax codes levy.
const (
	LookupFiscalYear      = "fiscal-year"
	LookupFiscalPeriod    = "fiscal-period"
	LookupDocumentType    = "document-type"
	LookupSegment         = "segment"
	LookupPartner         = "partner"
	LookupTaxJurisdiction = "tax-jurisdiction"
	LookupTaxAuthority    = "tax-authority"
)

// Filter is the drop-down of a filter that holds value: the entries
// read for the page, after the empty choice, which is every entry
// (all), one no longer chosen anew among them, since what exists may
// still name it. A filter's list is the one of the page as it was asked
// for: it is read again with the filter, not when another field changes.
func (l Lookup) Filter(value string, all i18n.Key) *ds.Pick {
	if pick, held := l.typed(); held {
		return pick
	}
	options := ds.Among(l.Entries, value, true) // an optional field's list starts with its empty choice
	options[0].Label = ds.M(all)
	return &ds.Pick{Options: options}
}

// filtered is a filter bar's field with its pick list (picked). A
// person who may not read the list keeps the field as it was, typed and
// without the words that say so: a bar's fields stand on one line, which
// a hint of several lines in a narrow field breaks
// (TestFilterBarsInTheBrowser), and a filter left empty refuses nothing.
func filtered(f ds.Field, pick *ds.Pick) ds.Field {
	bar := inBar(pick) // a filter's: its search offers what is no longer chosen anew too
	if bar == nil {
		return f
	}
	return picked(f, bar)
}

// inBar is a pick list as a filter bar's field takes it, filtered's
// rule for a bar that sets its fields' lists itself: none for a person
// who may not read the list, whose field stays as it was. Its search is
// a filter's (ds.Pick.Filter).
func inBar(pick *ds.Pick) *ds.Pick {
	if pick == nil || pick.Unread {
		return nil
	}
	among := *pick
	among.Filter = true // a filter's search offers what is no longer chosen anew too
	return &among
}

// searched reports whether the kind's field is a search of its list: the
// workspace lists the kind and the person may read it.
func (l Lookup) searched() bool { return l.Listed && !l.Unread }

// typing are the attributes that say how a code is typed, which a
// drop-down does not take.
var typing = []string{"inputmode", "maxlength", "autocomplete", "list"}

// picked is the field with its pick list. A field that became a
// drop-down says no more how its code is typed (its hint, a numeric
// keyboard, a longest length); a search and a field that stays typed
// keep them.
func picked(f ds.Field, pick *ds.Pick) ds.Field {
	f.Pick = pick
	if pick == nil || pick.Unread || !pick.Listed && (pick.Search != "" || pick.List != "") {
		return f
	}
	attrs := templ.Attributes{}
	for name, value := range f.Attrs {
		if !slices.Contains(typing, name) {
			attrs[name] = value
		}
	}
	f.Help, f.Attrs = ds.Msg{}, attrs
	return f
}
