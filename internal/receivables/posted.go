package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Issued is a posted customer invoice or credit memo as another context
// lists it: its number, kind, date, customer and gross amount in its
// currency (minor units of Currency, whose digits are Exponent).
type Issued struct {
	ID          uuid.UUID
	Number      string
	Kind        string
	InvoiceDate time.Time
	CustomerID  uuid.UUID // the party sold to, the buyer its e-invoice names (ADR-0067 As built V251 billing)
	Currency    string
	Exponent    int
	Gross       money.Minor
}

// IssuedInvoices lists a company's posted customer invoices, credit memos
// and additional tax invoices (a debit memo naming the document it
// corrects and bearing tax, which e-invoicing renders as a tax invoice:
// ADR-0061 As built V307b) dated from through to, in the request's
// transaction, by date and id: the documents the einvoicing context's
// worklist of e-invoices not transmitted reads (ADR-0061 As built E3). A
// reversed document and any other debit memo are not listed. The caller
// applies company access.
func IssuedInvoices(ctx context.Context, legalEntity uuid.UUID, from, to time.Time) ([]Issued, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT i.id, i.document_number, i.kind, i.invoice_date, coalesce(i.sold_to_id, i.customer_id), i.currency, c.exponent, i.gross_amount
		FROM receivables.customer_invoice i JOIN ref.currency c ON c.code = i.currency
		WHERE i.legal_entity_id = $1 AND i.status = 'posted' AND (i.kind IN ('invoice', 'credit_memo')
			OR (i.kind = 'debit_memo' AND i.reference_invoice_id IS NOT NULL AND i.tax_amount <> 0)) AND i.invoice_date BETWEEN $2 AND $3
		ORDER BY i.invoice_date, i.id`, legalEntity, from, to)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Issued, error) {
		var v Issued
		return v, r.Scan(&v.ID, &v.Number, &v.Kind, &v.InvoiceDate, &v.CustomerID, &v.Currency, &v.Exponent, &v.Gross)
	})
	if err != nil {
		return nil, fmt.Errorf("receivables: list the posted documents of %s: %w", legalEntity, err)
	}
	return out, nil
}

// PostedInvoices lists a company's posted customer invoices, debit memos
// and credit memos dated from through to, each with its items, in the
// request's transaction, by date, document number and id: the supplies
// the tax filing context's FTA VAT Audit File lists (ADR-0061 As built
// T65g); one reversed since is listed too, as it was posted. The caller
// applies company access.
func PostedInvoices(ctx context.Context, legalEntity uuid.UUID, from, to time.Time) ([]Invoice, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, invoiceSelect+` WHERE i.legal_entity_id = $1 AND i.status IN ('posted', 'reversed') AND i.invoice_date BETWEEN $2 AND $3
		ORDER BY i.invoice_date, i.document_number, i.id`, legalEntity, from, to)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invoice, error) { return scanInvoice(r) })
	if err != nil {
		return nil, fmt.Errorf("receivables: list the posted documents of %s with their items: %w", legalEntity, err)
	}
	return out, nil
}

// ReversedInvoices lists a company's documents reversed on a day from
// through to (their reversal's posting date), each with its items, by
// that date, document number and id: the reversals the FTA VAT Audit File
// lists (ADR-0061 As built T65g). The caller applies company access.
func ReversedInvoices(ctx context.Context, legalEntity uuid.UUID, from, to time.Time) ([]Invoice, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, invoiceSelect+` WHERE i.legal_entity_id = $1 AND i.status = 'reversed' AND i.reversal_date BETWEEN $2 AND $3
		ORDER BY i.reversal_date, i.document_number, i.id`, legalEntity, from, to)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invoice, error) { return scanInvoice(r) })
	if err != nil {
		return nil, fmt.Errorf("receivables: list the documents of %s reversed from %s: %w", legalEntity, from.Format(time.DateOnly), err)
	}
	return out, nil
}
