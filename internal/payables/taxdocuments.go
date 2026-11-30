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
// (ADR-0061 As built T65g); one reversed since is listed too, as it was
// posted. The caller applies company access.
func (Invoices) Posted(ctx context.Context, legalEntity uuid.UUID, from, to time.Time) ([]Invoice, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, invoiceSelect+` WHERE i.legal_entity_id = $1 AND i.status IN ('posted', 'reversed') AND i.invoice_date BETWEEN $2 AND $3
		ORDER BY i.invoice_date, i.document_number, i.id`, legalEntity, from, to)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invoice, error) { return scanInvoice(r) })
	if err != nil {
		return nil, fmt.Errorf("payables: list the posted invoices of %s with their items: %w", legalEntity, err)
	}
	return out, nil
}

// Reversed lists a company's reversed supplier documents dated on or
// before a day whose reversal entry is of a fiscal year from a given one,
// each with its items, by date, document number and id: those whose
// reversal the FTA VAT Audit File of a period may list, by the reversal
// entry's posting date (ADR-0061 As built T65g), which the ledger gives;
// the year bounds the read to the period's years. The caller applies
// company access.
func (Invoices) Reversed(ctx context.Context, legalEntity uuid.UUID, fromYear int16, through time.Time) ([]Invoice, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, invoiceSelect+` WHERE i.legal_entity_id = $1 AND i.status = 'reversed' AND i.invoice_date <= $2
		AND i.reversal_entry_year >= $3 ORDER BY i.invoice_date, i.document_number, i.id`, legalEntity, through, fromYear)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invoice, error) { return scanInvoice(r) })
	if err != nil {
		return nil, fmt.Errorf("payables: list the reversed invoices of %s with their items: %w", legalEntity, err)
	}
	return out, nil
}
