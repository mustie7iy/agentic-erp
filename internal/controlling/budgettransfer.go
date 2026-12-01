package controlling

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A budget transferred between two internal orders (ADR-0064 As built
// T60r): an amount of one order's budget, overall or of a fiscal year's,
// moves to another order of the same company, whose local currency both
// budgets are in. No new rule: the sender gives the amount as a return
// gives it (moved: never below the order's actual costs, overall or in
// the year, nor below its annual budgets' total) and the receiver takes
// it as a supplement does; each side is one change of its budget, of kind
// transfer_out or transfer_in, naming the transfer and the other order,
// written, audited and published as every change is (writeBudget). Both
// orders are held FOR UPDATE in id order, the order postings take them in
// FOR SHARE (orderbalances.go), so two transfers between the same orders
// in opposite directions, or a transfer and a posting to both, wait
// rather than deadlock.

// transferSide is one order of a transfer: the order, its budget as read
// and the move asked of it.
type transferSide struct {
	order  Order
	before orderBudget
	move   budgetMove
}

// CreateInternalOrderBudgetTransfer implements POST
// /v1/internal-orders/{id}/budget-transfers: the order of the path sends,
// at the version of its budget the caller read; both sides are written in
// the request's transaction or neither.
func (e *Endpoints) CreateInternalOrderBudgetTransfer(ctx context.Context, req *gen.InternalOrderBudgetTransferCreate,
	params gen.CreateInternalOrderBudgetTransferParams) (gen.CreateInternalOrderBudgetTransferRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	sender, receiver, err := e.transferSides(ctx, tx, params, req)
	if err != nil {
		return nil, err
	}
	transfer := uuid.Must(uuid.NewV7())
	text := apitypes.Ptr[string](req.Text)
	var changes [2]budgetChange
	for i, s := range []struct{ side, other transferSide }{{sender, receiver}, {receiver, sender}} {
		next, err := e.moved(ctx, s.side.move, s.side.before)
		if err != nil {
			return nil, err
		}
		if err := figuresHold(ctx, tx, s.side.move, s.side.before, next); err != nil {
			return nil, err
		}
		m := s.side.move
		if _, changes[i], err = writeBudget(ctx, tx, p, budgetWrite{order: m.order, currency: m.currency, exp: m.exp, kind: m.kind, text: text, year: m.year,
			before: s.side.before, next: next, transfer: &transfer, counterpart: &s.other.order}); err != nil {
			return nil, err
		}
	}
	toAPI := changeToAPI(sender.move.currency, sender.move.exp)
	return &gen.InternalOrderBudgetTransferHeaders{ETag: gen.NewOptString(etag.Format(changes[0].Version)),
		Response: gen.InternalOrderBudgetTransfer{Sending: toAPI(changes[0]), Receiving: toAPI(changes[1])}}, nil
}

// transferSides reads the two orders of a transfer under their locks and
// their budgets, checks the caller's version of the sender's and what
// both budgets need, and states each side's move.
func (e *Endpoints) transferSides(ctx context.Context, tx pgx.Tx, params gen.CreateInternalOrderBudgetTransferParams,
	req *gen.InternalOrderBudgetTransferCreate) (transferSide, transferSide, error) {
	if req.ReceivingInternalOrderID == params.ID {
		return transferSide{}, transferSide{}, receiverInvalid("same_order", "another order than the sending one")
	}
	if err := lockOrders(ctx, tx, []uuid.UUID{params.ID, req.ReceivingInternalOrderID}); err != nil {
		return transferSide{}, transferSide{}, err
	}
	sender, le, exp, err := e.orderInCompany(ctx, tx, params.ID, false, orderNotFound)
	if err != nil {
		return transferSide{}, transferSide{}, err
	}
	receiver, err := e.receivingOrder(ctx, tx, req.ReceivingInternalOrderID, le)
	if err != nil {
		return transferSide{}, transferSide{}, err
	}
	s, r := transferSide{order: sender}, transferSide{order: receiver}
	if s.before, err = budgetOf(ctx, tx, sender.ID); err != nil {
		return transferSide{}, transferSide{}, err
	}
	if err := etag.IfMatch(params.IfMatch)(s.before.Version); err != nil {
		return transferSide{}, transferSide{}, err
	}
	if r.before, err = budgetOf(ctx, tx, receiver.ID); err != nil {
		return transferSide{}, transferSide{}, err
	}
	amount, err := budgetAmount("amount", req.Amount, le.LocalCurrency, exp, true)
	if err != nil {
		return transferSide{}, transferSide{}, err
	}
	move := budgetMove{le: le.ID, currency: le.LocalCurrency, exp: exp, amount: amount}
	if y, ok := req.FiscalYear.Get(); ok {
		year := int16(y) // the contract holds the year to 1900-2999
		move.year = &year
	}
	s.move, r.move = move, move
	s.move.order, s.move.kind = sender, changeTransferOut
	r.move.order, r.move.kind = receiver, changeTransferIn
	for _, side := range []transferSide{s, r} {
		if err := side.budgetable(); err != nil {
			return transferSide{}, transferSide{}, err
		}
	}
	return s, r, nil
}

// receivingOrder reads the receiver of a transfer, which its row lock
// already holds: an order of the sender's company. One that does not
// exist, or of a company the caller may not act in, is unknown.
func (e *Endpoints) receivingOrder(ctx context.Context, tx pgx.Tx, id uuid.UUID, sender tenancy.Entity) (Order, error) {
	receiver, le, _, err := e.orderInCompany(ctx, tx, id, false, func() error {
		return receiverInvalid("unknown", "an internal order of the sending order's legal entity")
	})
	if err != nil {
		return Order{}, err
	}
	if le.ID != sender.ID {
		return Order{}, receiverInvalid("other_legal_entity", "an internal order of the sending order's legal entity, "+sender.ID.String())
	}
	return receiver, nil
}

// budgetable refuses a side whose budget the transfer cannot change, by
// the rules of a supplement and a return: a budget never set, or one
// without annual budgets for a fiscal year's transfer. Each refusal names
// the order.
func (s transferSide) budgetable() error {
	which := "The sending internal order " + s.order.Code
	if s.move.kind == changeTransferIn {
		which = "The receiving internal order " + s.order.Code
	}
	if s.before.Version == 0 {
		return problem.Conflict("controlling.order_budget_missing", which+" has no budget to transfer; set its budget first.")
	}
	if s.move.year != nil && len(s.before.Annual) == 0 {
		return problem.Conflict("controlling.order_budget_annual_missing", fmt.Sprintf(
			"%s has no annual budgets; give it annual budgets first, or transfer the overall budget.", which))
	}
	return nil
}

// receiverInvalid is the refusal of a transfer's receiving order.
func receiverInvalid(code, message string) *problem.Problem {
	return problem.Unprocessable("controlling.order_budget_invalid", "The budget is not transferred to that order.",
		problem.FieldError{Field: "receiving_internal_order_id", Code: code, Message: message})
}

// lockOrders holds the orders FOR UPDATE in id order, the order every
// writer that holds several orders takes them in (a settlement run's
// reversal, a budget transfer), so two such writers never deadlock.
// Orders that do not exist are passed over; the caller reads each.
func lockOrders(ctx context.Context, tx pgx.Tx, orders []uuid.UUID) error {
	rows, _ := tx.Query(ctx, `SELECT o.id FROM controlling.internal_order o WHERE o.id = ANY($1) ORDER BY o.id FOR UPDATE OF o`, orders)
	_, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return errs.Wrapf(err, "controlling: lock %d orders", len(orders))
}
