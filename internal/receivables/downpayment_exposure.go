package receivables

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// AdvanceTax is what the customer's received down payments in the company
// still hold of the output tax their receipts charged, in the company's
// currency as booked, positive, keyed by the special G/L item each has
// open now (openItem); a down payment without tax left is not named. The
// credit exposure counts a received advance at the gross amount received,
// the product owner's rule of 2026-12-05 (ADR-0063 As built A011): its
// special item, booked net of that tax, and the tax left of it. Only a
// down payment received and not cleared whole has a special item open; a
// cleared part is the customer's ordinary credit, tax included, and a
// reversed receipt leaves nothing. The legal entity is not checked
// against the caller's companies: the caller's context does that, as it
// does for the ledger's open items.
func (e *Endpoints) AdvanceTax(ctx context.Context, legalEntity, customer uuid.UUID) (map[ledger.ItemRef]money.Minor, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, downPaymentSelect+` WHERE d.legal_entity_id = $1 AND d.customer_id = $2 AND d.status = $3`,
		legalEntity, customer, DownPaymentReceived)
	received, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (DownPayment, error) { return scanDownPayment(r) })
	if err != nil {
		return nil, fmt.Errorf("receivables: received down payments of customer %s in legal entity %s: %w", customer, legalEntity, err)
	}
	tax := make(map[ledger.ItemRef]money.Minor, len(received))
	for _, d := range received {
		left, err := e.TaxItems.DownPaymentTaxLeft(ctx, d.receivedBy(), d.clearedBy())
		if err != nil {
			return nil, fmt.Errorf("receivables: tax left of customer down payment %s: %w", d.DocumentNumber, err)
		}
		if left != 0 {
			tax[d.openItem()] = left
		}
	}
	return tax, nil
}
