package receivables

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A received down payment is cleared against the customer's final
// invoice (SAP F-39), whole or in part, by one AB entry per clearing
// (ledger.Postings.ClearCustomerDownPayment): the part cleared, tax
// included, moves from the special G/L item to the customer's ordinary
// account under the invoice's terms, where it nets against the invoice
// when the customer pays the rest, and the output tax the down payment
// bore on that part is taken back, since the invoice charges the whole
// supply's tax. A part takes the tax left in proportion to what is left,
// the last part exactly the tax left, so the parts add up to the down
// payment's tax. The latest clearing in force is reversed first.

// DownPaymentClearingDocumentType is the journal document type of a
// clearing's transfer (SAP AB).
const DownPaymentClearingDocumentType = "AB"

// Clearing statuses.
const (
	ClearingActive = "active"
	ClearingReset  = "reset"
)

// DownPaymentClearing is a clearing of a down payment against an invoice:
// the amount cleared, tax included, and the tax taken back, the AB entry
// and whether its line 2 is what stays open of the down payment; a reset
// clearing names the reversal of its entry.
type DownPaymentClearing struct {
	ID            uuid.UUID   `json:"id"`
	InvoiceID     uuid.UUID   `json:"invoice_id"`
	InvoiceNumber string      `json:"invoice_number"`
	Amount        money.Minor `json:"amount"`
	TaxAmount     money.Minor `json:"tax_amount"`
	EntryYear     int16       `json:"entry_year"`
	EntryID       uuid.UUID   `json:"entry_id"`
	PostingDate   time.Time   `json:"posting_date"`
	Residual      bool        `json:"residual"`
	Status        string      `json:"status"`
	ResetEntryID  *uuid.UUID  `json:"reset_entry_id"`
}

// DownPaymentClearingInput is a clearing as a client asks for it: the
// invoice, the amount (nil: all that is left of the down payment, or of
// what the invoice can take if less) and the posting date (nil: the
// company's today).
type DownPaymentClearingInput struct {
	InvoiceID   uuid.UUID
	Amount      *Amount
	PostingDate *time.Time
}

// inForce is the latest clearing in force and whether there is one.
func (d DownPayment) inForce() (DownPaymentClearing, bool) {
	for i := len(d.Clearings) - 1; i >= 0; i-- {
		if d.Clearings[i].Status == ClearingActive {
			return d.Clearings[i], true
		}
	}
	return DownPaymentClearing{}, false
}

// left is what of the down payment no clearing in force took, and of its
// tax: both stored, so in range.
func (d DownPayment) left() (amount, tax money.Minor) {
	amount, tax = d.Amount, d.TaxAmount
	for _, c := range d.Clearings {
		if c.Status == ClearingActive {
			amount, tax = amount-c.Amount, tax-c.TaxAmount
		}
	}
	return amount, tax
}

// openItem is the down payment's special G/L item open now: what the
// latest clearing in force left, else the receiving entry's.
func (d DownPayment) openItem() ledger.ItemRef {
	if c, ok := d.inForce(); ok {
		return ledger.ItemRef{FiscalYear: c.EntryYear, EntryID: c.EntryID, LineNo: 2}
	}
	return ledger.ItemRef{FiscalYear: *d.EntryYear, EntryID: *d.EntryID, LineNo: 2}
}

// receivedBy is the entry that received the down payment and clearedBy
// the entries of its clearings in force (LineNo unused): what of its tax
// is left to take back (ledger.TaxItems.DownPaymentTaxLeft).
func (d DownPayment) receivedBy() ledger.ItemRef {
	return ledger.ItemRef{FiscalYear: *d.EntryYear, EntryID: *d.EntryID}
}

func (d DownPayment) clearedBy() []ledger.ItemRef {
	var cleared []ledger.ItemRef
	for _, c := range d.Clearings {
		if c.Status == ClearingActive {
			cleared = append(cleared, ledger.ItemRef{FiscalYear: c.EntryYear, EntryID: c.EntryID})
		}
	}
	return cleared
}

// ClearDownPayment clears the received down payment, whole or in part,
// against a posted invoice of its company, customer and currency.
func (e *Endpoints) ClearDownPayment(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in DownPaymentClearingInput) (DownPayment, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return DownPayment{}, err
	}
	d, err := e.lockedDownPayment(ctx, tx, id, ifMatch, "clear", DownPaymentReceived)
	if err != nil {
		return DownPayment{}, err
	}
	v, err := clearedInvoice(ctx, tx, d, in.InvoiceID)
	if err != nil {
		return DownPayment{}, err
	}
	if err := e.einvoiceFinal(ctx, d.LegalEntityID, v, "a clearing"); err != nil {
		return DownPayment{}, err
	}
	part, err := clearingPart(ctx, tx, d, v, in.Amount)
	if err != nil {
		return DownPayment{}, err
	}
	c, err := e.postClearing(ctx, d, v, part, in.PostingDate)
	if err != nil {
		return DownPayment{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.down_payment_clearing (tenant_id, id, down_payment_id, invoice_id, amount, tax_amount, entry_year,
			entry_id, posting_date, residual, status, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12)`,
		p.TenantID, c.ID, d.ID, v.ID, c.Amount, c.TaxAmount, c.EntryYear, c.EntryID, c.PostingDate, c.Residual, ClearingActive, p.ID); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: record clearing of down payment %s: %w", d.DocumentNumber, err)
	}
	status := DownPaymentReceived
	if !c.Residual {
		status = DownPaymentCleared
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.down_payment SET status = $2, version = version + 1, updated_by = $3 WHERE id = $1`,
		d.ID, status, p.ID); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: clear customer down payment %s: %w", d.DocumentNumber, err)
	}
	return e.recordDownPayment(ctx, tx, d.ID, "clear", &d.Status, c.ID)
}

// clearedInvoice is the invoice to clear against, under its row lock
// (taken after the down payment's, ADR-0008): a posted invoice, not a
// memo, of the down payment's company, customer and currency.
func clearedInvoice(ctx context.Context, tx pgx.Tx, d DownPayment, id uuid.UUID) (Invoice, error) {
	v, err := get(ctx, tx, id, true)
	if err != nil {
		return Invoice{}, problem.Reference(err, "customer_invoice_id", "customer invoice", "a posted invoice of the down payment's customer")
	}
	if v.Kind != KindInvoice || v.Status != Posted || v.LegalEntityID != d.LegalEntityID || v.CustomerID != d.CustomerID || v.Currency != d.Currency {
		return Invoice{}, problem.Invalid("receivables.not_the_customers_invoice", "customer_invoice_id",
			"A down payment clears against a posted invoice of its company and customer in "+d.Currency+"; "+v.DocumentNumber+" is not one.")
	}
	return v, nil
}

// invoiceTaken is what of an invoice's gross is taken by the posted credit
// memos naming it and the down payment clearings in force against it: a
// credit memo gives back the invoice's tax, as a clearing gives back the
// down payment's, so together they never exceed the gross (the invoice's
// row lock, taken by both, holds the sum). Row-level security keeps both
// sums to the tenant's rows (ADR-0003).
const invoiceTaken = `SELECT (SELECT coalesce(sum(gross_amount), 0) FROM receivables.customer_invoice
		WHERE reference_invoice_id = $1 AND status = 'posted' AND kind = 'credit_memo')
	+ (SELECT coalesce(sum(amount), 0) FROM receivables.down_payment_clearing
		WHERE invoice_id = $1 AND status = 'active')`

// clearingAmounts is what a clearing takes, tax included, and the tax.
type clearingAmounts struct {
	amount, tax money.Minor
}

// clearingPart is what the clearing takes: the amount asked for, or all
// that is left of the down payment or that the invoice can still take,
// whichever is less; and the tax of it, the tax left in proportion,
// rounded half away from zero, or all of it with the rest.
func clearingPart(ctx context.Context, tx pgx.Tx, d DownPayment, v Invoice, asked *Amount) (clearingAmounts, error) {
	left, leftTax := d.left()
	var taken money.Minor
	if err := tx.QueryRow(ctx, invoiceTaken, v.ID).Scan(&taken); err != nil {
		return clearingAmounts{}, fmt.Errorf("receivables: down payments and credits against invoice %s: %w", v.DocumentNumber, err)
	}
	room := v.Gross - taken // never more than the gross (down_payment_clearing_exceeds, creditedInvoice)
	amount := min(left, room)
	if asked != nil {
		if asked.Currency != d.Currency {
			return clearingAmounts{}, problem.Invalid("receivables.currency_mismatch", "amount.currency", "The down payment is in "+d.Currency+".")
		}
		var err error
		if amount, err = currency.ParseAmount(asked.Value, asked.Currency, d.Exponent, "amount.amount"); err != nil {
			return clearingAmounts{}, fmt.Errorf("receivables: amount of a down payment clearing: %w", err)
		}
	}
	switch {
	case amount <= 0:
		return clearingAmounts{}, problem.Invalid("receivables.amount_not_positive", "amount.amount",
			"A clearing takes more than zero; invoice "+v.DocumentNumber+" may be cleared in full already.")
	case amount > left:
		return clearingAmounts{}, problem.Invalid("receivables.clearing_exceeds_down_payment", "amount.amount",
			"Down payment "+d.DocumentNumber+" has "+left.Plain(d.Exponent)+" "+d.Currency+" left to clear.")
	case amount > room:
		return clearingAmounts{}, problem.Invalid("receivables.clearing_exceeds_invoice", "amount.amount",
			"Invoice "+v.DocumentNumber+" can take "+room.Plain(d.Exponent)+" "+d.Currency+" more of down payments, after its credit memos and clearings.")
	}
	if amount == left {
		return clearingAmounts{amount: amount, tax: leftTax}, nil
	}
	tax, err := money.Share(leftTax, new(big.Rat).SetInt64(int64(amount)), new(big.Rat).SetInt64(int64(left)))
	return clearingAmounts{amount: amount, tax: tax}, err // a part of less than the whole: in range
}

// postClearing posts the clearing's transfer on the posting date, not
// before the invoice's, and returns the clearing it makes.
func (e *Endpoints) postClearing(ctx context.Context, d DownPayment, v Invoice, part clearingAmounts, postingDate *time.Time) (DownPaymentClearing, error) {
	le, _, err := e.LegalEntities.Entity(ctx, d.LegalEntityID) // a stored down payment's company exists
	if err != nil {
		return DownPaymentClearing{}, fmt.Errorf("receivables: company of customer down payment %s: %w", d.ID, err)
	}
	date, _, err := e.paymentDate(ctx, le, postingDate)
	if err != nil {
		return DownPaymentClearing{}, err
	}
	if date.Before(*v.PostingDate) {
		return DownPaymentClearing{}, problem.Invalid("receivables.clearing_before_invoice", "posting_date",
			"Invoice "+v.DocumentNumber+" posted on "+v.PostingDate.Format(time.DateOnly)+"; its down payments clear on that day or later.")
	}
	c := DownPaymentClearing{ID: uuid.Must(uuid.NewV7()), InvoiceID: v.ID, Amount: part.amount, TaxAmount: part.tax, PostingDate: date}
	text := "Down payment " + d.DocumentNumber + " cleared against " + v.DocumentNumber
	out, err := e.Postings.ClearCustomerDownPayment(ctx, ledger.CustomerDownPaymentClearing{LegalEntityID: d.LegalEntityID, CustomerID: d.CustomerID,
		DownPayment: d.openItem(), Received: d.receivedBy(), Cleared: d.clearedBy(),
		Invoice: ledger.ItemRef{FiscalYear: *v.EntryYear, EntryID: *v.EntryID, LineNo: 1}, Amount: part.amount, Tax: part.tax, Currency: d.Currency,
		DocumentType: DownPaymentClearingDocumentType, PostingDate: date, Reference: d.Reference, HeaderText: &text, SourceContext: "receivables",
		SourceDocumentID: c.ID})
	if err != nil {
		return DownPaymentClearing{}, fmt.Errorf("receivables: clear down payment %s against invoice %s: %w", d.DocumentNumber, v.DocumentNumber, err)
	}
	c.EntryYear, c.EntryID, c.Residual = out.Entry.FiscalYear, out.Entry.ID, out.Residual != nil
	return c, nil
}

// ReverseDownPaymentClearing reverses the down payment's latest clearing
// in force (409 receivables.no_clearing without one): the ledger resets
// its entry's clearing and reverses the entry on its own posting date,
// its tax with it, so the down payment's special item it cleared is open
// again. The ledger refuses while what the entry posted was cleared since
// (409 ledger.clearing_lines_cleared): the customer's payment of the
// invoice, which is reset first.
func (e *Endpoints) ReverseDownPaymentClearing(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (DownPayment, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return DownPayment{}, err
	}
	d, err := e.lockedDownPayment(ctx, tx, id, ifMatch, "reverse a clearing", DownPaymentReceived, DownPaymentCleared)
	if err != nil {
		return DownPayment{}, err
	}
	c, ok := d.inForce()
	if !ok {
		return DownPayment{}, problem.Conflict("receivables.no_clearing", "Down payment "+d.DocumentNumber+" has no clearing in force to reverse.")
	}
	v, err := get(ctx, tx, c.InvoiceID, true) // after the down payment's lock, as a clearing takes them (ADR-0008)
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: invoice %s of down payment %s's clearing: %w", c.InvoiceNumber, d.DocumentNumber, err)
	}
	if err := e.einvoiceFinal(ctx, d.LegalEntityID, v, "reversing the clearing"); err != nil {
		return DownPayment{}, err
	}
	text := "Reversal of the clearing of down payment " + d.DocumentNumber
	reversal, err := e.Postings.ResetClearing(ctx, ledger.ClearingReset{Entry: ledger.ItemRef{FiscalYear: c.EntryYear, EntryID: c.EntryID},
		HeaderText: &text, SourceContext: "receivables", SourceDocumentID: c.ID})
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: reverse clearing %s of down payment %s: %w", c.ID, d.DocumentNumber, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.down_payment_clearing SET status = $2, reset_entry_year = $3, reset_entry_id = $4, version = version + 1,
		updated_by = $5 WHERE id = $1 AND status = $6`, c.ID, ClearingReset, reversal.FiscalYear, reversal.ID, p.ID, ClearingActive); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: reset clearing %s of down payment %s: %w", c.ID, d.DocumentNumber, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.down_payment SET status = $2, version = version + 1, updated_by = $3 WHERE id = $1`,
		d.ID, DownPaymentReceived, p.ID); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: reverse a clearing of customer down payment %s: %w", d.DocumentNumber, err)
	}
	return e.recordDownPayment(ctx, tx, d.ID, "reverse_clearing", &d.Status, c.ID)
}
