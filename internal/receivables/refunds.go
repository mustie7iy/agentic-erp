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
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Customer refunds (V011; ADR-0063 As built V011, ADR-0038 As built V011):
// a customer's credit balance paid back to it. A refund names the
// customer's open credit items it pays out (a payment on account, a
// credit memo); requesting it reserves them in the ledger for it, so no
// application, clearing or reversal takes them while it waits. It moves
// no value itself: a payment run pays it as a payment of its own (SAP
// F110 paying a customer, from memory), through the run's controls (the
// release by a person other than the proposer, the second approval above
// the company's limit, the bank file), and that payment's posting clears
// the items against the house bank and records the refund paid
// (Refunds.Paid). Cancelling a requested refund frees its items.

// Refund statuses.
const (
	RefundRequested = "requested"
	RefundPaid      = "paid"
	RefundCancelled = "cancelled"
)

// RefundNumberRange is the number range object of customer refunds.
const RefundNumberRange = "customer_refund"

// Refund is a customer refund. Amount is its items' credits, paid out, in
// minor units of Currency, whose digits are Exponent.
type Refund struct {
	ID             uuid.UUID
	DocumentNumber string // from the customer_refund range of the requested day's fiscal year
	LegalEntityID  uuid.UUID
	CustomerID     uuid.UUID
	Currency       string
	Exponent       int
	Amount         money.Minor
	// InvoiceID and InvoiceNumber are the credit memo the refund pays out
	// (refundCustomerCreditMemo, V015), or nil.
	InvoiceID     *uuid.UUID
	InvoiceNumber *string
	// PaymentMethod is the method the refund is paid by, or nil: the run
	// chooses as for a supplier's items that fix none.
	PaymentMethod *string
	Reference     *string
	RequestedOn   time.Time
	Status        string
	CancelReason  *string
	// PaymentRunID, PaymentID, EntryYear, EntryID and PaidOn are the run
	// and payment that paid it and that payment's posting: nil until paid.
	PaymentRunID     *uuid.UUID
	PaymentRunNumber *string
	PaymentID        *uuid.UUID
	EntryYear        *int16
	EntryID          *uuid.UUID
	PaidOn           *time.Time
	Items            []RefundItem
	Version          int32
	CreatedAt        time.Time
	CreatedBy        uuid.UUID
	UpdatedAt        time.Time
	UpdatedBy        uuid.UUID
}

// RefundItem is an open credit item a refund pays out: Amount is the
// credit, positive, and PostingDate the item's (a payment is not dated
// before it).
type RefundItem struct {
	ItemNo      int32       `json:"item_no"`
	FiscalYear  int16       `json:"fiscal_year"`
	EntryID     uuid.UUID   `json:"journal_entry_id"`
	LineNo      int32       `json:"line_no"`
	Amount      money.Minor `json:"amount"`
	PostingDate time.Time   `json:"posting_date"`
}

// Ref is the item as the ledger names it.
func (i RefundItem) Ref() ledger.ItemRef {
	return ledger.ItemRef{FiscalYear: i.FiscalYear, EntryID: i.EntryID, LineNo: i.LineNo}
}

// RefundInput is a refund as a client requests it.
type RefundInput struct {
	LegalEntityID uuid.UUID
	CustomerID    uuid.UUID
	Items         []ledger.ItemRef
	PaymentMethod *string
	Reference     *string
	// InvoiceID is the credit memo the refund pays out (V015), or nil.
	InvoiceID *uuid.UUID
}

// PaymentMethods says whether a code is an active payment method of the
// company (payments context, wired by the composition root): what a
// refund may name.
type PaymentMethods interface {
	IsPaymentMethod(ctx context.Context, legalEntity uuid.UUID, code string) (bool, error)
}

// PaymentRuns finds the live payment run that pays a refund (payments
// context): a refund in one is not cancelled under it.
type PaymentRuns interface {
	RefundRunOf(ctx context.Context, legalEntity, refund uuid.UUID) (string, bool, error)
}

// refundSelect reads refunds, the refund aliased d as documentList wants.
const refundSelect = `SELECT d.id, d.document_number, d.legal_entity_id, d.customer_id, d.currency, c.exponent, d.amount, d.payment_method, d.reference,
		d.requested_on, d.status, d.cancel_reason, d.payment_run_id, d.payment_run_number, d.payment_id, d.entry_year, d.entry_id, d.paid_on,
		(SELECT json_agg(json_build_object('item_no', i.item_no, 'fiscal_year', i.fiscal_year, 'journal_entry_id', i.journal_entry_id, 'line_no', i.line_no,
			'amount', i.amount, 'posting_date', i.posting_date::timestamp AT TIME ZONE 'UTC') ORDER BY i.item_no)
		 FROM receivables.customer_refund_item i WHERE i.tenant_id = d.tenant_id AND i.customer_refund_id = d.id),
		d.version, d.created_at, d.created_by, d.updated_at, d.updated_by, d.customer_invoice_id,
		(SELECT v.document_number FROM receivables.customer_invoice v WHERE v.tenant_id = d.tenant_id AND v.id = d.customer_invoice_id)
	FROM receivables.customer_refund d JOIN ref.currency c ON c.code = d.currency`

func scanRefund(row pgx.Row) (Refund, error) {
	var r Refund
	columns := []any{&r.ID, &r.DocumentNumber, &r.LegalEntityID, &r.CustomerID, &r.Currency, &r.Exponent, &r.Amount, &r.PaymentMethod, &r.Reference,
		&r.RequestedOn, &r.Status, &r.CancelReason, &r.PaymentRunID, &r.PaymentRunNumber, &r.PaymentID, &r.EntryYear, &r.EntryID, &r.PaidOn, &r.Items}
	columns = append(columns, &r.Version, &r.CreatedAt, &r.CreatedBy, &r.UpdatedAt, &r.UpdatedBy, &r.InvoiceID, &r.InvoiceNumber)
	return r, errs.Wrapf(row.Scan(columns...), "scan customer refund")
}

// loadRefund reads a refund whatever its company, lock under its row lock
// (ADR-0008); getRefund applies company access.
func loadRefund(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Refund, error) {
	q := refundSelect + ` WHERE d.id = $1`
	if lock {
		q += ` FOR UPDATE OF d`
	}
	r, err := scanRefund(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Refund{}, problem.NotFoundOf("customer refund")
	}
	if err != nil {
		return Refund{}, fmt.Errorf("receivables: read customer refund %s: %w", id, err)
	}
	return r, nil
}

// getRefund reads a refund of a company the caller may act in; another's
// is not found, so ids cannot be probed (04 §4.9).
func getRefund(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Refund, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return Refund{}, fmt.Errorf("receivables: company access: %w", err)
	}
	r, err := loadRefund(ctx, tx, id, lock)
	if err == nil && !access.Allows(r.LegalEntityID) {
		return Refund{}, problem.NotFoundOf("customer refund")
	}
	return r, err
}

// GetRefund returns a customer refund.
func GetRefund(ctx context.Context, id uuid.UUID) (Refund, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Refund{}, err
	}
	return getRefund(ctx, tx, id, false)
}

// RequestRefund requests a refund of the customer's open credit items:
// a company the caller may act in, a customer that may be posted there,
// one or more of its open items, each a credit (not a special G/L item)
// in one currency, named once, and a payment method of the company if
// one is named. The items are reserved in the ledger for the refund, which
// refuses one reserved or cleared meanwhile; the refund is numbered from
// the company's customer_refund range of its day's fiscal year, audited
// and published as customer_refund_changed.
func (e *Endpoints) RequestRefund(ctx context.Context, in RefundInput) (Refund, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Refund{}, err
	}
	if in.Reference != nil && strings.TrimSpace(*in.Reference) == "" {
		return Refund{}, problem.Invalid("receivables.invalid_reference", "reference", "A reference is not blank; leave it out instead.")
	}
	le, _, err := e.parties(ctx, Input{LegalEntityID: in.LegalEntityID, CustomerID: in.CustomerID})
	if err != nil {
		return Refund{}, err
	}
	if err := e.refundMethod(ctx, le.ID, in.PaymentMethod); err != nil {
		return Refund{}, err
	}
	r, err := e.refundItems(ctx, le.ID, in)
	if err != nil {
		return Refund{}, err
	}
	day, err := config.DocumentDay(ctx, e.Settings, le.Code, clock.Now(e.Now))
	if err != nil {
		return Refund{}, fmt.Errorf("receivables: the day of a refund in %s: %w", le.Code, err)
	}
	r.RequestedOn = day.Date
	if r.DocumentNumber, err = e.refundNumber(ctx, le.ID, r.RequestedOn); err != nil {
		return Refund{}, err
	}
	r.ID, r.LegalEntityID, r.CustomerID, r.PaymentMethod, r.Reference, r.Status = uuid.Must(uuid.NewV7()), le.ID, in.CustomerID, in.PaymentMethod, in.Reference, RefundRequested
	r.InvoiceID = in.InvoiceID
	if err := insertRefund(ctx, tx, p, r); err != nil {
		return Refund{}, err
	}
	refs := make([]ledger.ItemRef, len(r.Items))
	for i, it := range r.Items {
		refs[i] = it.Ref()
	}
	if err := e.Postings.Reserve(ctx, refundOwner(r), refs); err != nil {
		return Refund{}, err
	}
	return e.recordRefund(ctx, tx, r.ID, "request", nil)
}

// RefundCreditMemo requests a refund of what is still open of posted
// credit memo id at its version (V015, ADR-0063 As built V015): its open credit items in
// the customer's account, through RequestRefund, naming the memo and, by
// default, taking its number as the reference. A memo whose credit is no
// longer open is refused (422 receivables.nothing_to_refund); one a refund
// or run holds is refused by the ledger's reservation (409
// ledger.item_reserved).
func (e *Endpoints) RefundCreditMemo(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, method, reference *string) (Refund, error) {
	v, err := GetInvoice(ctx, id)
	if err != nil {
		return Refund{}, err
	}
	if err := ifMatch(v.Version); err != nil {
		return Refund{}, err
	}
	switch {
	case v.Kind != KindCreditMemo:
		return Refund{}, problem.Invalid("receivables.not_a_credit_memo", "id", v.DocumentNumber+" is a "+v.Kind+"; only a credit memo is paid out.")
	case v.Status != Posted || v.EntryID == nil:
		return Refund{}, problem.Conflict("receivables.invalid_status", "Credit memo "+v.DocumentNumber+" is "+v.Status+"; only a posted one is paid out.")
	}
	open, err := e.OpenItems.Receivable(ctx, v.LegalEntityID, []uuid.UUID{v.CustomerID})
	if err != nil {
		return Refund{}, fmt.Errorf("receivables: open items of credit memo %s: %w", v.DocumentNumber, err)
	}
	var items []ledger.ItemRef
	for _, it := range open {
		if it.EntryID == *v.EntryID && it.SpecialGL == nil && it.Amount < 0 {
			items = append(items, it.ItemRef)
		}
	}
	if len(items) == 0 {
		return Refund{}, problem.Invalid("receivables.nothing_to_refund", "id", "Nothing of credit memo "+v.DocumentNumber+
			" is open: it was cleared, netted with a payment or refunded. What a payment left open of it in part is a residual item of the payment's entry,"+
			" refunded with createCustomerRefund.")
	}
	if reference == nil {
		reference = &v.DocumentNumber
	}
	return e.RequestRefund(ctx, RefundInput{LegalEntityID: v.LegalEntityID, CustomerID: v.CustomerID, Items: items, PaymentMethod: method,
		Reference: reference, InvoiceID: &v.ID})
}

// refundOwner is the refund as the holder of the items it reserves in the
// ledger, named in the ledger's refusals by its number.
func refundOwner(r Refund) ledger.Owner {
	return ledger.Owner{Context: "receivables", ID: r.ID, Reference: "customer refund " + r.DocumentNumber}
}

// refundMethod refuses a payment method that is not an active one of the
// company (422 receivables.unknown_payment_method); none is accepted.
func (e *Endpoints) refundMethod(ctx context.Context, legalEntity uuid.UUID, code *string) error {
	if code == nil {
		return nil
	}
	ok, err := e.Methods.IsPaymentMethod(ctx, legalEntity, *code)
	if err != nil {
		return fmt.Errorf("receivables: payment method %s of a refund: %w", *code, err)
	}
	if !ok {
		return problem.Invalid("receivables.unknown_payment_method", "payment_method", "Payment method "+*code+" is not an active payment method of the company.")
	}
	return nil
}

// refundItems checks the items a refund names against the customer's open
// items in the company and returns the refund with them, its currency and
// its amount: each named once, open, the customer's, an ordinary item (not
// a special G/L item such as a down payment), a credit, all in one
// currency. A refusal names the item by its place in the request.
func (e *Endpoints) refundItems(ctx context.Context, legalEntity uuid.UUID, in RefundInput) (Refund, error) {
	if len(in.Items) == 0 {
		return Refund{}, problem.Invalid("receivables.refund_items_required", "items", "A refund names at least one open credit item of the customer.")
	}
	open, err := e.OpenItems.Receivable(ctx, legalEntity, []uuid.UUID{in.CustomerID})
	if err != nil {
		return Refund{}, fmt.Errorf("receivables: open items of customer %s: %w", in.CustomerID, err)
	}
	var r Refund
	credits := make([]money.Minor, len(in.Items))
	for i, ref := range in.Items {
		field := fmt.Sprintf("items[%d]", i)
		if slices.Contains(in.Items[:i], ref) {
			return Refund{}, problem.Invalid("receivables.refund_item_twice", field, "The item is named twice.")
		}
		at := slices.IndexFunc(open, func(it ledger.ReceivableItem) bool { return it.ItemRef == ref })
		if at < 0 {
			return Refund{}, problem.Invalid("receivables.refund_item_not_open", field, "The item is not an open item of the customer in the company.")
		}
		it := open[at]
		switch {
		case it.SpecialGL != nil:
			return Refund{}, problem.Invalid("receivables.refund_item_special", field, "The item is a special G/L item ("+*it.SpecialGL+"), not a credit balance.")
		case it.Amount >= 0:
			return Refund{}, problem.Invalid("receivables.refund_item_not_credit", field, "The item is not a credit of the customer.")
		case i > 0 && it.Currency != r.Currency:
			return Refund{}, problem.Invalid("receivables.refund_currency_mismatch", field, "Every item of a refund is in its currency, "+r.Currency+".")
		}
		r.Currency, r.Exponent = it.Currency, it.Exponent
		credits[i] = -it.Amount
		r.Items = append(r.Items, RefundItem{ItemNo: int32(i + 1), FiscalYear: ref.FiscalYear, EntryID: ref.EntryID, LineNo: ref.LineNo, //nolint:gosec // bounded by the request's size
			Amount: credits[i], PostingDate: it.PostingDate})
	}
	if r.Amount, err = money.Sum(credits...); err != nil {
		return Refund{}, problem.Invalid("receivables.amount_too_large", "items", "The items add up to more than an amount can hold.")
	}
	return r, nil
}

// refundNumber is the refund's number from the company's customer_refund
// range of its day's fiscal year.
func (e *Endpoints) refundNumber(ctx context.Context, legalEntity uuid.UUID, day time.Time) (string, error) {
	year, err := e.Calendar.FiscalYear(ctx, legalEntity, day)
	if err != nil {
		return "", fmt.Errorf("receivables: fiscal year of %s: %w", day.Format(time.DateOnly), err)
	}
	number, err := e.Numbers.Next(ctx, legalEntity, RefundNumberRange, year)
	if err != nil {
		return "", fmt.Errorf("receivables: number a refund: %w", err)
	}
	return number, nil
}

// insertRefund stores a requested refund and its items.
func insertRefund(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r Refund) error {
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.customer_refund (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount,
			payment_method, reference, requested_on, status, created_by, updated_by, customer_invoice_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12, $13)`, p.TenantID, r.ID, r.DocumentNumber, r.LegalEntityID, r.CustomerID, r.Currency,
		r.Amount, r.PaymentMethod, r.Reference, r.RequestedOn, r.Status, p.ID, r.InvoiceID); err != nil {
		return fmt.Errorf("receivables: insert customer refund %s: %w", r.ID, err)
	}
	nos, years, nums := make([]int32, len(r.Items)), make([]int16, len(r.Items)), make([]int32, len(r.Items))
	entries, amounts, dates := make([]uuid.UUID, len(r.Items)), make([]money.Minor, len(r.Items)), make([]time.Time, len(r.Items))
	for i, it := range r.Items {
		nos[i], years[i], entries[i], nums[i], amounts[i], dates[i] = it.ItemNo, it.FiscalYear, it.EntryID, it.LineNo, it.Amount, it.PostingDate
	}
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.customer_refund_item (tenant_id, customer_refund_id, item_no, fiscal_year, journal_entry_id, line_no,
			amount, posting_date)
		SELECT $1, $2, n, y, je, l, a, d FROM unnest($3::int[], $4::smallint[], $5::uuid[], $6::int[], $7::bigint[], $8::date[]) AS x(n, y, je, l, a, d)`,
		p.TenantID, r.ID, nos, years, entries, nums, amounts, dates); err != nil {
		return fmt.Errorf("receivables: insert the items of customer refund %s: %w", r.ID, err)
	}
	return nil
}

// recordRefund reads the refund after a change, audits the change and
// publishes customer_refund_changed with it, naming the company by code
// and the customer by number (ADR-0041: no partner name in an event).
func (e *Endpoints) recordRefund(ctx context.Context, tx pgx.Tx, id uuid.UUID, change string, previous *string) (Refund, error) {
	r, err := loadRefund(ctx, tx, id, false)
	if err != nil {
		return Refund{}, err
	}
	return r, recordRefundChange(ctx, e.LegalEntities, e.Partners, r, change, previous)
}

// recordRefundChange audits and publishes a change of refund r.
func recordRefundChange(ctx context.Context, entities LegalEntities, partners Partners, r Refund, change string, previous *string) error {
	le, _, err := entities.Entity(ctx, r.LegalEntityID) // a stored refund's company exists
	if err != nil {
		return fmt.Errorf("receivables: company of customer refund %s: %w", r.ID, err)
	}
	names, err := partners.Names(ctx, []uuid.UUID{r.CustomerID})
	if err != nil {
		return fmt.Errorf("receivables: customer of refund %s: %w", r.ID, err)
	}
	payload := map[string]any{"customer_refund_id": r.ID, "document_number": r.DocumentNumber, "legal_entity_id": r.LegalEntityID,
		"legal_entity_code": le.Code, "customer_id": r.CustomerID, "customer_number": names[r.CustomerID].Number, "change": change,
		"previous_status": previous, "status": r.Status, "amount": money.EventAmount(r.Amount, r.Currency, r.Exponent), "payment_method": r.PaymentMethod,
		"item_count": len(r.Items), "payment_run_id": r.PaymentRunID, "payment_run_number": r.PaymentRunNumber, "payment_id": r.PaymentID, "journal_entry_id": r.EntryID, "journal_entry_year": r.EntryYear,
		"customer_invoice_id": r.InvoiceID, "customer_invoice_number": r.InvoiceNumber}
	detail := map[string]any{"document_number": r.DocumentNumber, "status": r.Status, "amount": r.Amount.Plain(r.Exponent), "currency": r.Currency,
		"items": len(r.Items), "customer_invoice_id": r.InvoiceID, "payment_method": r.PaymentMethod, "cancel_reason": r.CancelReason, "payment_run_id": r.PaymentRunID,
		"payment_run_number": r.PaymentRunNumber, "payment_id": r.PaymentID,
		"journal_entry_id": r.EntryID}
	if err := audit.Record(ctx, "receivables.customer_refund."+change, "receivables.customer_refund", r.ID, detail,
		outbox.Event{Context: "receivables", Name: "customer_refund_changed", AggregateType: "receivables.customer_refund", AggregateID: r.ID,
			Payload: payload}); err != nil {
		return fmt.Errorf("receivables: record %s of customer refund %s: %w", change, r.ID, err)
	}
	return nil
}

// CancelRefund cancels a requested refund with the reason and frees its
// items in the ledger. One a live payment run holds is refused (409
// receivables.refund_in_payment_run, naming the run): the run pays it, or
// frees it when rejected.
func (e *Endpoints) CancelRefund(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Refund, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Refund{}, err
	}
	if strings.TrimSpace(reason) == "" {
		return Refund{}, problem.Invalid("receivables.refund_reason_required", "reason", "A cancellation states its reason; it is not blank.")
	}
	r, err := getRefund(ctx, tx, id, true)
	if err != nil {
		return Refund{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return Refund{}, err
	}
	if r.Status != RefundRequested {
		return Refund{}, problem.Conflict("receivables.invalid_status", "Refund "+r.DocumentNumber+" is "+r.Status+"; cancel requires status [\"requested\"].")
	}
	if err := e.notInRun(ctx, r); err != nil {
		return Refund{}, err
	}
	if err := e.Postings.Release(ctx, r.ID, nil); err != nil {
		return Refund{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.customer_refund SET status = $2, cancel_reason = $3, version = version + 1, updated_by = $4
		WHERE id = $1 AND status = $5`, id, RefundCancelled, reason, p.ID, RefundRequested); err != nil {
		return Refund{}, fmt.Errorf("receivables: cancel customer refund %s: %w", id, err)
	}
	return e.recordRefund(ctx, tx, r.ID, "cancel", &r.Status)
}

// notInRun refuses a refund a live payment run holds (409
// receivables.refund_in_payment_run, naming the run). The payments
// context takes the company's proposals lock first, so a proposal under
// way is waited for and none takes the refund until the caller commits.
func (e *Endpoints) notInRun(ctx context.Context, r Refund) error {
	run, held, err := e.Runs.RefundRunOf(ctx, r.LegalEntityID, r.ID)
	if err != nil {
		return fmt.Errorf("receivables: the run paying refund %s: %w", r.DocumentNumber, err)
	}
	if held {
		return problem.Conflict("receivables.refund_in_payment_run", "Refund "+r.DocumentNumber+" is in payment run "+run+
			", which pays it; reject the run to cancel the refund.")
	}
	return nil
}

// Refunds is what the payments context reads and records about customer
// refunds (through the adapter in internal/app, so neither context imports
// the other): the requested refunds a run pays, one refund, their numbers,
// and that a run's payment paid one. It reads without the caller's company
// access, as the run's worker does.
type Refunds struct {
	LegalEntities LegalEntities
	Partners      Partners
}

// Due returns the company's requested refunds in the currency requested on
// or before the date, oldest first. The caller holds the company's
// proposals lock, which a cancellation takes too (notInRun), so a refund
// read here is not cancelled under the run.
func (Refunds) Due(ctx context.Context, legalEntity uuid.UUID, currency string, by time.Time) ([]Refund, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, refundSelect+` WHERE d.legal_entity_id = $1 AND d.currency = $2 AND d.requested_on <= $3 AND d.status = 'requested'
		ORDER BY d.requested_on, d.id`, legalEntity, currency, by)
	refunds, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Refund, error) { return scanRefund(row) })
	if err != nil {
		return nil, fmt.Errorf("receivables: the refunds of %s requested by %s: %w", legalEntity, by.Format(time.DateOnly), err)
	}
	return refunds, nil
}

// Refund returns a refund.
func (Refunds) Refund(ctx context.Context, id uuid.UUID) (Refund, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Refund{}, err
	}
	return loadRefund(ctx, tx, id, false)
}

// Numbers returns the refunds' document numbers, keyed by id: what a run's
// payment or exclusion of a refund shows beside its id. An id that names
// no refund is left out.
func (Refunds) Numbers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT id, document_number FROM receivables.customer_refund WHERE id = ANY($1)`, ids)
	out := map[uuid.UUID]string{}
	var id uuid.UUID
	var number string
	_, err = pgx.ForEachRow(rows, []any{&id, &number}, func() error { out[id] = number; return nil })
	if err != nil {
		return nil, fmt.Errorf("receivables: document numbers of %d customer refunds: %w", len(ids), err)
	}
	return out, nil
}

// RefundPayment is the run's payment that paid a refund and its posting.
type RefundPayment struct {
	RunID, PaymentID uuid.UUID
	RunNumber        string
	EntryYear        int16
	EntryID          uuid.UUID
	PaidOn           time.Time
}

// Paid records that the run's payment paid the refund: it moves to paid,
// is audited and customer_refund_changed is published. The payment's
// posting already ended the items' reservation (ledger.Settlement
// .ReservedFor). Recording the same entry again changes nothing, so the
// release's retry is safe; a refund paid by another entry, or cancelled,
// is refused.
func (f Refunds) Paid(ctx context.Context, id uuid.UUID, pay RefundPayment) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	r, err := loadRefund(ctx, tx, id, true)
	if err != nil {
		return err
	}
	switch {
	case r.Status == RefundPaid && r.EntryID != nil && *r.EntryID == pay.EntryID:
		return nil
	case r.Status != RefundRequested:
		return problem.Conflict("receivables.invalid_status", "Refund "+r.DocumentNumber+" is "+r.Status+"; only a requested refund is paid.")
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.customer_refund SET status = $2, payment_run_id = $3, payment_id = $4, entry_year = $5, entry_id = $6,
		paid_on = $7, version = version + 1, updated_by = $8, payment_run_number = $9 WHERE id = $1 AND status = 'requested'`,
		id, RefundPaid, pay.RunID, pay.PaymentID, pay.EntryYear, pay.EntryID, pay.PaidOn, p.ID, pay.RunNumber); err != nil {
		return fmt.Errorf("receivables: mark customer refund %s paid: %w", id, err)
	}
	paid, err := loadRefund(ctx, tx, id, false)
	if err != nil {
		return err
	}
	return recordRefundChange(ctx, f.LegalEntities, f.Partners, paid, "pay", &r.Status)
}
