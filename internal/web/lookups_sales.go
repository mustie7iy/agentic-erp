package web

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The sales screens' pick lists (ADR-0087; the roll-out's second wave,
// lane ls). A sales form names its customer, its plant, its materials
// and its accounts by the codes its fields' lists offer; each is found
// through the API's lookup under the lookup's permissions (pickedEntry,
// the one rule of a picker's value), whatever read of the records
// themselves the person's role lacks. A person who may not read a list
// types the code as before, and it is found as before.

// salesCustomer is the customer a sales form or filter names in a
// company (uuid.Nil: the tenant's): the one picked from the customers'
// list, searched within the company (an id held to the picker's rule
// too, pickedID), else the one typed by a person who may not read that
// list (typedCustomer: an id as it is, a number, or the start of a
// name); or why there is none. A filter still finds a customer no
// longer chosen anew.
func (s *Server) salesCustomer(ctx context.Context, m me, company uuid.UUID, typed string, filter bool) (uuid.UUID, i18n.Key) {
	find, picks := s.pickedBy(ctx, m, ui.LookupCustomer, company, filter)
	if !picks {
		return s.typedCustomer(ctx, typed)
	}
	id, _, why := find(typed)
	return id, why
}

// pickedOf is a list's book and finder for a form that looks its codes
// up one by one (lookups.lookUp): the kind's pick list for a person who
// reads it (pickedCodes: its first page, read once, is the book, so a
// form of many lines does not spend a lookup on each code, and what the
// page lacks goes through the picker's rule); else the records' own
// book and finder, as before.
func (s *Server) pickedOf(ctx context.Context, m me, kind string, company uuid.UUID, own book, find finder) (book, finder) {
	return s.pickedCodes(ctx, m, kind, company, func() (book, finder) { return own, find })
}

// codesListed holds the codes a form's lines send as they are (a unit,
// a tax code, a tax jurisdiction, each chosen from its list) to the
// picker's rule (pickedCode): why says, by code, what the field of a
// code that is no entry of the kind's list shows. Each code is read
// once, within the form's bound of lookups (lk); past it, and for a
// person who may not read the list, the API judges the code as before.
func (s *Server) codesListed(ctx context.Context, m me, kind string, company uuid.UUID, lk *lookups, codes []string) (why map[string]i18n.Key) {
	why = map[string]i18n.Key{}
	for _, code := range codes {
		if _, read := why[code]; read || code == "" || lk.left <= 0 {
			continue
		}
		lk.left--
		why[code] = s.pickedCode(ctx, m, kind, company, code, false)
	}
	return why
}
