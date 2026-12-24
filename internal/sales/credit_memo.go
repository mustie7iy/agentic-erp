package sales

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Approved is the status of a credit memo request a sales manager
// approved; it is created Open and may be Rejected instead (ADR-0067, As
// built T85c). An approved request is posted once, then Posted (T85d).
const Approved = "approved"

// The kinds of credit memo request (V302): one that credits the customer
// and one that charges it more, a debit memo request.
const (
	CreditRequest = "credit_memo"
	DebitRequest  = "debit_memo"
)

// MemoRequestRange is the document type credit memo requests draw
// their numbers from (configuration number_ranges).
const MemoRequestRange = "credit_memo_request"

// CreditItem is an item of a credit memo request: the amount credited of
// the billing document's item BillingItemNo, which billed BilledQuantity
// of the sales order's item OrderItemNo for Billed. Quantity is the
// quantity credited of what the request's returns order received, nil on
// a request by amount. What is sold, the unit, the account and the tax
// code are the order item's, which the credit memo posts with (T85d). An
// item of a request without a billing document (V303) names its own
// description, account and tax code; its billing item, order item, unit
// and what was billed are nil.
type CreditItem struct {
	ItemNo         int32        `json:"item_no"`
	BillingItemNo  *int32       `json:"billing_item_no"`
	OrderItemNo    *int32       `json:"order_item_no"`
	ItemKey        *string      `json:"item_key"`
	Description    string       `json:"description"`
	Unit           *string      `json:"unit"`
	Quantity       *string      `json:"quantity"`
	BilledQuantity *string      `json:"billed_quantity"`
	Billed         *money.Minor `json:"billed_amount"`
	Net            money.Minor  `json:"net_amount"`
	AccountID      uuid.UUID    `json:"account_id"`
	TaxCode        *string      `json:"tax_code"`
	// TaxJurisdiction is the order item's, which the credit memo's item
	// names (ADR-0067 As built, the emirate on a sales item).
	TaxJurisdiction *string `json:"tax_jurisdiction"`
}

// CreditMemoRequest is a row of sales.credit_memo_request with its items:
// what is asked to be credited of a posted billing document's items
// (ADR-0067, As built T85c), or to a customer without one (V303), whose
// billing document and sales order are nil. Amounts are net, minor units
// of Currency, the billing document's or the request's own, whose
// minor-unit digits are Exponent; Net is the sum of the items' amounts.
// ReturnsOrderID is the returns order whose received quantities it
// credits, nil for a request by amount. Kind is CreditRequest or
// DebitRequest (V302), which charges what its items name instead.
type CreditMemoRequest struct {
	ID             uuid.UUID
	DocumentNumber string
	Kind           string
	LegalEntityID  uuid.UUID
	CustomerID     uuid.UUID
	// BillTo and Payer are the billing document's (V251 billing): the
	// party it was addressed to and the payer whose open item its credit
	// or debit memo corrects; the customer for a request without one.
	BillTo, Payer         uuid.UUID
	BillingDocumentID     *uuid.UUID
	BillingDocumentNumber *string
	OrderID               *uuid.UUID
	OrderNumber           *string
	ReturnsOrderID        *uuid.UUID
	ReturnsOrderNumber    *string
	RequestDate           time.Time
	Reason                *string
	Status                string
	RejectionReason       *string
	Currency              string
	Exponent              int
	Net                   money.Minor
	Items                 []CreditItem
	// PostingDate, InvoiceID and InvoiceNumber, EntryYear and EntryID
	// name, once the request is posted, its date, the customer credit memo
	// it posted as and that memo's journal entry (T85d); nil until then.
	PostingDate   *time.Time
	InvoiceID     *uuid.UUID
	InvoiceNumber *string
	EntryYear     *int16
	EntryID       *uuid.UUID
	// CreditTax is the supplier's choice to credit the tax or not
	// (CreditWithTax, CreditWithoutTax) where the company's memo rules
	// leave it optional (V303b), nil for the default; EventDate the date of
	// the event the request answers, nil for its request date; and
	// TaxDocumentDeadline, once posted under memo rules with a day count,
	// the date its tax document was due by (V303b).
	CreditTax           *string
	EventDate           *time.Time
	TaxDocumentDeadline *time.Time
	// OriginalSupplyDate, TaxRateDate and TaxReportingPeriod are a debit
	// memo request's tax dates once posted under memo rules (V302b,
	// debitDates): the original supply's date (nil for a new supply), the
	// date its rates were read on and the month whose return reports it.
	OriginalSupplyDate *time.Time
	TaxRateDate        *time.Time
	TaxReportingPeriod *string
	// Cancellation is how a posted request was cancelled, its credit memo
	// reversed (V307) or kept with an additional tax invoice (V307b); nil
	// unless it is cancelled.
	Cancellation *CreditCancellation
	Version      int32
	CreatedAt    time.Time
	CreatedBy    uuid.UUID
	UpdatedAt    time.Time
	UpdatedBy    uuid.UUID
}

// CreditAmount is an amount credited of one item of a billing document as
// a client sends it: the billing item's number and a net amount; or,
// without a billing document (V303), the amount with what it is for, the
// revenue account and the tax code and jurisdiction.
type CreditAmount struct {
	BillingItemNo            *int32
	Value, Currency          string
	Description              *string
	AccountID                *uuid.UUID
	TaxCode, TaxJurisdiction *string
}

// CreditInput is a credit memo request as a client sends it: the posted
// billing document and either the returns order whose received
// quantities are credited or the amounts credited of its items, with the
// reason; or, without a billing document (V303), the company, the
// customer and the currency, with the amounts and the reason. Kind is
// CreditRequest, or DebitRequest for a debit memo request (V302).
type CreditInput struct {
	Kind              string
	BillingDocumentID *uuid.UUID
	ReturnsOrderID    *uuid.UUID
	Reason            *string
	Items             []CreditAmount
	LegalEntityID     *uuid.UUID
	CustomerID        *uuid.UUID
	Currency          *string
	// CreditTax and EventDate are the request's tax choice and event date
	// (V303b), nil when not given.
	CreditTax *string
	EventDate *time.Time
}

// requestSelect reads a request with its currency, its own or its billing
// document's, which nothing changes, by subqueries and a lateral one, so
// the keyset's bare id stays the request's (as returnsSelect does), and
// each item with what its billing item billed and what the sales order's
// item names, or what an item without one names itself (V303); and the
// billing document's bill-to party and payer, the customer for a request
// without one (V251 billing).
const requestSelect = `SELECT r.id, r.document_number, r.kind, r.legal_entity_id, r.customer_id,
		coalesce((SELECT coalesce(b.bill_to_id, b.customer_id) FROM sales.billing_document b WHERE b.tenant_id = r.tenant_id AND b.id = r.billing_document_id),
			r.customer_id),
		coalesce((SELECT coalesce(b.payer_id, b.customer_id) FROM sales.billing_document b WHERE b.tenant_id = r.tenant_id AND b.id = r.billing_document_id),
			r.customer_id), r.billing_document_id,
		(SELECT b.document_number FROM sales.billing_document b WHERE b.tenant_id = r.tenant_id AND b.id = r.billing_document_id), r.sales_order_id,
		(SELECT o.document_number FROM sales.sales_order o WHERE o.tenant_id = r.tenant_id AND o.id = r.sales_order_id), r.returns_order_id,
		(SELECT x.document_number FROM sales.returns_order x WHERE x.tenant_id = r.tenant_id AND x.id = r.returns_order_id),
		r.request_date, r.reason, r.status, r.rejection_reason, cur.code, cur.exponent,
		(SELECT sum(i.net_amount)::bigint FROM sales.credit_memo_request_item i WHERE i.tenant_id = r.tenant_id AND i.request_id = r.id),
		(SELECT json_agg(json_build_object('item_no', i.item_no, 'billing_item_no', i.billing_item_no, 'order_item_no', d.order_item_no,
			'item_key', t.item_key, 'description', coalesce(i.description, t.description), 'unit', t.uom_code, 'quantity', trim_scale(i.quantity)::text,
			'billed_quantity', trim_scale(d.quantity)::text, 'billed_amount', d.net_amount, 'net_amount', i.net_amount,
			'account_id', coalesce(i.account_id, t.account_id), 'tax_code', coalesce(i.tax_code, t.tax_code),
			'tax_jurisdiction', coalesce(i.tax_jurisdiction, t.tax_jurisdiction)) ORDER BY i.item_no)
		 FROM sales.credit_memo_request_item i
		 LEFT JOIN sales.billing_document_item d ON d.tenant_id = i.tenant_id AND d.billing_document_id = i.billing_document_id AND d.item_no = i.billing_item_no
		 LEFT JOIN sales.sales_order_item t ON t.tenant_id = d.tenant_id AND t.sales_order_id = d.sales_order_id AND t.item_no = d.order_item_no
		 WHERE i.tenant_id = r.tenant_id AND i.request_id = r.id),
		r.posting_date, r.customer_invoice_id, r.customer_invoice_number, r.journal_entry_year, r.journal_entry_id,
		CASE WHEN r.status = 'cancelled' THEN json_build_object('reason', r.cancellation_reason,
			'cancellation_date', to_char(r.cancellation_date, 'YYYY-MM-DD"T00:00:00Z"'), 'journal_entry_year', r.reversal_entry_year,
			'journal_entry_id', r.reversal_entry_id, 'document', CASE WHEN r.cancellation_invoice_id IS NULL THEN 'reversal' ELSE 'tax_invoice' END,
			'invoice_id', r.cancellation_invoice_id, 'invoice_number', r.cancellation_invoice_number) END,
		r.credit_tax, r.event_date, r.tax_document_deadline, r.original_supply_date, r.tax_rate_date, r.tax_reporting_period, r.version, r.created_at, r.created_by, r.updated_at, r.updated_by
	FROM sales.credit_memo_request r,
		LATERAL (SELECT c.code, c.exponent FROM ref.currency c WHERE c.code = coalesce(r.currency,
			(SELECT b.currency FROM sales.billing_document b WHERE b.tenant_id = r.tenant_id AND b.id = r.billing_document_id))) cur`

// v1 tells whether CreditMemoRequestChanged and CreditMemoRequestPosted
// .v1 describe the request, published beside .v2: a credit memo request
// against a billing document, which they name; a request without one
// (V303) or a debit memo request (V302) is published at .v2 alone.
func (r CreditMemoRequest) v1() bool { return r.BillingDocumentID != nil && r.Kind == CreditRequest }

// columns are where a row of requestSelect is scanned to, in its order.
func (r *CreditMemoRequest) columns() []any {
	return []any{&r.ID, &r.DocumentNumber, &r.Kind, &r.LegalEntityID, &r.CustomerID, &r.BillTo, &r.Payer, &r.BillingDocumentID, &r.BillingDocumentNumber, &r.OrderID,
		&r.OrderNumber, &r.ReturnsOrderID, &r.ReturnsOrderNumber, &r.RequestDate, &r.Reason, &r.Status, &r.RejectionReason, &r.Currency,
		&r.Exponent, &r.Net, &r.Items, &r.PostingDate, &r.InvoiceID, &r.InvoiceNumber, &r.EntryYear, &r.EntryID, &r.Cancellation, &r.CreditTax, &r.EventDate,
		&r.TaxDocumentDeadline, &r.OriginalSupplyDate, &r.TaxRateDate, &r.TaxReportingPeriod, &r.Version, &r.CreatedAt, &r.CreatedBy, &r.UpdatedAt, &r.UpdatedBy}
}

func scanCredit(row pgx.Row) (CreditMemoRequest, error) {
	var r CreditMemoRequest
	err := row.Scan(r.columns()...)
	return r, errs.Wrapf(err, "scan credit memo request")
}

// GetCreditMemoRequest returns a credit memo request of a legal entity
// the caller may act in; another's is not found, so ids cannot be probed
// (04 §4.9).
func GetCreditMemoRequest(ctx context.Context, id uuid.UUID) (CreditMemoRequest, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	return creditRequest(ctx, tx, id, false)
}

// creditRequest reads a credit memo request of a legal entity the caller
// may act in, forUpdate under its row lock (stored).
func creditRequest(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (CreditMemoRequest, error) {
	return stored[CreditMemoRequest]{what: "credit memo request", table: "credit_memo_request", query: requestSelect + ` WHERE r.id = $1`, scan: scanCredit,
		company: func(r CreditMemoRequest) uuid.UUID { return r.LegalEntityID }}.read(ctx, tx, id, forUpdate)
}

// RequestCredit creates a credit memo request, or of the kind
// DebitRequest a debit memo request (V302), which charges the amounts its
// items name, for no returns order and held to nothing billed. Without a
// billing document it is a request of its own (V303, requestFree); against a
// posted billing document (ADR-0067, As built T85c) it is for a returns order's received
// quantities not yet requested, at the billed amount of those quantities
// (creditReturned), or as an amount per billing item with a reason
// (creditAmounts). A billing document the caller cannot read is a wrong
// reference (422 naming billing_document_id); one that is not posted
// takes none (409 sales.billing_document_not_posted). Its sales order's
// row is read FOR UPDATE (ADR-0008), the lock under which returns orders
// are created and billing counts quantities, so two requests against one
// order's billing documents wait for one another and the second is
// judged on what the first asked for: per billing item the requests not
// rejected or cancelled never exceed its billed amount, and no received quantity is
// requested twice; a request for a returns order reads it under its row
// lock first, before the sales order's (lockedReturns), which a receipt's
// reversal takes too (V432), so what it credits stays received. The request is open, dated the company's date today,
// numbered from the company's credit_memo_request range of that date's
// fiscal year. The audit record and CreditMemoRequestChanged are written
// in the request's transaction. Nothing is posted.
func (e *Endpoints) RequestCredit(ctx context.Context, in CreditInput) (CreditMemoRequest, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	if err := creditBasis(in); err != nil {
		return CreditMemoRequest{}, err
	}
	if in.BillingDocumentID == nil {
		return e.requestFree(ctx, tx, p, in)
	}
	b, err := billing(ctx, tx, *in.BillingDocumentID, false)
	if err != nil {
		return CreditMemoRequest{}, problem.Reference(err, "billing_document_id", "billing document", "no billing document with this id that you can access")
	}
	if b.Status != Posted {
		return CreditMemoRequest{}, problem.Conflict("sales.billing_document_not_posted",
			"Billing document "+b.DocumentNumber+" is "+b.Status+"; a credit memo request is against a posted billing document.")
	}
	returns, err := lockedReturns(ctx, tx, in.ReturnsOrderID)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	if _, err := loadOrder(ctx, tx, b.OrderID, true); err != nil { // a billing document's order exists (billing_document_sales_order_fkey)
		return CreditMemoRequest{}, err
	}
	lines, err := creditLines(ctx, tx, b, in, returns)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	le, day, err := e.billedDay(ctx, b, in)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	number, err := e.number(ctx, le.ID, MemoRequestRange, day.Date)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{b.CustomerID})
	if err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: customer of billing document %s: %w", b.ID, err)
	}
	head := creditHead{legalEntity: b.LegalEntityID, customer: b.CustomerID, billing: &b.ID, order: &b.OrderID, number: number, date: day.Date}
	r, err := insertCredit(ctx, tx, p, head, in, lines)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	return r, recordCredit(ctx, "sales.credit_memo_request.create", r, le, names[b.CustomerID].Number, nil)
}

// billedDay is the company of a request against the billing document and
// the company's date today, the request's date, once the company's memo
// rules accept what the request names (requestRules).
func (e *Endpoints) billedDay(ctx context.Context, b BillingDocument, in CreditInput) (tenancy.Entity, config.CompanyDay, error) {
	le, _, err := e.LegalEntities.Entity(ctx, b.LegalEntityID) // a stored document's legal entity exists
	if err != nil {
		return tenancy.Entity{}, config.CompanyDay{}, fmt.Errorf("sales: company of billing document %s: %w", b.ID, err)
	}
	day, err := e.today(ctx, le.Code)
	if err != nil {
		return tenancy.Entity{}, config.CompanyDay{}, err
	}
	rules, _, err := e.memoRules(ctx, le.ID)
	if err != nil {
		return tenancy.Entity{}, config.CompanyDay{}, err
	}
	return le, day, requestRules(rules, in, day.Date)
}

// creditBasis refuses a request that names what only the other kind of
// request names, against a billing document or without one, and one that
// lacks what its kind needs (creditKind); a kind that is neither a credit
// memo request's nor a debit memo request's (422 sales.unknown_kind
// naming kind); a debit memo request for a
// returns order (V302, 422 sales.credit_memo_request_basis); a request that names both a
// returns order and items, or neither (422 sales.credit_memo_request_basis),
// a request by amount without a reason and a reason of white space alone
// (422 request.validation_failed naming reason).
func creditBasis(in CreditInput) error {
	if in.Kind != CreditRequest && in.Kind != DebitRequest {
		return problem.Invalid("sales.unknown_kind", "kind", "A credit memo request is of the kind credit_memo or debit_memo, not "+in.Kind+".")
	}
	if err := creditKind(in); err != nil {
		return err
	}
	if in.Kind == DebitRequest && in.ReturnsOrderID != nil {
		return problem.Invalid("sales.credit_memo_request_basis", "returns_order_id",
			"A debit memo request charges an amount per item (items); what a returns order received is credited, not charged.")
	}
	if (in.ReturnsOrderID == nil) == (len(in.Items) == 0) {
		return problem.Invalid("sales.credit_memo_request_basis", "returns_order_id",
			"A credit memo request is either for a returns order's received quantities (returns_order_id) or for an amount per item (items), not both.")
	}
	if in.Reason == nil {
		if in.ReturnsOrderID != nil {
			return nil
		}
		return problem.Unprocessable("request.validation_failed", "The request is not valid: a credit memo request by amount gives its reason.",
			problem.FieldError{Field: "reason", Code: "required", Message: "required with items"})
	}
	if err := problem.RequireText("reason", *in.Reason); err != nil {
		return fmt.Errorf("sales: reason of a credit memo request: %w", err)
	}
	return nil
}

// creditLine is an item a new request takes: the billing document's item,
// its amount and, for a returns order's item, the quantity credited; or,
// without a billing document (V303), the amount with its description,
// account, tax code and jurisdiction.
type creditLine struct {
	billingItemNo         *int32
	quantity              *string
	net                   money.Minor
	description           *string
	account               *uuid.UUID
	taxCode, jurisdiction *string
}

// creditLines are the items of a new request against the billing
// document, the sales order's row lock held: what its returns order's
// items received and no request took, or the amounts its items name.
// returns is the request's returns order, read under its lock
// (lockedReturns), nil for a request by amount.
func creditLines(ctx context.Context, tx pgx.Tx, b BillingDocument, in CreditInput, returns *ReturnsOrder) ([]creditLine, error) {
	asked, err := creditedSoFar(ctx, tx, b.ID, in.ReturnsOrderID)
	if err != nil {
		return nil, err
	}
	billed := make(map[int32]BillingItem, len(b.Items))
	for _, it := range b.Items {
		billed[it.ItemNo] = it
	}
	if returns == nil {
		return creditAmounts(b, billed, asked, in.Items, in.Kind == CreditRequest)
	}
	r := *returns
	if r.BillingDocumentID != b.ID {
		return nil, problem.Invalid("sales.returns_order_of_other_document", "returns_order_id", fmt.Sprintf(
			"Returns order %s is for billing document %s, not %s.", r.DocumentNumber, r.BillingDocumentNumber, b.DocumentNumber))
	}
	return creditReturned(b, billed, asked, r)
}

// lockedReturns reads a request's returns order, if it names one, under
// its row lock, which receipts and their reversals take (V432), so what
// the request credits stays received. It is taken before the sales
// order's, as a receipt takes it before inventory's locks and a goods
// issue takes those before the sales order's: one order, never a cycle.
func lockedReturns(ctx context.Context, tx pgx.Tx, id *uuid.UUID) (*ReturnsOrder, error) {
	if id == nil {
		return nil, nil
	}
	r, err := returnsOrder(ctx, tx, *id, true)
	if err != nil {
		return nil, problem.Reference(err, "returns_order_id", "returns order", "no returns order with this id that you can access")
	}
	return &r, nil
}

// credited is what the requests of a billing document that are not
// rejected or cancelled (freed) ask for of one of its items: all is the amount they ask for
// together; byQuantity and quantity are the amount and the quantity of
// those that credit quantities, of every returns order; received is the
// quantity those of the returns order in hand credit.
type credited struct {
	all, byQuantity    money.Minor
	quantity, received *big.Rat
}

// freed are the statuses of requests that no longer count against their
// billing items' amounts or their returns orders' received quantities: a
// rejected one and a cancelled one (V307), whose credit memo is reversed.
var freed = []string{Rejected, CreditCancelled}

// creditedSoFar reads what the billing document's credit memo requests
// that are not freed ask for, by the billing item's number (credited): a
// debit memo request (V302) is no part of what was billed; returns is the
// returns order a new request is for, nil for a request by amount.
func creditedSoFar(ctx context.Context, tx pgx.Tx, billingDocument uuid.UUID, returns *uuid.UUID) (map[int32]credited, error) {
	rows, _ := tx.Query(ctx, `SELECT i.billing_item_no, sum(i.net_amount)::bigint, coalesce(sum(i.net_amount) FILTER (WHERE i.quantity IS NOT NULL), 0)::bigint,
			coalesce(sum(i.quantity), 0)::text, coalesce(sum(i.quantity) FILTER (WHERE i.returns_order_id = $2), 0)::text
		FROM sales.credit_memo_request_item i JOIN sales.credit_memo_request r ON r.tenant_id = i.tenant_id AND r.id = i.request_id
		WHERE i.billing_document_id = $1 AND r.status <> ALL($3) AND r.kind = $4 GROUP BY i.billing_item_no ORDER BY i.billing_item_no`,
		billingDocument, returns, freed, CreditRequest)
	out := map[int32]credited{}
	var no int32
	var c credited
	var quantity, received string
	_, err := pgx.ForEachRow(rows, []any{&no, &c.all, &c.byQuantity, &quantity, &received}, func() error {
		c.quantity, c.received = money.ParseRat(quantity), money.ParseRat(received)
		out[no] = c
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sales: read what is requested of billing document %s: %w", billingDocument, err)
	}
	return out, nil
}

// exceedsBilled refuses an amount that, with what the document's other
// requests ask for of the billing item, is more than the item billed
// (422 sales.exceeds_billed_amount naming field).
func exceedsBilled(b BillingDocument, it BillingItem, asked, amount money.Minor, field string) error {
	if amount <= it.Net-asked { // asked is at most the item's amount (credit_memo_request_item_amounts)
		return nil
	}
	return problem.Invalid("sales.exceeds_billed_amount", field, fmt.Sprintf(
		"Item %d of billing document %s billed %s %s, of which its credit memo requests ask for %s; %s more is above what it billed.",
		it.ItemNo, b.DocumentNumber, it.Net.Plain(b.Exponent), b.Currency, asked.Plain(b.Exponent), amount.Plain(b.Exponent)))
}

// creditAmounts checks the amounts a request by amount names: each a
// billing item of the document, once, with a net amount more than zero
// in the document's currency that, when limited (a credit memo request),
// with what the document's other credit memo requests ask for of the
// item, is at most what the item billed; a debit memo request's (V302)
// is held to nothing billed. Every refusal names the request's own field.
func creditAmounts(b BillingDocument, billed map[int32]BillingItem, asked map[int32]credited, in []CreditAmount, limited bool) ([]creditLine, error) {
	lines, named := make([]creditLine, len(in)), make(map[int32]bool, len(in))
	for i, a := range in {
		field, no := fmt.Sprintf("items[%d]", i), *a.BillingItemNo // an item against a billing document names its item (creditKind)
		it, ok := billed[no]
		switch {
		case !ok:
			return nil, problem.Invalid("sales.unknown_billing_item", field+".billing_item_no",
				fmt.Sprintf("Billing document %s has no item %d.", b.DocumentNumber, no))
		case named[no]:
			return nil, problem.Invalid("sales.item_repeated", field+".billing_item_no",
				fmt.Sprintf("A credit memo request names an item once; item %d is named more than once.", no))
		}
		named[no] = true
		net, err := creditNet(i, a, b.Currency, b.Exponent)
		if err != nil {
			return nil, err
		}
		if limited {
			if err := exceedsBilled(b, it, asked[no].all, net, field+".net_amount.amount"); err != nil {
				return nil, err
			}
		}
		lines[i] = creditLine{billingItemNo: &no, net: net}
	}
	return lines, nil
}

// creditNet is item i's amount credited, in minor units of the
// request's currency with its exponent: in that currency (422
// sales.currency_mismatch), with no more decimals than it has (400
// request.invalid_amount) and more than zero (422
// sales.amount_not_positive), each naming the item's field.
func creditNet(i int, a CreditAmount, code string, exp int) (money.Minor, error) {
	field := fmt.Sprintf("items[%d].net_amount", i)
	if a.Currency != code {
		return 0, problem.Invalid("sales.currency_mismatch", field+".currency", "A credit memo request's amounts are in its currency, "+code+".")
	}
	net, err := currency.ParseAmount(a.Value, code, exp, field+".amount")
	if err != nil {
		return 0, fmt.Errorf("sales: amount of item %d of a credit memo request: %w", i+1, err)
	}
	if net <= 0 {
		return 0, problem.Invalid("sales.amount_not_positive", field+".amount", "An amount credited is more than zero.")
	}
	return net, nil
}

// creditReturned are the items of a request for the returns order: for
// each of its items, the quantity received less what the requests not
// rejected took of it, when there is one, at the billed amount of that
// quantity in full (product owner 2026-11-12: no charge is taken off).
// As billing shares an order item's value out (billable), the amount is
// the share of the billing item's amount that the quantity requested of
// it so far, this request included, is of its billed quantity (share),
// less what the earlier requests for quantities took: the requests for
// an item's whole billed quantity add up to its billed amount to the
// minor unit, the last taking the remainder. A quantity whose amount
// rounds to zero is left for a later request, as billing leaves one; a
// returns order that leaves nothing to credit is refused (422
// sales.nothing_to_credit naming returns_order_id), as is an item whose
// amount, with the document's requests by amount, is above what it
// billed (exceedsBilled).
func creditReturned(b BillingDocument, billed map[int32]BillingItem, asked map[int32]credited, r ReturnsOrder) ([]creditLine, error) {
	var lines []creditLine
	for _, ri := range r.Items {
		it, taken := billed[ri.BillingItemNo], asked[ri.BillingItemNo] // a returns order's item is of its billing document (returns_order_item_billing_item_fkey)
		open := money.ParseRat(ri.Received)
		soFar := new(big.Rat).Set(open)
		if taken.quantity != nil {
			open.Sub(open, taken.received)
			soFar.Add(open, taken.quantity)
		}
		amount := share(it.Net, soFar, money.ParseRat(it.Quantity)) - taken.byQuantity
		if open.Sign() <= 0 || amount <= 0 {
			continue
		}
		if err := exceedsBilled(b, it, taken.all, amount, "returns_order_id"); err != nil {
			return nil, err
		}
		quantity, no := money.PlainQuantity(open), ri.BillingItemNo
		lines = append(lines, creditLine{billingItemNo: &no, quantity: &quantity, net: amount})
	}
	if len(lines) == 0 {
		return nil, problem.Invalid("sales.nothing_to_credit", "returns_order_id", "Returns order "+r.DocumentNumber+
			" has nothing to credit: a credit memo request credits what was received of its items and is not yet requested.")
	}
	return lines, nil
}

// share is the part of a total in minor units that part is of whole,
// shared out with money.Allocate against the rest (product owner
// 2026-11-12), so the shares of a whole add up to the total to the minor
// unit; part is at most whole.
func share(total money.Minor, part, whole *big.Rat) money.Minor {
	all := new(big.Rat).SetInt64(int64(total))
	x := new(big.Rat).Mul(all, new(big.Rat).Quo(part, whole))
	out, _ := money.Allocate([]*big.Rat{x, all.Sub(all, x)}) // the two add up to total, which is in range
	return out[0]
}

// creditHead is what a new request's row names besides the client's
// input: its company and customer, its billing document and sales order,
// nil without one, its own currency, nil with one (V303), its number and
// its date.
type creditHead struct {
	legalEntity, customer uuid.UUID
	billing, order        *uuid.UUID
	currency              *string
	number                string
	date                  time.Time
}

// insertCredit writes the request with its items, numbered from 1 in the
// lines' order, and returns it as it reads.
func insertCredit(ctx context.Context, tx pgx.Tx, p reqctx.Principal, h creditHead, in CreditInput, lines []creditLine) (CreditMemoRequest, error) {
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO sales.credit_memo_request (tenant_id, id, document_number, legal_entity_id, customer_id, billing_document_id,
			sales_order_id, returns_order_id, currency, request_date, reason, status, kind, credit_tax, event_date, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $16)`,
		p.TenantID, id, h.number, h.legalEntity, h.customer, h.billing, h.order, in.ReturnsOrderID, h.currency, h.date, in.Reason, Open, in.Kind, in.CreditTax,
		in.EventDate, p.ID); err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: insert credit memo request %s: %w", id, err)
	}
	n := len(lines)
	nos, quantities, amounts := make([]*int32, n), make([]*string, n), make([]money.Minor, n)
	descriptions, accounts, codes, jurisdictions := make([]*string, n), make([]*uuid.UUID, n), make([]*string, n), make([]*string, n)
	for i, l := range lines {
		nos[i], quantities[i], amounts[i] = l.billingItemNo, l.quantity, l.net
		descriptions[i], accounts[i], codes[i], jurisdictions[i] = l.description, l.account, l.taxCode, l.jurisdiction
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales.credit_memo_request_item (tenant_id, request_id, item_no, billing_document_id, billing_item_no,
			returns_order_id, quantity, net_amount, description, account_id, tax_code, tax_jurisdiction)
		SELECT $1, $2, ord::int, $3, n, $4, q::numeric, a, d, acc, c, j
		FROM unnest($5::int[], $6::text[], $7::bigint[], $8::text[], $9::uuid[], $10::text[], $11::text[]) WITH ORDINALITY AS x(n, q, a, d, acc, c, j, ord)`,
		p.TenantID, id, h.billing, in.ReturnsOrderID, nos, quantities, amounts, descriptions, accounts, codes, jurisdictions); err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: write items of credit memo request %s: %w", id, err)
	}
	r, err := scanCredit(tx.QueryRow(ctx, requestSelect+` WHERE r.id = $1`, id))
	if err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: read credit memo request %s: %w", id, err)
	}
	return r, nil
}

// ApproveCredit approves an open credit memo request, once (decide).
func (e *Endpoints) ApproveCredit(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (CreditMemoRequest, error) {
	return e.decide(ctx, id, ifMatch, Approved, nil)
}

// RejectCredit rejects an open credit memo request with the reason, once
// (decide); a reason of white space alone is refused (422
// request.validation_failed naming reason).
func (e *Endpoints) RejectCredit(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (CreditMemoRequest, error) {
	if err := problem.RequireText("reason", reason); err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: reason of a rejection: %w", err)
	}
	return e.decide(ctx, id, ifMatch, Rejected, &reason)
}

// decide approves or rejects an open credit memo request, once
// (ADR-0067, As built T85c): to is Approved, or Rejected with the reason.
// Its row is read FOR UPDATE and only an open one is decided (ADR-0008):
// a second decision waits for the first and is then refused, 412 at the
// version it read or 409 sales.invalid_status at the new one. Deciding is
// by permission, whatever the amount, and nothing sets the person apart
// from the one who created the request (product owner 2026-11-12). A
// rejected request no longer counts against its billing items' amounts
// or its returns order's received quantities. The new status, its audit
// record and CreditMemoRequestChanged are written in the request's
// transaction. Nothing is posted.
func (e *Endpoints) decide(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, to string, reason *string) (CreditMemoRequest, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	r, err := creditRequest(ctx, tx, id, true)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return CreditMemoRequest{}, err
	}
	if r.Status != Open {
		return CreditMemoRequest{}, problem.Conflict("sales.invalid_status",
			"Credit memo request "+r.DocumentNumber+" is "+r.Status+"; only an open one is approved or rejected.")
	}
	le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a stored document's legal entity exists
	if err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: company of credit memo request %s: %w", id, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{r.CustomerID})
	if err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: customer of credit memo request %s: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.credit_memo_request SET status = $2, rejection_reason = $3, version = version + 1, updated_by = $4
		WHERE id = $1 AND status = $5`, id, to, reason, p.ID, Open); err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: mark credit memo request %s %s: %w", id, to, err)
	}
	decided, err := scanCredit(tx.QueryRow(ctx, requestSelect+` WHERE r.id = $1`, id))
	if err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: read credit memo request %s: %w", id, err)
	}
	before := Open
	action := map[string]string{Approved: "sales.credit_memo_request.approve", Rejected: "sales.credit_memo_request.reject"}[to]
	return decided, recordCredit(ctx, action, decided, le, names[r.CustomerID].Number, &before)
}

// recordCredit adds the audit record of a credit memo request's change
// and publishes CreditMemoRequestChanged in the same transaction
// (ADR-0007, ADR-0011), .v2 for every request and .v1 beside it for a
// credit memo request against a billing document (v1); before is its status before, nil when it had
// none. The event names the customer by id and number, never by name
// (product owner, 2026-11-05), and carries the net value, not the items;
// the audit record holds the amounts and quantities asked for and the
// reasons.
func recordCredit(ctx context.Context, action string, r CreditMemoRequest, le tenancy.Entity, customerNumber string, before *string) error {
	net, date := money.EventAmount(r.Net, r.Currency, r.Exponent), r.RequestDate.Format(time.DateOnly)
	payload := map[string]any{"credit_memo_request_id": r.ID, "document_number": r.DocumentNumber, "kind": r.Kind, "legal_entity_id": r.LegalEntityID,
		"legal_entity_code": le.Code, "customer_id": r.CustomerID, "customer_number": customerNumber, "billing_document_id": r.BillingDocumentID,
		"billing_document_number": r.BillingDocumentNumber, "sales_order_id": r.OrderID, "sales_order_number": r.OrderNumber,
		"returns_order_id": r.ReturnsOrderID, "returns_order_number": r.ReturnsOrderNumber, "request_date": date, "net_amount": net,
		"status": r.Status, "status_before": before, "version": r.Version}
	items := make([]map[string]any, len(r.Items))
	for i, it := range r.Items {
		items[i] = map[string]any{"item_no": it.ItemNo, "billing_item_no": it.BillingItemNo, "net_amount": money.EventAmount(it.Net, r.Currency, r.Exponent)}
		if it.Quantity != nil { // a returns order's item, of a billing item with its unit
			items[i]["quantity"] = map[string]string{"value": *it.Quantity, "unit": *it.Unit}
		}
		if it.BillingItemNo == nil { // V303: what the item names itself
			items[i]["description"], items[i]["account_id"], items[i]["tax_code"], items[i]["tax_jurisdiction"] = it.Description, it.AccountID, it.TaxCode, it.TaxJurisdiction
		}
	}
	detail := map[string]any{"document_number": r.DocumentNumber, "kind": r.Kind, "customer_id": r.CustomerID, "billing_document_id": r.BillingDocumentID,
		"billing_document_number": r.BillingDocumentNumber, "sales_order_id": r.OrderID, "returns_order_id": r.ReturnsOrderID,
		"returns_order_number": r.ReturnsOrderNumber, "request_date": date, "reason": r.Reason, "rejection_reason": r.RejectionReason,
		"net_amount": net, "status": r.Status, "status_before": before, "items": items}
	return recordBeside(ctx, action, "credit_memo_request", "credit_memo_request_changed", r.ID, r.v1(), detail, payload)
}
