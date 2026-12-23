package sales

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A sales order's ship-to, bill-to and payer parties (V251; ADR-0067 As
// built V251): taken when the order is created from the customer's sales
// data in the company (V230), the parties the request names or else each
// function's default, the customer itself where the sales data name none,
// and kept as created.

// OrderParties are an order's ship-to, bill-to and payer parties.
type OrderParties struct {
	ShipTo, BillTo, Payer uuid.UUID
}

// all are the parties in the order ship-to, bill-to, payer.
func (p OrderParties) all() []uuid.UUID { return []uuid.UUID{p.ShipTo, p.BillTo, p.Payer} }

// partyChoice is a function's party as the request names it, nil for its
// default, with the request's field that names it.
type partyChoice struct {
	function, field string
	given           *uuid.UUID
	set             *uuid.UUID
}

// orderParties are the order's parties: for each function the one the
// request names, which must be one of the sales data's parties of the
// function or, when they name none, the customer itself (422
// request.validation_failed, field code not_a_party); else the
// function's default party, the customer itself when there is none. A
// party other than the customer, named or the default, is checked now as
// the function needs it (functionParty), its refusal naming the field
// and the party's number: its status when the sales data named it is not
// relied on (ADR-0067 As built V230, decision 7).
func (e *Endpoints) orderParties(ctx context.Context, tx pgx.Tx, le tenancy.Entity, customer uuid.UUID, in OrderInput) (OrderParties, error) {
	fs, err := customerFunctions(ctx, tx, le.ID, customer)
	if err != nil {
		return OrderParties{}, err
	}
	var out OrderParties
	for _, c := range []partyChoice{{FunctionShipTo, "ship_to_id", in.ShipTo, &out.ShipTo}, {FunctionBillTo, "bill_to_id", in.BillTo, &out.BillTo},
		{FunctionPayer, "payer_id", in.Payer, &out.Payer}} {
		party, err := choose(fs, c, customer)
		if err != nil {
			return OrderParties{}, err
		}
		what := c.function + " party"
		if c.given == nil {
			what = "default " + what
		}
		if party != customer {
			if _, err := e.functionParty(ctx, le, c.field, what, PartnerFunction{Function: c.function, PartnerID: party}); err != nil {
				return OrderParties{}, err
			}
		}
		*c.set = party
	}
	return out, nil
}

// choose is the function's party: the one the request names, if the
// sales data allow it, else the default.
func choose(fs []PartnerFunction, c partyChoice, customer uuid.UUID) (uuid.UUID, error) {
	allowed, def := []uuid.UUID{}, customer
	for _, f := range fs {
		if f.Function != c.function {
			continue
		}
		allowed = append(allowed, f.PartnerID)
		if f.Default {
			def = f.PartnerID
		}
	}
	if len(allowed) == 0 {
		allowed = []uuid.UUID{customer}
	}
	switch {
	case c.given == nil:
		return def, nil
	case slices.Contains(allowed, *c.given):
		return *c.given, nil
	}
	return uuid.Nil, invalidFunction(c.field, "not_a_party", "the customer's sales data in the company do not name this party as its "+c.function+
		" party, nor the customer itself when they name none")
}

// customerFunctions are the current partner functions of the customer's
// sales data in the company, none without sales data.
func customerFunctions(ctx context.Context, tx pgx.Tx, le, customer uuid.UUID) ([]PartnerFunction, error) {
	rows, _ := tx.Query(ctx, `SELECT f.function, f.partner_id, f.partner_number, f.is_default FROM sales.customer_partner_function f
		JOIN sales.customer_sales_data d ON d.tenant_id = f.tenant_id AND d.id = f.sales_data_id
		WHERE d.legal_entity_id = $1 AND d.customer_id = $2 AND f.until_version IS NULL`, le, customer)
	fs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PartnerFunction, error) {
		var f PartnerFunction
		return f, row.Scan(&f.Function, &f.PartnerID, &f.PartnerNumber, &f.Default)
	})
	if err != nil {
		return nil, fmt.Errorf("sales: the partner functions of customer %s in company %s: %w", customer, le, err)
	}
	return fs, nil
}
