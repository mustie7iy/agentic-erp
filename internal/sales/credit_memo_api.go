package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// creditRefs reads what the credit memo requests name by id: their
// companies, their customers, bill-to parties and payers, their items' accounts and, for the posted
// ones, their credit memos' journal entries by number, and for the
// cancelled ones their reversals' entries too.
func (e *Endpoints) creditRefs(ctx context.Context, requests []CreditMemoRequest) (references, error) {
	docs := make([]named, len(requests))
	var entries []uuid.UUID
	for i, r := range requests {
		items := make([]Item, len(r.Items))
		for j, it := range r.Items {
			items[j] = Item{AccountID: it.AccountID}
		}
		docs[i] = named{legalEntity: r.LegalEntityID, customer: r.CustomerID, items: items, parties: []uuid.UUID{r.BillTo, r.Payer}}
		if r.EntryID != nil {
			entries = append(entries, *r.EntryID)
		}
		if r.Cancellation != nil {
			entries = append(entries, r.Cancellation.EntryID)
		}
	}
	refs, err := e.references(ctx, docs)
	if err != nil {
		return references{}, err
	}
	if refs.entries, err = e.Entries.Numbers(ctx, entries); err != nil {
		return references{}, fmt.Errorf("sales: journal entries of %d credit memo requests: %w", len(requests), err)
	}
	return refs, nil
}

// creditAPI is a credit memo request as the API gives it, with what it
// names by id.
func creditAPI(r CreditMemoRequest, refs references) gen.CreditMemoRequest {
	le, customer := refs.companies[r.LegalEntityID], refs.partners[r.CustomerID]
	amount := func(m money.Minor) gen.Money { return apitypes.Money(m, r.Currency, r.Exponent) }
	out := gen.CreditMemoRequest{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), DocumentNumber: r.DocumentNumber, Kind: r.Kind, LegalEntityID: r.LegalEntityID, CompanyCode: le.Code,
		CompanyName: le.Name, CustomerID: r.CustomerID, CustomerNumber: customer.Number, CustomerName: customer.Name,
		BillTo: gen.NewOptSalesOrderParty(orderParty(r.BillTo, refs)), Payer: gen.NewOptSalesOrderParty(orderParty(r.Payer, refs)),
		BillingDocumentID: apitypes.OptUUID(r.BillingDocumentID), BillingDocumentNumber: apitypes.OptString(r.BillingDocumentNumber),
		SalesOrderID: apitypes.OptUUID(r.OrderID), SalesOrderNumber: apitypes.OptString(r.OrderNumber), ReturnsOrderID: apitypes.OptUUID(r.ReturnsOrderID), ReturnsOrderNumber: apitypes.OptString(r.ReturnsOrderNumber),
		RequestDate: r.RequestDate, Reason: apitypes.OptString(r.Reason), Status: r.Status, RejectionReason: apitypes.OptString(r.RejectionReason),
		Currency: r.Currency, NetAmount: amount(r.Net), PostingDate: apitypes.OptDate(r.PostingDate), CustomerInvoiceID: apitypes.OptUUID(r.InvoiceID),
		CustomerInvoiceNumber: apitypes.OptString(r.InvoiceNumber), JournalEntryID: apitypes.OptUUID(r.EntryID), Items: make([]gen.CreditMemoRequestItem, len(r.Items))}
	out.CreditTax, out.EventDate, out.TaxDocumentDeadline = apitypes.OptString(r.CreditTax), apitypes.OptDate(r.EventDate), apitypes.OptDate(r.TaxDocumentDeadline)
	if r.TaxDocumentDeadline != nil {
		out.TaxDocumentLate.SetTo(r.late())
	}
	if r.TaxRateDate != nil { // a debit posted under memo rules (V302b): its document date is its posting date
		out.OriginalSupplyDate, out.TaxRateDate, out.TaxReportingPeriod = apitypes.OptDate(r.OriginalSupplyDate), apitypes.OptDate(r.TaxRateDate),
			apitypes.OptString(r.TaxReportingPeriod)
		out.DocumentDate.SetTo(*r.PostingDate)
	}
	if r.EntryID != nil { // posted: its credit memo's entry's year and number are known with it
		out.JournalEntryYear.SetTo(int32(*r.EntryYear))
		out.JournalEntryNumber.SetTo(refs.entries[*r.EntryID])
	}
	if c := r.Cancellation; c != nil { // cancelled: the entry that took the credit back is known with it
		out.CancellationReason.SetTo(c.Reason)
		out.CancellationDate.SetTo(c.Date)
		out.ReversalJournalEntryID.SetTo(c.EntryID)
		out.ReversalJournalEntryYear.SetTo(int32(c.EntryYear))
		out.ReversalJournalEntryNumber.SetTo(refs.entries[c.EntryID])
		out.CancellationDocument.SetTo(c.Document)
		out.CancellationInvoiceID = apitypes.OptUUID(c.InvoiceID)
		out.CancellationInvoiceNumber = apitypes.OptString(c.InvoiceNumber)
	}
	for i, it := range r.Items {
		account := refs.accounts[it.AccountID]
		item := gen.CreditMemoRequestItem{ItemNo: it.ItemNo, BillingItemNo: apitypes.OptInt32(it.BillingItemNo), OrderItemNo: apitypes.OptInt32(it.OrderItemNo),
			ItemKey: apitypes.OptString(it.ItemKey), Description: it.Description, NetAmount: amount(it.Net), AccountID: it.AccountID,
			AccountNumber: account.Number, AccountName: account.Name, TaxCode: apitypes.OptString(it.TaxCode), TaxJurisdiction: apitypes.OptString(it.TaxJurisdiction)}
		if it.Billed != nil { // an item of a billing document: what it billed, in the order item's unit (V303: none without one)
			item.BilledQuantity.SetTo(gen.Quantity{Value: *it.BilledQuantity, Unit: *it.Unit})
			item.BilledAmount.SetTo(amount(*it.Billed))
		}
		if it.Quantity != nil { // a returns order's item, of a billing document's item
			item.Quantity.SetTo(gen.Quantity{Value: *it.Quantity, Unit: *it.Unit})
		}
		out.Items[i] = item
	}
	return out
}

// creditAnswer is a credit memo request as an operation answers it.
func (e *Endpoints) creditAnswer(ctx context.Context, r CreditMemoRequest) (gen.CreditMemoRequest, error) {
	refs, err := e.creditRefs(ctx, []CreditMemoRequest{r})
	if err != nil {
		return gen.CreditMemoRequest{}, err
	}
	return creditAPI(r, refs), nil
}

// CreateCreditMemoRequest implements POST /v1/credit-memo-requests.
func (e *Endpoints) CreateCreditMemoRequest(ctx context.Context, req *gen.CreditMemoRequestCreate, _ gen.CreateCreditMemoRequestParams) (gen.CreateCreditMemoRequestRes, error) {
	in := CreditInput{Kind: req.Kind.Or(CreditRequest), BillingDocumentID: apitypes.Ptr[uuid.UUID](req.BillingDocumentID), ReturnsOrderID: apitypes.Ptr[uuid.UUID](req.ReturnsOrderID),
		Reason: apitypes.Ptr[string](req.Reason), Items: make([]CreditAmount, len(req.Items)), LegalEntityID: apitypes.Ptr[uuid.UUID](req.LegalEntityID),
		CustomerID: apitypes.Ptr[uuid.UUID](req.CustomerID), Currency: apitypes.Ptr[string](req.Currency), CreditTax: apitypes.Ptr[string](req.CreditTax),
		EventDate: apitypes.Ptr[time.Time](req.EventDate)}
	for i, it := range req.Items {
		in.Items[i] = CreditAmount{BillingItemNo: apitypes.Ptr[int32](it.BillingItemNo), Value: it.NetAmount.Amount, Currency: it.NetAmount.Currency,
			Description: apitypes.Ptr[string](it.Description), AccountID: apitypes.Ptr[uuid.UUID](it.AccountID), TaxCode: apitypes.Ptr[string](it.TaxCode),
			TaxJurisdiction: apitypes.Ptr[string](it.TaxJurisdiction)}
	}
	r, err := e.RequestCredit(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := e.creditAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CreditMemoRequestHeaders{ETag: gen.NewOptString(etag.Format(r.Version)),
		Location: gen.NewOptString("/v1/credit-memo-requests/" + r.ID.String()), Response: out}, nil
}

// GetCreditMemoRequest implements GET /v1/credit-memo-requests/{id}.
func (e *Endpoints) GetCreditMemoRequest(ctx context.Context, params gen.GetCreditMemoRequestParams) (gen.GetCreditMemoRequestRes, error) {
	r, err := GetCreditMemoRequest(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := e.creditAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.GetCreditMemoRequestOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}

// ReleaseCreditMemoRequest implements POST
// /v1/credit-memo-requests/{id}:release, the approval. Its 200 answer is
// the type ogen generates once for every operation that answers a
// CreditMemoRequest with an ETag (CancelCreditMemoRequestOKHeaders).
func (e *Endpoints) ReleaseCreditMemoRequest(ctx context.Context, params gen.ReleaseCreditMemoRequestParams) (gen.ReleaseCreditMemoRequestRes, error) {
	r, err := e.ApproveCredit(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.creditAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CancelCreditMemoRequestOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}

// DeclineCreditMemoRequest implements POST
// /v1/credit-memo-requests/{id}:decline, the rejection.
func (e *Endpoints) DeclineCreditMemoRequest(ctx context.Context, req *gen.CreditMemoRequestReject, params gen.DeclineCreditMemoRequestParams) (gen.DeclineCreditMemoRequestRes, error) {
	r, err := e.RejectCredit(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	out, err := e.creditAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CancelCreditMemoRequestOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}

var creditSort = pagination.Sort{Default: "request_date", Fields: []pagination.Field{
	{Name: "request_date", Column: "r.request_date", Type: "date"}, {Name: "document_number", Column: "r.document_number", Type: "text"},
}}

// ListCreditMemoRequests implements GET /v1/credit-memo-requests: the
// requests of the companies the caller may act in.
func (e *Endpoints) ListCreditMemoRequests(ctx context.Context, params gen.ListCreditMemoRequestsParams) (gen.ListCreditMemoRequestsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, customer, doc := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.CustomerID), apitypes.Ptr[uuid.UUID](params.BillingDocumentID)
	order, returns := apitypes.Ptr[uuid.UUID](params.SalesOrderID), apitypes.Ptr[uuid.UUID](params.ReturnsOrderID)
	scope := fmt.Sprintf("listCreditMemoRequests|%s|%s|%s|%s|%s|%s|%s|%s", le, customer, doc, order, returns, params.Status.Value, params.DocumentNumber.Value,
		params.Kind.Value)
	ks, err := e.Pages.Keyset(creditSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("sales: page of credit memo requests: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("sales: company access for credit memo requests: %w", err)
	}
	query, args := ks.SQL(requestSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR r.customer_id = $4) AND ($5::uuid IS NULL OR r.billing_document_id = $5)
		AND ($6::uuid IS NULL OR r.sales_order_id = $6) AND ($7::uuid IS NULL OR r.returns_order_id = $7)
		AND ($8 = '' OR r.status = $8) AND ($9 = '' OR r.document_number = $9) AND ($10 = '' OR r.kind = $10)`,
		[]any{access.All, access.IDs, le, customer, doc, order, returns, params.Status.Value, params.DocumentNumber.Value, params.Kind.Value})
	rows, _ := tx.Query(ctx, query, args...)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CreditMemoRequest, error) { return scanCredit(row) })
	if err != nil {
		return nil, fmt.Errorf("sales: list credit memo requests: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, found, func(r CreditMemoRequest) (string, uuid.UUID) {
		if ks.Field() == "document_number" {
			return r.DocumentNumber, r.ID
		}
		return r.RequestDate.Format(time.DateOnly), r.ID
	}, func(page []CreditMemoRequest) (references, error) { return e.creditRefs(ctx, page) }, creditAPI)
	if err != nil {
		return nil, err
	}
	return &gen.CreditMemoRequestPage{Items: items, NextPageToken: next}, nil
}

// PostCreditMemoRequest implements POST /v1/credit-memo-requests/{id}:post.
func (e *Endpoints) PostCreditMemoRequest(ctx context.Context, req gen.OptCreditMemoRequestPost, params gen.PostCreditMemoRequestParams) (gen.PostCreditMemoRequestRes, error) {
	r, err := e.PostCredit(ctx, params.ID, etag.IfMatch(params.IfMatch), apitypes.Ptr[time.Time](req.Value.PostingDate))
	if err != nil {
		return nil, err
	}
	out, err := e.creditAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CancelCreditMemoRequestOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}
