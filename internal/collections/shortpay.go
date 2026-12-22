package collections

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// Payments reads an incoming payment of a company the caller may act in
// (receivables context, V078): the residual items a short payment left
// open, from which a dispute case is opened. Another company's payment,
// or none, is not found (404).
type Payments interface {
	Payment(ctx context.Context, id uuid.UUID) (receivables.IncomingPayment, error)
}

// CasePayment is the incoming payment a dispute case was opened from
// (V078): its id and document number.
type CasePayment struct {
	ID     uuid.UUID
	Number string
}

// shortPaid are the items of a case opened from a customer's short
// payment (V078, ADR-0065 As built V078): the residual items the payment
// left of the payer's items it paid in part, the payment's own
// application's and its credit on account's (ResidualRef), each disputed
// in full of what is still owed of it (residualItems). A request naming
// items as well is refused (collections.items_or_item); a payment of
// another company, or none, is a wrong reference; the residuals of other
// customers the payment paid (T75h) are theirs, each a case of its own.
func (e *Endpoints) shortPaid(ctx context.Context, req *gen.DisputeCaseCreate) ([]CaseItemInput, *CasePayment, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, nil, err
	}
	if len(req.Items) > 0 || req.FiscalYear.Set || req.JournalEntryID.Set || req.LineNo.Set || req.DisputedAmount.Set {
		return nil, nil, problem.Invalid("collections.items_or_item", "incoming_payment_id", "A dispute case opened from an incoming payment "+
			"takes the payment's residual items; it names no items of its own.")
	}
	v, err := e.Payments.Payment(ctx, req.IncomingPaymentID.Value)
	if err == nil && v.LegalEntityID != req.LegalEntityID {
		err = problem.NotFoundOf("incoming payment") // another company's payment is not this case's
	}
	if err != nil {
		return nil, nil, fmt.Errorf("collections: incoming payment of a dispute case: %w", problem.Reference(err, "incoming_payment_id", "incoming payment",
			"no incoming payment of the company with this id"))
	}
	items, err := e.residualItems(ctx, tx, v)
	if err != nil {
		return nil, nil, err
	}
	return items, &CasePayment{ID: v.ID, Number: v.DocumentNumber}, nil
}

// residualItems are the payer's residual items of payment v that are
// still open, each at what is still owed of it: its open amount less what
// resolved cases accepted of it (stillOwed's rule), those owing nothing
// left out. More open residuals than a case holds are refused
// (collections.too_many_short_items) and none still owed
// (collections.no_short_payment), both naming incoming_payment_id.
func (e *Endpoints) residualItems(ctx context.Context, tx pgx.Tx, v receivables.IncomingPayment) ([]CaseItemInput, error) {
	var open []ledger.ReceivableItem
	for _, it := range v.Items {
		ref, ok := v.ResidualRef(it)
		if !ok || it.CustomerID != v.CustomerID {
			continue
		}
		item, ok, err := e.OpenItems.ReceivableItem(ctx, v.LegalEntityID, ref)
		if err != nil {
			return nil, fmt.Errorf("collections: residual item of incoming payment %s: %w", v.DocumentNumber, err)
		}
		if ok && item.Amount > 0 {
			open = append(open, item)
		}
	}
	if len(open) > MaxCaseItems {
		return nil, problem.Invalid("collections.too_many_short_items", "incoming_payment_id", fmt.Sprintf("Incoming payment %s left its "+
			"customer %d residual items still open; a dispute case holds at most %d: open cases on them by naming the items.", v.DocumentNumber,
			len(open), MaxCaseItems))
	}
	refs := make([]ledger.ItemRef, len(open))
	for i, it := range open {
		refs[i] = it.ItemRef
	}
	accepted, err := acceptedSoFar(ctx, tx, refs, uuid.Nil)
	if err != nil {
		return nil, fmt.Errorf("collections: residual items of incoming payment %s: %w", v.DocumentNumber, err)
	}
	var items []CaseItemInput
	for i, it := range open {
		if owed := it.Amount - accepted[i]; owed > 0 { // accepted is at most the item's amount
			items = append(items, CaseItemInput{Item: it.ItemRef, Amount: owed.Plain(it.Exponent), Currency: it.Currency})
		}
	}
	if len(items) == 0 {
		return nil, problem.Invalid("collections.no_short_payment", "incoming_payment_id", "Incoming payment "+v.DocumentNumber+
			" left its customer no residual item that is still owed: nothing of it is short to dispute.")
	}
	return items, nil
}

// paymentID and paymentNumber are the columns of the payment a case is
// opened from, NULL for none.
func paymentID(p *CasePayment) *uuid.UUID {
	if p == nil {
		return nil
	}
	return &p.ID
}

func paymentNumber(p *CasePayment) *string {
	if p == nil {
		return nil
	}
	return &p.Number
}
