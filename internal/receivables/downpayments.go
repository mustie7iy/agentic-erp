package receivables

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tax"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Customer down payments (V005; ADR-0063 As built V005, ADR-0037 As built
// V005): an advance a customer pays before the final invoice. A request
// (SAP F-37) is a noted item outside the ledger, which moves no value; the
// receipt a bank statement posted is applied as the down payment (SAP
// F-29) by one DZ entry, which clears the receipt and credits the
// customer's special G/L item A on the company's customer_down_payment
// account net of tax, with the output tax the receipt includes: an
// advance is never an ordinary payment on account, so dunning, the
// liquidity forecast and incoming payments leave it alone. Whether it
// bears tax at receipt is the country's rule, which the country pack
// brings (config.TaxSettings.DownPayments), never this code's.

// Down payment statuses.
const (
	DownPaymentRequested = "requested"
	DownPaymentReceived  = "received"
	DownPaymentCleared   = "cleared"
	DownPaymentCancelled = "cancelled"
	DownPaymentReversed  = "reversed"
)

// DownPaymentNumberRange is the number range object of customer down
// payments.
const DownPaymentNumberRange = "customer_down_payment"

// DownPayment is a customer's down payment.
type DownPayment struct {
	ID              uuid.UUID
	DocumentNumber  string // from the customer_down_payment range of the due date's fiscal year
	LegalEntityID   uuid.UUID
	CustomerID      uuid.UUID
	Currency        string
	Exponent        int
	Amount          money.Minor // what the customer pays, tax included
	TaxCode         *string
	TaxJurisdiction *string
	TaxAmount       money.Minor // the output tax the amount includes
	DueDate         time.Time
	Reference       *string
	Status          string
	CancelReason    *string
	// ReceiptYear and ReceiptEntryID are the receipt applied; EntryYear,
	// EntryID and PostingDate the DZ entry that applied it.
	ReceiptYear    *int16
	ReceiptEntryID *uuid.UUID
	EntryYear      *int16
	EntryID        *uuid.UUID
	PostingDate    *time.Time
	// ReversalYear, ReversalEntryID and ReversalReason are the reversal
	// of that entry, which reopened the receipt.
	ReversalYear    *int16
	ReversalEntryID *uuid.UUID
	ReversalReason  *string
	// Clearings are its clearings against final invoices, in force or
	// reset, oldest first (DownPaymentClearing).
	Clearings []DownPaymentClearing
	Version   int32
	CreatedAt time.Time
	CreatedBy uuid.UUID
	UpdatedAt time.Time
	UpdatedBy uuid.UUID
}

// DownPaymentInput is a down payment request as a client sends it.
type DownPaymentInput struct {
	LegalEntityID   uuid.UUID
	CustomerID      uuid.UUID
	Amount          Amount
	TaxCode         *string
	TaxJurisdiction *string
	DueDate         time.Time
	Reference       *string
}

// DownPaymentReceipt is the receipt a down payment is received with and
// the date its entry posts on (nil: the company's today).
type DownPaymentReceipt struct {
	EntryID     uuid.UUID
	PostingDate *time.Time
}

const downPaymentSelect = `SELECT d.id, d.document_number, d.legal_entity_id, d.customer_id, d.currency, c.exponent, d.amount, d.tax_code, d.tax_jurisdiction,
		d.tax_amount, d.due_date, d.reference, d.status, d.cancel_reason, d.receipt_entry_year, d.receipt_entry_id, d.entry_year, d.entry_id, d.posting_date,
		d.reversal_entry_year, d.reversal_entry_id, d.reversal_reason,
		coalesce((SELECT json_agg(json_build_object('id', c.id, 'invoice_id', c.invoice_id, 'invoice_number', i.document_number, 'amount', c.amount,
			'tax_amount', c.tax_amount, 'entry_year', c.entry_year, 'entry_id', c.entry_id, 'posting_date', c.posting_date::timestamp AT TIME ZONE 'UTC',
			'residual', c.residual, 'status', c.status, 'reset_entry_id', c.reset_entry_id) ORDER BY c.created_at, c.id)
		 FROM receivables.down_payment_clearing c JOIN receivables.customer_invoice i ON i.tenant_id = c.tenant_id AND i.id = c.invoice_id
		 WHERE c.tenant_id = d.tenant_id AND c.down_payment_id = d.id), '[]'),
		d.version, d.created_at, d.created_by, d.updated_at, d.updated_by
	FROM receivables.down_payment d JOIN ref.currency c ON c.code = d.currency`

func scanDownPayment(row pgx.Row) (DownPayment, error) {
	var d DownPayment
	err := row.Scan(&d.ID, &d.DocumentNumber, &d.LegalEntityID, &d.CustomerID, &d.Currency, &d.Exponent, &d.Amount, &d.TaxCode, &d.TaxJurisdiction,
		&d.TaxAmount, &d.DueDate, &d.Reference, &d.Status, &d.CancelReason, &d.ReceiptYear, &d.ReceiptEntryID, &d.EntryYear, &d.EntryID, &d.PostingDate,
		&d.ReversalYear, &d.ReversalEntryID, &d.ReversalReason, &d.Clearings, &d.Version, &d.CreatedAt, &d.CreatedBy, &d.UpdatedAt, &d.UpdatedBy)
	return d, errs.Wrapf(err, "scan customer down payment")
}

// getDownPayment reads a down payment of a company the caller may act in;
// lock takes its row lock for a change (ADR-0008).
func getDownPayment(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (DownPayment, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: company access: %w", err)
	}
	q := downPaymentSelect + ` WHERE d.id = $1`
	if lock {
		q += ` FOR UPDATE OF d`
	}
	d, err := scanDownPayment(tx.QueryRow(ctx, q, id))
	switch {
	case errors.Is(err, pgx.ErrNoRows) || err == nil && !access.Allows(d.LegalEntityID):
		return DownPayment{}, problem.NotFoundOf("customer down payment")
	case err != nil:
		return DownPayment{}, fmt.Errorf("receivables: read customer down payment %s: %w", id, err)
	}
	return d, nil
}

// GetDownPayment returns a customer down payment.
func GetDownPayment(ctx context.Context, id uuid.UUID) (DownPayment, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return DownPayment{}, err
	}
	return getDownPayment(ctx, tx, id, false)
}

// downPaymentCheck is a validated down payment: its company, the amount
// in its currency's digits, and the tax it includes.
type downPaymentCheck struct {
	le          tenancy.Entity
	exp         int
	amount, tax money.Minor
}

// validateDownPayment checks a down payment: a company the caller may act
// in, a customer that may be posted there, a positive amount with its
// currency's digits and the tax the company's rule asks for.
func (e *Endpoints) validateDownPayment(ctx context.Context, tx pgx.Tx, in DownPaymentInput) (downPaymentCheck, error) {
	if in.Reference != nil && strings.TrimSpace(*in.Reference) == "" {
		return downPaymentCheck{}, problem.Invalid("receivables.invalid_reference", "reference", "A reference is not blank; leave it out instead.")
	}
	le, _, err := e.parties(ctx, Input{LegalEntityID: in.LegalEntityID, CustomerID: in.CustomerID})
	if err != nil {
		return downPaymentCheck{}, err
	}
	c := downPaymentCheck{le: le}
	if c.exp, err = currency.Exponent(ctx, tx, in.Amount.Currency, problem.Invalid("receivables.unknown_currency", "amount.currency", "The currency is not known.")); err != nil {
		return downPaymentCheck{}, fmt.Errorf("receivables: currency of a down payment: %w", err)
	}
	if c.amount, err = currency.ParseAmount(in.Amount.Value, in.Amount.Currency, c.exp, "amount.amount"); err != nil {
		return downPaymentCheck{}, fmt.Errorf("receivables: amount of a down payment: %w", err)
	}
	if c.amount <= 0 {
		return downPaymentCheck{}, problem.Invalid("receivables.amount_not_positive", "amount.amount", "A down payment is more than zero.")
	}
	if c.tax, err = e.downPaymentTax(ctx, le, in, c.amount, c.exp); err != nil {
		return downPaymentCheck{}, err
	}
	return c, nil
}

// downPaymentTax is the output tax a down payment's amount includes,
// amount × rate / (100 + rate) rounded half away from zero (tax.Included),
// or 0 without a tax code. The company's rule (config.TaxSettings
// .DownPayments, from its country pack) says whether one is required (tax
// at receipt) or refused (none until the final invoice); without a rule
// the code is the person's choice. The code is an output tax code of one
// component on the due date, with the jurisdiction its component levies,
// and no reverse-charge supply code (downPaymentReverseCharge).
func (e *Endpoints) downPaymentTax(ctx context.Context, le tenancy.Entity, in DownPaymentInput, amount money.Minor, exp int) (money.Minor, error) {
	rule, err := e.downPaymentRule(ctx, le)
	if err != nil {
		return 0, err
	}
	switch {
	case rule != nil && rule.TaxAtReceipt && in.TaxCode == nil:
		return 0, problem.Invalid("receivables.down_payment_tax_required", "tax_code",
			"The company's country taxes a down payment when it is received ("+rule.Source+"): name its output tax code.")
	case rule != nil && !rule.TaxAtReceipt && in.TaxCode != nil:
		return 0, problem.Invalid("receivables.down_payment_tax_not_charged", "tax_code",
			"The company's country taxes a down payment with the final invoice, not when it is received ("+rule.Source+"): leave tax_code out.")
	}
	code := ledger.TaxCode{}
	if in.TaxCode != nil {
		t, ok, err := e.Accounts.TaxCode(ctx, le.ID, *in.TaxCode, in.DueDate)
		if err != nil {
			return 0, fmt.Errorf("receivables: tax code %s of a down payment: %w", *in.TaxCode, err)
		}
		if !ok || t.Direction != config.TaxOutput {
			return 0, problem.Invalid("receivables.unknown_tax_code", "tax_code",
				"Tax code "+*in.TaxCode+" is not an output tax code of the legal entity on the due date "+in.DueDate.Format(time.DateOnly)+".")
		}
		if t.ReverseChargeSupply() {
			return 0, downPaymentReverseCharge(*in.TaxCode)
		}
		code = t
	}
	if err := code.RefuseItemJurisdiction(in.TaxJurisdiction, "tax_jurisdiction", "receivables.tax_jurisdiction_required",
		"receivables.tax_jurisdiction_not_levied"); err != nil {
		return 0, fmt.Errorf("receivables: jurisdiction of a down payment: %w", err)
	}
	if in.TaxCode == nil {
		return 0, nil
	}
	single, ok := code.Single()
	if !ok {
		return 0, problem.Invalid("receivables.tax_code_components", "tax_code",
			"Tax code "+*in.TaxCode+" has several components, or ones not fully recoverable, which a down payment cannot post yet.")
	}
	return tax.Included(amount, exp, single.RatePct) // a configured rate: below 100%
}

// downPaymentReverseCharge refuses a down payment under a reverse-charge
// supply code (ledger.TaxCode.ReverseChargeSupply, A004's own test): how
// an advance for a supply whose recipient accounts for the VAT is taxed at
// receipt is not confirmed, so the down payment is refused rather than
// guessed (decided by default for the tax adviser to overrule; ADR-0049
// As built A004, packs/ae/TAX-PENDING-A004.md question 10).
func downPaymentReverseCharge(code string) error {
	return problem.Invalid("receivables.down_payment_reverse_charge", "tax_code",
		"Tax code "+code+" is a supply under the reverse charge, whose recipient accounts for the VAT: a down payment under it is not supported; "+
			"request the down payment under another code or none, as the company's rule allows.")
}

// downPaymentRule is the company's down payment tax rule, nil for none.
func (e *Endpoints) downPaymentRule(ctx context.Context, le tenancy.Entity) (*config.DownPaymentTax, error) {
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return nil, fmt.Errorf("receivables: tax settings of company %s: %w", le.Code, err)
	}
	var rule *config.DownPaymentTax
	if co := doc.Company(le.Code); co != nil {
		rule = co.TaxSettings.DownPayments
	}
	return rule, nil
}

// RequestDownPayment enters a requested down payment (SAP F-37), which
// moves no value until a receipt is applied as it (ReceiveDownPayment).
// Each change is audited and publishes customer_down_payment_changed.
func (e *Endpoints) RequestDownPayment(ctx context.Context, in DownPaymentInput) (DownPayment, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return DownPayment{}, err
	}
	c, err := e.validateDownPayment(ctx, tx, in)
	if err != nil {
		return DownPayment{}, err
	}
	year, err := e.Calendar.FiscalYear(ctx, c.le.ID, in.DueDate)
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: fiscal year of %s: %w", in.DueDate.Format(time.DateOnly), err)
	}
	number, err := e.Numbers.Next(ctx, c.le.ID, DownPaymentNumberRange, year)
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: number a down payment: %w", err)
	}
	d := DownPayment{ID: uuid.Must(uuid.NewV7()), DocumentNumber: number, LegalEntityID: c.le.ID, CustomerID: in.CustomerID, Currency: in.Amount.Currency,
		Exponent: c.exp, Amount: c.amount, TaxCode: in.TaxCode, TaxJurisdiction: in.TaxJurisdiction, TaxAmount: c.tax, DueDate: in.DueDate,
		Reference: in.Reference, Status: DownPaymentRequested}
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.down_payment (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount, tax_code,
			tax_jurisdiction, tax_amount, due_date, reference, status, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14)`, p.TenantID, d.ID, d.DocumentNumber, d.LegalEntityID, d.CustomerID,
		d.Currency, d.Amount, d.TaxCode, d.TaxJurisdiction, d.TaxAmount, d.DueDate, d.Reference, d.Status, p.ID); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: insert customer down payment %s: %w", d.ID, err)
	}
	return e.recordDownPayment(ctx, tx, d.ID, "request", nil)
}

// recordDownPayment reads the down payment after a change, audits the
// change and publishes customer_down_payment_changed with it, naming the
// company by code and the customer by number, and the clearing a clear or
// reverse_clearing changed.
func (e *Endpoints) recordDownPayment(ctx context.Context, tx pgx.Tx, id uuid.UUID, change string, previous *string, clearing ...uuid.UUID) (DownPayment, error) {
	d, err := getDownPayment(ctx, tx, id, false)
	if err != nil {
		return DownPayment{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, d.LegalEntityID) // a stored down payment's company exists
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: company of customer down payment %s: %w", d.ID, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{d.CustomerID})
	if err != nil {
		return DownPayment{}, fmt.Errorf("receivables: customer of down payment %s: %w", d.ID, err)
	}
	left, leftTax := d.left()
	payload := map[string]any{"customer_down_payment_id": d.ID, "document_number": d.DocumentNumber, "legal_entity_id": d.LegalEntityID,
		"legal_entity_code": le.Code, "customer_id": d.CustomerID, "customer_number": names[d.CustomerID].Number, "change": change,
		"previous_status": previous, "status": d.Status, "amount": money.EventAmount(d.Amount, d.Currency, d.Exponent), "tax_code": d.TaxCode,
		"tax_jurisdiction": d.TaxJurisdiction, "tax_amount": money.EventAmount(d.TaxAmount, d.Currency, d.Exponent),
		"left_amount": money.EventAmount(left, d.Currency, d.Exponent), "left_tax_amount": money.EventAmount(leftTax, d.Currency, d.Exponent),
		"due_date": d.DueDate.Format(time.DateOnly), "journal_entry_id": d.EntryID, "journal_entry_year": d.EntryYear,
		"reversal_journal_entry_id": d.ReversalEntryID, "clearing": d.clearingEvent(clearing)}
	detail := map[string]any{"document_number": d.DocumentNumber, "status": d.Status, "amount": d.Amount.Plain(d.Exponent), "currency": d.Currency,
		"tax_amount": d.TaxAmount.Plain(d.Exponent), "journal_entry_id": d.EntryID, "reversal_journal_entry_id": d.ReversalEntryID,
		"cancel_reason": d.CancelReason, "reversal_reason": d.ReversalReason, "left_amount": left.Plain(d.Exponent), "clearing_id": clearing}
	if err := audit.Record(ctx, "receivables.down_payment."+change, "receivables.down_payment", d.ID, detail,
		outbox.Event{Context: "receivables", Name: "customer_down_payment_changed", AggregateType: "receivables.down_payment", AggregateID: d.ID,
			Payload: payload}); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: record %s of customer down payment %s: %w", change, d.ID, err)
	}
	return d, nil
}

// clearingEvent is the clearing named, as the event gives it; nil for
// none.
func (d DownPayment) clearingEvent(ids []uuid.UUID) map[string]any {
	for _, c := range d.Clearings {
		if slices.Contains(ids, c.ID) {
			return map[string]any{"id": c.ID, "customer_invoice_id": c.InvoiceID, "customer_invoice_number": c.InvoiceNumber,
				"amount": money.EventAmount(c.Amount, d.Currency, d.Exponent), "tax_amount": money.EventAmount(c.TaxAmount, d.Currency, d.Exponent),
				"journal_entry_id": c.EntryID, "journal_entry_year": c.EntryYear, "status": c.Status, "reversal_journal_entry_id": c.ResetEntryID}
		}
	}
	return nil
}

// CancelDownPayment cancels a requested down payment, with the reason.
func (e *Endpoints) CancelDownPayment(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (DownPayment, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return DownPayment{}, err
	}
	d, err := e.lockedDownPayment(ctx, tx, id, ifMatch, "cancel", DownPaymentRequested)
	if err != nil {
		return DownPayment{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.down_payment SET status = $2, cancel_reason = $3, version = version + 1, updated_by = $4
		WHERE id = $1 AND status = $5`, id, DownPaymentCancelled, reason, p.ID, DownPaymentRequested); err != nil {
		return DownPayment{}, fmt.Errorf("receivables: cancel customer down payment %s: %w", id, err)
	}
	return e.recordDownPayment(ctx, tx, d.ID, "cancel", &d.Status)
}

// lockedDownPayment reads the down payment under its row lock, at the
// version the client read and in a status the change requires.
func (e *Endpoints) lockedDownPayment(ctx context.Context, tx pgx.Tx, id uuid.UUID, ifMatch func(int32) error, change string, statuses ...string) (DownPayment, error) {
	d, err := getDownPayment(ctx, tx, id, true)
	if err != nil {
		return DownPayment{}, err
	}
	if err := ifMatch(d.Version); err != nil {
		return DownPayment{}, err
	}
	if !slices.Contains(statuses, d.Status) {
		return DownPayment{}, problem.Conflict("receivables.invalid_status", "Down payment "+d.DocumentNumber+" is "+d.Status+"; "+change+
			" requires status [\""+strings.Join(statuses, "\", \"")+"\"].")
	}
	return d, nil
}
