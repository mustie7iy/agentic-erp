package web

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The customer a receivables' or a collections' form or filter names
// (ADR-0087; the roll-out to Finance, lane lf3). A person who reads the
// customers' pick list searches it and sends the number picked, which is
// found through the API's lookup under the lookup's permissions alone:
// never through the partners' own read, which their role may lack (the
// permission trap). A person who does not read the list types the
// number or the start of the name, found by the partners' read as before.

// opPicked is the lookup that finds what was picked from a list by its
// code, for the id a form sends or a filter reads by: one of a send's
// lookups, not one of its page's reads (Operation.Lookup).
var opPicked = Operation{ID: opPickList.ID, Lookup: true}

// pickedCustomer is the id of the customer picked from the customers'
// list by its number, or why there is none: a number that is no entry
// of the list is refused at the field (pickedEntry), on a form an
// inactive customer's too, which a filter still finds. picks is false,
// nothing looked up, for a person who may not read that list and for an
// id (a link names its customer so), which the caller finds as it did
// before.
func (s *Server) pickedCustomer(ctx context.Context, m me, typed string, filter bool) (id uuid.UUID, picks bool, why i18n.Key) {
	find, picks := s.pickedBy(ctx, m, ui.LookupCustomer, uuid.Nil, filter)
	if _, err := uuid.Parse(typed); err == nil || !picks {
		return uuid.Nil, false, ""
	}
	id, _, why = find(typed)
	return id, true, why
}

// customerID is the customer a form names: the one picked, else the one
// typed (typedCustomer); or why there is none.
func (s *Server) customerID(ctx context.Context, m me, typed string) (uuid.UUID, i18n.Key) {
	if id, picks, why := s.pickedCustomer(ctx, m, typed, false); picks {
		return id, why
	}
	return s.typedCustomer(ctx, typed)
}

// pickedCustomerOf is pickedCustomer's customer with its number and
// name, for a page that shows them: read by its id where the person
// reads partners, else the number picked alone.
func (s *Server) pickedCustomerOf(ctx context.Context, m me, typed string, filter bool) (customer gen.BusinessPartner, picks bool, why i18n.Key) {
	id, picks, why := s.pickedCustomer(ctx, m, typed, filter)
	if !picks || why != "" {
		return gen.BusinessPartner{}, picks, why
	}
	if b, read := s.partnersByID(ctx, m, "the customer picked", []gen.OptUUID{gen.NewOptUUID(id)})[id]; read {
		return b, true, ""
	}
	return gen.BusinessPartner{ID: id, Number: typed}, true, ""
}
