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
// the date its credit memo's reversal posted on and that reversal's
// journal entry (V307).
type CreditCancellation struct {
	Reason    string    `json:"reason"`
	Date      time.Time `json:"cancellation_date"`
	EntryYear int16     `json:"journal_entry_year"`
	EntryID   uuid.UUID `json:"journal_entry_id"`
}

// CancelCredit cancels a posted credit memo request, once (V307; ADR-0067
// As built V307): receivables reverses its credit memo for sales, the
// context that entered it from the request (receivables.ReverseSourced),
// on the date given, else the memo's own posting date, with the reason,
// as a credit memo a person entered is reversed (ADR-0063 As built T75k),
// and the request becomes cancelled, naming the reversal.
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
func (e *Endpoints) CancelCredit(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in receivables.Reversal) (CreditMemoRequest, error) {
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
	// A posted request names its credit memo (credit_memo_request_posted), entered from the request.
	v, err := e.Invoices.ReverseSourced(ctx, *r.InvoiceID, r.ID, in)
	if err != nil {
		return CreditMemoRequest{}, problem.Led(fmt.Errorf("sales: reverse credit memo %s of credit memo request %s: %w", *r.InvoiceNumber, r.DocumentNumber, err),
			"Credit memo request "+r.DocumentNumber+" cannot be cancelled: ", "posting_date") // the reversal's date is the request's posting_date
	}
	rev := v.Reversal // a reversed memo names its reversal (customer_invoice_reversed)
	if _, err := tx.Exec(ctx, `UPDATE sales.credit_memo_request SET status = $2, cancellation_reason = $3, cancellation_date = $4, reversal_entry_year = $5,
			reversal_entry_id = $6, version = version + 1, updated_by = $7
		WHERE id = $1 AND status = $8`, r.ID, CreditCancelled, in.Reason, rev.PostingDate, rev.EntryYear, rev.EntryID, p.ID, Posted); err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: mark credit memo request %s cancelled: %w", r.ID, err)
	}
	cancelled, err := scanCredit(tx.QueryRow(ctx, requestSelect+` WHERE r.id = $1`, r.ID))
	if err != nil {
		return CreditMemoRequest{}, fmt.Errorf("sales: read credit memo request %s: %w", r.ID, err)
	}
	return cancelled, e.recordCreditCancelled(ctx, cancelled, v)
}

// recordCreditCancelled adds the audit record of a request's cancellation,
// with its reason, and publishes CreditMemoRequestCancelled in the same
// transaction (ADR-0007, ADR-0011). The event names the customer by id
// and number, never by name (product owner, 2026-11-05), and carries what
// CreditMemoRequestPosted did, positive, with the reversal's date and
// entry; not the reason, free text a person wrote, which the request
// keeps.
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
		"customer_invoice_number", "journal_entry_id", "journal_entry_number", "reversal_journal_entry_id", "reversal_journal_entry_number"} {
		detail[k] = payload[k]
	}
	return record(ctx, "sales.credit_memo_request.cancel", "credit_memo_request", "credit_memo_request_cancelled", r.ID, detail, payload)
}

// cancelledPayload is CreditMemoRequestCancelled's payload for the
// cancelled request r and its reversed credit memo v, the entries named by
// number.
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
		"reversal_journal_entry_number": entries[c.EntryID], "status": r.Status, "status_before": Posted, "version": r.Version}
}

// CancelCreditMemoRequest implements POST
// /v1/credit-memo-requests/{id}:cancel (V307).
func (e *Endpoints) CancelCreditMemoRequest(ctx context.Context, req *gen.CreditMemoRequestCancel, params gen.CancelCreditMemoRequestParams) (gen.CancelCreditMemoRequestRes, error) {
	r, err := e.CancelCredit(ctx, params.ID, etag.IfMatch(params.IfMatch),
		receivables.Reversal{Reason: req.Reason, PostingDate: apitypes.Ptr[time.Time](req.PostingDate)})
	if err != nil {
		return nil, err
	}
	out, err := e.creditAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CancelCreditMemoRequestOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}
