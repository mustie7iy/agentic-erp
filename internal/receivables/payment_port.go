package receivables

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
)

// Payment is an incoming payment of a company the caller may act in, as
// collections reads it to open a dispute case from a short payment (V078,
// ADR-0065 As built V078): GetPayment, answered by the endpoints the
// composition root wires as collections.Payments.
func (e *Endpoints) Payment(ctx context.Context, id uuid.UUID) (IncomingPayment, error) {
	return GetPayment(ctx, id)
}

// ResidualRef is the open item the payment left of its item it, paid in
// part (T75f): a line of the clearing entry of the application that
// applied it, the payment's own or that of its credit on account (T75g);
// false for an item paid in full or written off.
func (v IncomingPayment) ResidualRef(it PaymentItem) (ledger.ItemRef, bool) {
	if it.ResidualLineNo == nil {
		return ledger.ItemRef{}, false
	}
	year, entry := v.clearing(it.ApplicationNo)
	return ledger.ItemRef{FiscalYear: year, EntryID: entry, LineNo: *it.ResidualLineNo}, true
}
