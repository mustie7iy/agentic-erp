package payables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Posted lists a company's posted supplier invoices, credit memos and
// subsequent debits and credits dated from through to, each with its
// items, in the request's transaction, by date, document number and id:
// the purchases the tax filing context's FTA VAT Audit File lists
// (ADR-0061 As built T65g). A reversed document is not listed. The caller
// applies company access.
func (Invoices) Posted(ctx context.Context, legalEntity uuid.UUID, from, to time.Time) ([]Invoice, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, invoiceSelect+` WHERE i.legal_entity_id = $1 AND i.status = 'posted' AND i.invoice_date BETWEEN $2 AND $3
		ORDER BY i.invoice_date, i.document_number, i.id`, legalEntity, from, to)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invoice, error) { return scanInvoice(r) })
	if err != nil {
		return nil, fmt.Errorf("payables: list the posted invoices of %s with their items: %w", legalEntity, err)
	}
	return out, nil
}
