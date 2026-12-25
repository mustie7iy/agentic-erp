package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// CreditCancelled is the status of a posted credit memo request that was
// cancelled, its credit memo reversed (V307; ADR-0067 As built V307).
// Like a rejected one, it no longer counts against its billing items'
// amounts or its returns order's received quantities.
const CreditCancelled = "cancelled"

// CreditCancellation is how a posted request was cancelled: the reason,
// the date the credit was taken back on and the entry that took it back
// (V307), its credit memo's reversal or, by the company's memo rules, the
// additional tax invoice that gave its tax back (Document, InvoiceID and
// InvoiceNumber; V307b).
type CreditCancellation struct {
	Reason        string     `json:"reason"`
	Date          time.Time  `json:"cancellation_date"`
	EntryYear     int16      `json:"journal_entry_year"`
	EntryID       uuid.UUID  `json:"journal_entry_id"`
	Document      string     `json:"document"`
	InvoiceID     *uuid.UUID `json:"invoice_id"`
	InvoiceNumber *string    `json:"invoice_number"`
}

// How a posted request's credit is taken back (V307b): its credit memo
// reversed, or an additional tax invoice posted naming it.
const (
	CancelReversal   = "reversal"
	CancelTaxInvoice = "tax_invoice"
)

// CreditCancel is what cancelling a posted request takes: the reason, the
// date the credit is taken back on, nil for the default, and whether its
// credit memo was given to the customer outside the ERP (V307b).
type CreditCancel struct {
	Reason      string
	PostingDate *time.Time
	Issued      bool
}

// CancelCredit cancels a posted credit memo request, once (V307; ADR-0067
// As built V307, V307b). Its credit is taken back by takeBack: by
// default receivables reverses its credit memo for sales, the context
// that entered it from the request (receivables.ReverseSourced), on the
// date given, else the memo's own posting date, with the reason, as a
// credit memo a person entered is reversed (ADR-0063 As built T75k); by
// the company's memo rules a tax credit note that was issued or reported
// is never reversed, and an additional tax invoice naming it gives its
// tax back instead (restore). The request becomes cancelled, naming what
// took the credit back.
//
// The request's row is read FOR UPDATE and only a posted one is cancelled
// (ADR-0008): a second cancellation waits for the first and then meets
// another version (412) or, at the new version, another status (409
// sales.invalid_status). The billing document's sales order, when the
// request has one (V303), is read FOR UPDATE next, as PostCredit takes it, so the posted credits of one order
// that creditTax counts do not change under a posting, then receivables
// takes the credit memo's row and the ledger the entry's lock. The
// reversal's own rules refuse a credit no longer open: a memo whose item
// is cleared (a payment applied, a refund paid; 409
// receivables.document_cleared) or reserved (a refund requested, a
// payment run; 409 ledger.item_reserved), a date before the memo posted
// or in a period not open; the refusal leads with the request and leaves
// everything as it was. The request's change, its audit record and
// CreditMemoRequestCancelled are written with the reversal, or nothing is.
func (e *Endpoints) CancelCredit(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in CreditCancel) (CreditMemoRequest, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	if err := problem.RequireText("reason", in.Reason); err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: reason of a credit memo request's cancellation: %w", err)
	}
	r, err := creditRequest(ctx, tx, id, true)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return CreditMemoRequest{}, err
	}
	if r.Status != Posted {
		return CreditMemoRequest{}, problem.Conflict("sales.invalid_status",
			"Credit memo request "+r.DocumentNumber+" is "+r.Status+"; only a posted one is cancelled.")
	}
	if r.OrderID != nil { // a request without a billing document has no order (V303)
		if _, err := loadOrder(ctx, tx, *r.OrderID, true); err != nil { // a request's order exists (credit_memo_request_billing_document_fkey)
			return CreditMemoRequest{}, err
		}
	}
	v, back, err := e.takeBack(ctx, r, in)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.credit_memo_request SET status = $2, cancellation_reason = $3, cancellation_date = $4, reversal_entry_year = $5,
			reversal_entry_id = $6, cancellation_invoice_id = $7, cancellation_invoice_number = $8, version = version + 1, updated_by = $9
		WHERE id = $1 AND status = $10`, r.ID, CreditCancelled, in.Reason, back.Date, back.EntryYear, back.EntryID, back.InvoiceID, back.InvoiceNumber,
		p.ID, Posted); err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: mark credit memo request %s cancelled: %w", r.ID, err)
	}
	cancelled, err := scanCredit(tx.QueryRow(ctx, requestSelect+` WHERE r.id = $1`, r.ID))
	if err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: read credit memo request %s: %w", r.ID, err)
	}
	return cancelled, e.recordCreditCancelled(ctx, cancelled, v)
}

// takeBack takes the posted request's credit back and returns its memo,
// as it is then, and what took the credit back (its reason left out):
// the memo's reversal, or the additional tax invoice the company's memo
// rules post instead (restores, restore). A refusal leads with the
// request.
func (e *Endpoints) takeBack(ctx context.Context, r CreditMemoRequest, in CreditCancel) (receivables.Invoice, CreditCancellation, error) {
	rules, le, err := e.memoRules(ctx, r.LegalEntityID)
	if err != nil {
		return receivables.Invoice{}, CreditCancellation{}, err
	}
	// A posted request names its credit memo (credit_memo_request_posted), entered from the request. It is
	// locked before deciding by whether it was issued: an e-invoice rendered of it meanwhile waits (receivables.HoldInvoice's
	// share lock, taken by einvoicing's stillPosted).
	memo, err := e.Invoices.LockedInvoice(ctx, *r.InvoiceID)
	if err != nil {
		return receivables.Invoice{}, CreditCancellation{}, fmt.Errorf("sales: credit memo %s of credit memo request %s: %w", *r.InvoiceNumber, r.DocumentNumber, err)
	}
	restores, err := e.restores(ctx, rules, r, memo, in.Issued)
	if err != nil {
		return receivables.Invoice{}, CreditCancellation{}, err
	}
	if restores {
		t, err := e.restore(ctx, r, memo, le, in.PostingDate)
		if err != nil {
			return receivables.Invoice{}, CreditCancellation{}, err
		}
		// A posted document names its posting date and entry (customer_invoice_posted).
		return memo, CreditCancellation{Date: *t.PostingDate, EntryYear: *t.EntryYear, EntryID: *t.EntryID, Document: CancelTaxInvoice, InvoiceID: &t.ID,
			InvoiceNumber: &t.DocumentNumber}, nil
	}
	v, err := e.Invoices.ReverseSourced(ctx, memo.ID, r.ID, receivables.Reversal{Reason: in.Reason, PostingDate: in.PostingDate})
	if err != nil {
		return receivables.Invoice{}, CreditCancellation{}, problem.Led(fmt.Errorf("sales: reverse credit memo %s of credit memo request %s: %w",
			memo.DocumentNumber, r.DocumentNumber, err), "Credit memo request "+r.DocumentNumber+" cannot be cancelled: ", "posting_date") // the reversal's date is the request's posting_date
	}
	rev := v.Reversal // a reversed memo names its reversal (customer_invoice_reversed)
	return v, CreditCancellation{Date: rev.PostingDate, EntryYear: rev.EntryYear, EntryID: rev.EntryID, Document: CancelReversal}, nil
}

// recordCreditCancelled adds the audit record of a request's cancellation,
// with its reason, and publishes CreditMemoRequestCancelled in the same
// transaction (ADR-0007, ADR-0011). The event names the customer by id
// and number, never by name (product owner, 2026-11-05), and carries what
// CreditMemoRequestPosted did, positive, with the date and entry that
// took the credit back and how (cancellation_document, with the
// additional tax invoice, V307b); not the reason, free text a person
// wrote, which the request keeps.
func (e *Endpoints) recordCreditCancelled(ctx context.Context, r CreditMemoRequest, v receivables.Invoice) error {
	le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a stored document's legal entity exists
	if err != nil {
		return fmt.Errorf("sales: company of credit memo request %s: %w", r.ID, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{r.CustomerID})
	if err != nil {
		return fmt.Errorf("sales: customer of credit memo request %s: %w", r.ID, err)
	}
	c := r.Cancellation // a cancelled request names its cancellation (credit_memo_request_cancelled)
	entries, err := e.Entries.Numbers(ctx, []uuid.UUID{*r.EntryID, c.EntryID})
	if err != nil {
		return fmt.Errorf("sales: journal entries of credit memo request %s: %w", r.ID, err)
	}
	payload := cancelledPayload(r, v, le, names[r.CustomerID].Number, entries)
	detail := map[string]any{"document_number": r.DocumentNumber, "kind": r.Kind, "customer_id": r.CustomerID, "billing_document_id": r.BillingDocumentID,
		"status": r.Status, "status_before": Posted, "reason": c.Reason}
	for _, k := range []string{"posting_date", "cancellation_date", "net_amount", "tax_amount", "gross_amount", "customer_invoice_id",
		"customer_invoice_number", "journal_entry_id", "journal_entry_number", "reversal_journal_entry_id", "reversal_journal_entry_number",
		"cancellation_document", "cancellation_invoice_id", "cancellation_invoice_number"} {
		detail[k] = payload[k]
	}
	return record(ctx, "sales.credit_memo_request.cancel", "credit_memo_request", "credit_memo_request_cancelled", r.ID, detail, payload)
}

// cancelledPayload is CreditMemoRequestCancelled's payload for the
// cancelled request r and its credit memo v, reversed or kept, the
// entries named by number.
func cancelledPayload(r CreditMemoRequest, v receivables.Invoice, le tenancy.Entity, customerNumber string, entries map[uuid.UUID]string) map[string]any {
	amount := func(m money.Minor) any { return money.EventAmount(m, r.Currency, r.Exponent) }
	c := r.Cancellation
	return map[string]any{"credit_memo_request_id": r.ID, "document_number": r.DocumentNumber, "kind": r.Kind, "legal_entity_id": r.LegalEntityID,
		"legal_entity_code": le.Code, "customer_id": r.CustomerID, "customer_number": customerNumber, "billing_document_id": r.BillingDocumentID,
		"billing_document_number": r.BillingDocumentNumber, "sales_order_id": r.OrderID, "sales_order_number": r.OrderNumber,
		"returns_order_id": r.ReturnsOrderID, "returns_order_number": r.ReturnsOrderNumber, "posting_date": r.PostingDate.Format(time.DateOnly),
		"cancellation_date": c.Date.Format(time.DateOnly), "net_amount": amount(r.Net), "tax_amount": amount(v.Tax), "gross_amount": amount(v.Gross),
		"customer_invoice_id": v.ID, "customer_invoice_number": v.DocumentNumber, "journal_entry_id": r.EntryID, "journal_entry_year": r.EntryYear,
		"journal_entry_number": entries[*r.EntryID], "reversal_journal_entry_id": c.EntryID, "reversal_journal_entry_year": c.EntryYear,
		"reversal_journal_entry_number": entries[c.EntryID], "cancellation_document": c.Document, "cancellation_invoice_id": c.InvoiceID,
		"cancellation_invoice_number": c.InvoiceNumber, "status": r.Status, "status_before": Posted, "version": r.Version}
}

// CancelCreditMemoRequest implements POST
// /v1/credit-memo-requests/{id}:cancel (V307, V307b).
func (e *Endpoints) CancelCreditMemoRequest(ctx context.Context, req *gen.CreditMemoRequestCancel, params gen.CancelCreditMemoRequestParams) (gen.CancelCreditMemoRequestRes, error) {
	r, err := e.CancelCredit(ctx, params.ID, etag.IfMatch(params.IfMatch),
		CreditCancel{Reason: req.Reason, PostingDate: apitypes.Ptr[time.Time](req.PostingDate), Issued: req.IssuedToCustomer.Or(false)})
	if err != nil {
		return nil, err
	}
	out, err := e.creditAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CancelCreditMemoRequestOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}
