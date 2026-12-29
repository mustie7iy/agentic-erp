package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the Administration screens (lookup roll-out, wave 3,
// lane la: product owner 2026-12-27 and 2026-12-28, ADR-0087): the kinds
// their fields take besides those of lookups.go and lookups_ledger.go,
// and the fields several of their forms share.

// The kinds of list, each one of the API's kinds and a row of the
// workspace's sources, all the tenant's. A permission is one of the
// API's catalog, named by its description; a company one the person may
// act in, by its code; a role and a plan category the tenant's, by code.
const (
	LookupPermission      = "permission"
	LookupCompanyCode     = "company-code"
	LookupAccessRole      = "access-role"
	LookupPlanningVersion = "planning-version"
)

// searchField is a form's field with the search picker of a tenant's
// list: a person who reads the list is told to choose from it (hint, in
// place of the words that say how a code is typed) and is offered the
// lookup's matches alone, never suggestions of the field's own; one who
// does not keeps the field as it was, typed, with the words that say so.
func searchField(f ds.Field, l Lookup, hint i18n.Key) ds.Field {
	if l.searched() {
		attrs := templ.Attributes{}
		for name, value := range f.Attrs {
			if name != "list" {
				attrs[name] = value
			}
		}
		f.Help, f.Attrs = ds.M(hint), attrs
	}
	f.Pick = l.Search("")
	return f
}

// suggestionsUnless are a typed field's own suggestions, none for a
// person who searches the list instead.
func suggestionsUnless(l Lookup, s ds.Suggestions) templ.Component {
	if l.searched() {
		return nil
	}
	return s
}

// yearChoice is a form's fiscal year with the drop-down of the
// company's years, asked for again when the company's field (a
// selector) changes; typed, as it was, for a person who may not read
// them and for a company that has none.
func yearChoice(f ds.Field, years Lookup, value, company string) ds.Field {
	return picked(f, years.Choose(value, false, company))
}

// yearFilter is a filter bar's fiscal year with the drop-down of the
// years after the choice of every year.
func yearFilter(f ds.Field, years Lookup, value string) ds.Field {
	return filtered(f, years.Filter(value, i18n.InvoicesStatusAll))
}
