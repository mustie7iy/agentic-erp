package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The tax invoice of an advance (A005; ADR-0061 As built A005): where the
// company's down payment rule issues one (config.AdvanceTaxInvoice, from
// its country pack), the final invoice's e-invoice states the advances
// cleared against it as they stood when it was rendered, and it is final.
// So, once it is, no advance is cleared against the invoice and no
// clearing is reversed: the e-invoice, the ledger and the return would
// tell different stories. The e-invoicing context answers through
// EInvoices; ClearedAdvances is what it reads, and reads again under the
// invoice's row lock before it keeps the e-invoice, so a render and a
// clearing of one invoice take turns.

// EInvoices says whether a customer document's e-invoice is final:
// rendered valid, its XML kept for the customer and the tax authority
// (the e-invoicing context, adapted in internal/app). Such an invoice's
// advances are not cleared or reset (A005), and it is corrected by a
// credit memo, not reversed (V001).
type EInvoices interface {
	Final(ctx context.Context, customerDocument uuid.UUID) (bool, error)
}

// ClearedAdvance is a clearing in force of an advance against an invoice:
// the down payment, its number and the date its receipt posted (its tax
// invoice's), its tax code, what the clearing took, tax included, and the
// tax, and the clearing's entry.
type ClearedAdvance struct {
	DownPaymentID uuid.UUID
	DownPayment   string
	ReceivedOn    time.Time
	TaxCode       *string
	Amount, Tax   money.Minor
	EntryYear     int16
	EntryID       uuid.UUID
}

// ClearedAdvances are the advances cleared against the invoice and in
// force, by their receipt's date and number. lock reads them after the
// invoice's row is locked FOR SHARE: a clearing, which locks it FOR
// UPDATE, then waits for the reader's transaction, and the reader for a
// clearing's.
func ClearedAdvances(ctx context.Context, invoice uuid.UUID, lock bool) ([]ClearedAdvance, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	if lock {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM receivables.customer_invoice WHERE id = $1 FOR SHARE`, invoice); err != nil {
			return nil, fmt.Errorf("receivables: lock invoice %s for its advances: %w", invoice, err)
		}
	}
	rows, _ := tx.Query(ctx, `SELECT d.id, d.document_number, d.posting_date, d.tax_code, c.amount, c.tax_amount, c.entry_year, c.entry_id
		FROM receivables.down_payment_clearing c JOIN receivables.down_payment d ON d.tenant_id = c.tenant_id AND d.id = c.down_payment_id
		WHERE c.invoice_id = $1 AND c.status = 'active' ORDER BY d.posting_date, d.document_number, c.created_at, c.id`, invoice)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ClearedAdvance, error) {
		var a ClearedAdvance
		return a, r.Scan(&a.DownPaymentID, &a.DownPayment, &a.ReceivedOn, &a.TaxCode, &a.Amount, &a.Tax, &a.EntryYear, &a.EntryID)
	})
	if err != nil {
		return nil, fmt.Errorf("receivables: advances cleared against invoice %s: %w", invoice, err)
	}
	return out, nil
}

// einvoiceFinal refuses a clearing's change against the invoice while
// the company issues tax invoices for advances and the invoice's
// e-invoice is final (409 receivables.einvoice_final).
func (e *Endpoints) einvoiceFinal(ctx context.Context, company uuid.UUID, v Invoice, change string) error {
	le, _, err := e.LegalEntities.Entity(ctx, company) // a stored down payment's company exists
	if err != nil {
		return fmt.Errorf("receivables: company of invoice %s: %w", v.DocumentNumber, err)
	}
	rule, err := e.downPaymentRule(ctx, le)
	if err != nil || rule == nil || rule.TaxInvoice == nil {
		return err
	}
	if e.EInvoices == nil {
		return fmt.Errorf("receivables: company %s issues tax invoices for advances, but no e-invoices are wired", le.Code)
	}
	final, err := e.EInvoices.Final(ctx, v.ID)
	if err != nil {
		return fmt.Errorf("receivables: e-invoice of invoice %s: %w", v.DocumentNumber, err)
	}
	if final {
		return problem.Conflict("receivables.einvoice_final", "Invoice "+v.DocumentNumber+"'s e-invoice is final and states the advances cleared when it "+
			"was rendered; "+change+" would make the ledger differ from it. Clear the advances before rendering the e-invoice.")
	}
	return nil
}

// ReceivedAdvance is a received down payment as the e-invoice worklist
// reads it: number, receipt date, customer and amount.
type ReceivedAdvance struct {
	ID         uuid.UUID
	Number     string
	ReceivedOn time.Time
	CustomerID uuid.UUID
	Currency   string
	Exponent   int
	Amount     money.Minor
}

// ReceivedAdvances are the company's down payments received from through
// to (by their receipt's posting date) and not reversed, by date and id.
func ReceivedAdvances(ctx context.Context, legalEntity uuid.UUID, from, to time.Time) ([]ReceivedAdvance, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT d.id, d.document_number, d.posting_date, d.customer_id, d.currency, c.exponent, d.amount
		FROM receivables.down_payment d JOIN ref.currency c ON c.code = d.currency
		WHERE d.legal_entity_id = $1 AND d.status IN ('received', 'cleared') AND d.posting_date BETWEEN $2 AND $3
		ORDER BY d.posting_date, d.id`, legalEntity, from, to)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReceivedAdvance, error) {
		var a ReceivedAdvance
		return a, r.Scan(&a.ID, &a.Number, &a.ReceivedOn, &a.CustomerID, &a.Currency, &a.Exponent, &a.Amount)
	})
	if err != nil {
		return nil, fmt.Errorf("receivables: advances received by company %s: %w", legalEntity, err)
	}
	return out, nil
}
