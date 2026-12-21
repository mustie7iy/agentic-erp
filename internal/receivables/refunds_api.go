package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// refundReferences reads what refunds name by id, once for all of them:
// the companies, the customers and the journal entries by number (their
// items' and their payments' postings).
func (e *Endpoints) refundReferences(ctx context.Context, rs []Refund) (downPaymentReferences, error) {
	refs := downPaymentReferences{companies: map[uuid.UUID]tenancy.Entity{}}
	var customers, entries []uuid.UUID
	for _, r := range rs {
		customers = append(customers, r.CustomerID)
		for _, it := range r.Items {
			entries = append(entries, it.EntryID)
		}
		if r.EntryID != nil {
			entries = append(entries, *r.EntryID)
		}
		if _, ok := refs.companies[r.LegalEntityID]; ok {
			continue
		}
		le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a stored refund's company exists
		if err != nil {
			return downPaymentReferences{}, fmt.Errorf("receivables: company of customer refund %s: %w", r.ID, err)
		}
		refs.companies[r.LegalEntityID] = le
	}
	var err error
	if refs.partners, err = e.Partners.Names(ctx, customers); err != nil {
		return downPaymentReferences{}, fmt.Errorf("receivables: customers of %d refunds: %w", len(rs), err)
	}
	if refs.numbers, err = e.Entries.Numbers(ctx, entries); err != nil {
		return downPaymentReferences{}, fmt.Errorf("receivables: journal entries of %d refunds: %w", len(rs), err)
	}
	return refs, nil
}

// refundToAPI is a refund as the API gives it, with what it names by id.
func refundToAPI(r Refund, refs downPaymentReferences) gen.CustomerRefund {
	le, customer := refs.companies[r.LegalEntityID], refs.partners[r.CustomerID]
	out := gen.CustomerRefund{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), DocumentNumber: r.DocumentNumber, Status: r.Status, LegalEntityID: r.LegalEntityID, CompanyCode: le.Code,
		CompanyName: le.Name, CustomerID: r.CustomerID, CustomerNumber: customer.Number, CustomerName: customer.Name,
		Amount: apitypes.Money(r.Amount, r.Currency, r.Exponent), PaymentMethod: apitypes.OptString(r.PaymentMethod), Reference: apitypes.OptString(r.Reference),
		RequestedOn: r.RequestedOn, CancelReason: apitypes.OptString(r.CancelReason), PaymentRunID: apitypes.OptUUID(r.PaymentRunID), PaymentRunNumber: apitypes.OptString(r.PaymentRunNumber),
		PaymentID: apitypes.OptUUID(r.PaymentID), JournalEntryID: apitypes.OptUUID(r.EntryID), JournalEntryNumber: refs.entryNumber(r.EntryID),
		PaidOn: apitypes.OptDate(r.PaidOn), Items: make([]gen.CustomerRefundItem, len(r.Items)), CustomerInvoiceID: apitypes.OptUUID(r.InvoiceID),
		CustomerInvoiceNumber: apitypes.OptString(r.InvoiceNumber)}
	if r.EntryYear != nil {
		out.JournalEntryYear.SetTo(int32(*r.EntryYear))
	}
	for i, it := range r.Items {
		out.Items[i] = gen.CustomerRefundItem{FiscalYear: int32(it.FiscalYear), JournalEntryID: it.EntryID, JournalEntryNumber: refs.numbers[it.EntryID],
			LineNo: it.LineNo, Amount: apitypes.Money(it.Amount, r.Currency, r.Exponent), PostingDate: it.PostingDate}
	}
	return out
}

// RefundAnswer is the refund as the API answers it, with what it names,
// and its entity tag: receivables' own handlers' and sales' when it pays a
// credit memo request's credit out (V306).
func (e *Endpoints) RefundAnswer(ctx context.Context, r Refund) (gen.CustomerRefund, gen.OptString, error) {
	refs, err := e.refundReferences(ctx, []Refund{r})
	if err != nil {
		return gen.CustomerRefund{}, gen.OptString{}, err
	}
	return refundToAPI(r, refs), gen.NewOptString(etag.Format(r.Version)), nil
}

// CreateCustomerRefund implements POST /v1/customer-refunds.
func (e *Endpoints) CreateCustomerRefund(ctx context.Context, req *gen.CustomerRefundCreate,
	_ gen.CreateCustomerRefundParams) (gen.CreateCustomerRefundRes, error) {
	in := RefundInput{LegalEntityID: req.LegalEntityID, CustomerID: req.CustomerID, Items: make([]ledger.ItemRef, len(req.Items)),
		PaymentMethod: apitypes.Ptr[string](req.PaymentMethod), Reference: apitypes.Ptr[string](req.Reference)}
	for i, it := range req.Items {
		in.Items[i] = ledger.ItemRef{FiscalYear: int16(it.FiscalYear), EntryID: it.JournalEntryID, LineNo: it.LineNo} //nolint:gosec // the contract bounds the year to 1900–2999
	}
	r, err := e.RequestRefund(ctx, in)
	if err != nil {
		return nil, err
	}
	out, tag, err := e.RefundAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CustomerRefundHeaders{ETag: tag, Location: gen.NewOptString("/v1/customer-refunds/" + r.ID.String()), Response: out}, nil
}

// RefundCustomerCreditMemo implements POST
// /v1/customer-invoices/{id}:refund (V015).
func (e *Endpoints) RefundCustomerCreditMemo(ctx context.Context, req *gen.CustomerCreditMemoRefund,
	params gen.RefundCustomerCreditMemoParams) (gen.RefundCustomerCreditMemoRes, error) {
	r, err := e.RefundCreditMemo(ctx, params.ID, etag.IfMatch(params.IfMatch), apitypes.Ptr[string](req.PaymentMethod), apitypes.Ptr[string](req.Reference))
	if err != nil {
		return nil, err
	}
	out, tag, err := e.RefundAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CustomerRefundHeaders{ETag: tag, Location: gen.NewOptString("/v1/customer-refunds/" + r.ID.String()), Response: out}, nil
}

// GetCustomerRefund implements GET /v1/customer-refunds/{id}.
func (e *Endpoints) GetCustomerRefund(ctx context.Context, params gen.GetCustomerRefundParams) (gen.GetCustomerRefundRes, error) {
	r, err := GetRefund(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, tag, err := e.RefundAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.GetCustomerRefundOKHeaders{ETag: tag, Response: out}, nil
}

// CancelCustomerRefund implements POST /v1/customer-refunds/{id}:cancel.
func (e *Endpoints) CancelCustomerRefund(ctx context.Context, req *gen.ReasonInput,
	params gen.CancelCustomerRefundParams) (gen.CancelCustomerRefundRes, error) {
	r, err := e.CancelRefund(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	out, tag, err := e.RefundAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.CancelCustomerRefundOKHeaders{ETag: tag, Response: out}, nil
}

var refundSort = pagination.Sort{Default: "requested_on", Fields: []pagination.Field{{Name: "requested_on", Column: "d.requested_on", Type: "date"}}}

// refundList lists refunds by the day requested.
var refundList = documentList[Refund, downPaymentReferences, gen.CustomerRefund]{op: "listCustomerRefunds", sort: refundSort, query: refundSelect,
	scan: scanRefund, key: func(r Refund) (string, uuid.UUID) { return r.RequestedOn.Format(time.DateOnly), r.ID },
	refs: (*Endpoints).refundReferences, toAPI: refundToAPI}

// ListCustomerRefunds implements GET /v1/customer-refunds.
func (e *Endpoints) ListCustomerRefunds(ctx context.Context, params gen.ListCustomerRefundsParams) (gen.ListCustomerRefundsRes, error) {
	items, next, err := refundList.page(ctx, e, documentFilter{params.LegalEntityID, params.CustomerID, params.Status.Value, params.OrderBy, params.PageToken,
		params.PageSize})
	if err != nil {
		return nil, err
	}
	return &gen.CustomerRefundPage{Items: items, NextPageToken: next}, nil
}
