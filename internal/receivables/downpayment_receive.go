package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// DownPaymentDocumentType is the journal document type of the entry that
// receives a down payment, a customer payment's (SAP DZ).
const DownPaymentDocumentType = PaymentDocumentType

// ReceiveDownPayment applies the receipt as the requested down payment.
func (e *Endpoints) ReceiveDownPayment(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, r DownPaymentReceipt) (DownPayment, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return DownPayment{}, err
	}
	d, err := e.lockedDownPayment(ctx, tx, id, ifMatch, "receive", DownPaymentRequested)
	if err != nil {
		return DownPayment{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, d.LegalEntityID) // a stored down payment's company exists
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: company of customer down payment %s: %w", id, err)
	}
	received, err := e.postReceipt(ctx, tx, le, d, r)
	if err != nil {
		return DownPayment{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.down_payment SET status = $2, receipt_entry_year = $3, receipt_entry_id = $4, entry_year = $5, entry_id = $6,
		posting_date = $7, version = version + 1, updated_by = $8 WHERE id = $1 AND status = $9`, id, DownPaymentReceived, received.receipt.FiscalYear,
		received.receipt.EntryID, received.entry.FiscalYear, received.entry.ID, received.date, p.ID, DownPaymentRequested); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: receive customer down payment %s: %w", id, err)
	}
	return e.recordDownPayment(ctx, tx, id, "receive", &d.Status)
}

// receivedDownPayment is what receiving a down payment posted: the
// receipt applied, the entry and its posting date.
type receivedDownPayment struct {
	receipt ledger.ItemRef
	entry   ledger.Entry
	date    time.Time
}

// postReceipt posts the entry that applies the receipt as the down
// payment (ledger.Postings.ReceiveDownPayment): an open receipt of the
// company's house banks (openReceipt), in the down payment's currency and
// of its amount, since one receipt pays one down payment whole.
func (e *Endpoints) postReceipt(ctx context.Context, tx pgx.Tx, le tenancy.Entity, d DownPayment, r DownPaymentReceipt) (receivedDownPayment, error) {
	receipt, err := e.openReceipt(ctx, tx, le, r.EntryID)
	if err != nil {
		return receivedDownPayment{}, err
	}
	switch {
	case receipt.Currency != d.Currency:
		return receivedDownPayment{}, problem.Invalid("receivables.currency_mismatch", "receipt_journal_entry_id",
			"The receipt is in "+receipt.Currency+", the down payment in "+d.Currency+".")
	case receipt.Amount != d.Amount:
		return receivedDownPayment{}, problem.Invalid("receivables.receipt_amount_mismatch", "receipt_journal_entry_id",
			"The receipt is "+receipt.Amount.Plain(receipt.Exponent)+" "+receipt.Currency+", the down payment "+d.Amount.Plain(d.Exponent)+": one receipt pays one down payment whole.")
	}
	date, _, err := e.paymentDate(ctx, le, r.PostingDate)
	if err != nil {
		return receivedDownPayment{}, err
	}
	text := "Down payment " + d.DocumentNumber
	entry, err := e.Postings.ReceiveDownPayment(ctx, ledger.CustomerDownPayment{LegalEntityID: le.ID, CustomerID: d.CustomerID, ReceiptAccountID: receipt.AccountID,
		Receipt: receipt.Item, Currency: d.Currency, DocumentType: DownPaymentDocumentType, PostingDate: date, TaxCode: d.TaxCode,
		TaxJurisdiction: d.TaxJurisdiction, Tax: d.TaxAmount, Reference: d.Reference, HeaderText: &text, SourceContext: "receivables", SourceDocumentID: d.ID})
	if err != nil {
		return receivedDownPayment{}, fmt.Errorf("receivables: receive down payment %s with receipt %s: %w", d.DocumentNumber, receipt.Number, err)
	}
	return receivedDownPayment{receipt: receipt.Item, entry: entry, date: date}, nil
}

// ReverseDownPayment undoes the receipt of a down payment with no clearing
// in force (409 receivables.down_payment_cleared otherwise): the ledger resets the entry's clearing, which
// reopens the receipt for another use, and reverses the entry on its own
// posting date, its tax with it (ledger.Postings.ResetClearing). The down
// payment is then reversed, which is final.
func (e *Endpoints) ReverseDownPayment(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (DownPayment, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return DownPayment{}, err
	}
	d, err := e.lockedDownPayment(ctx, tx, id, ifMatch, "reverse", DownPaymentReceived)
	if err != nil {
		return DownPayment{}, err
	}
	if _, ok := d.inForce(); ok {
		return DownPayment{}, problem.Conflict("receivables.down_payment_cleared", "Down payment "+d.DocumentNumber+
			" is cleared in part against an invoice; reverse its clearings first.")
	}
	text := "Reversal of down payment " + d.DocumentNumber
	reversal, err := e.Postings.ResetClearing(ctx, ledger.ClearingReset{Entry: ledger.ItemRef{FiscalYear: *d.EntryYear, EntryID: *d.EntryID}, HeaderText: &text,
		SourceContext: "receivables", SourceDocumentID: d.ID})
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: reverse down payment %s: %w", d.DocumentNumber, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.down_payment SET status = $2, reversal_entry_year = $3, reversal_entry_id = $4, reversal_reason = $5,
		version = version + 1, updated_by = $6 WHERE id = $1 AND status = $7`, id, DownPaymentReversed, reversal.FiscalYear, reversal.ID, reason, p.ID,
		DownPaymentReceived); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: reverse customer down payment %s: %w", id, err)
	}
	return e.recordDownPayment(ctx, tx, id, "reverse", &d.Status)
}
