package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// downPaymentReferences are what down payments name by id, as their
// consumer reads them: the companies, the customers and the journal
// entries by document number.
type downPaymentReferences struct {
	companies map[uuid.UUID]tenancy.Entity
	partners  map[uuid.UUID]partner.Named
	numbers   map[uuid.UUID]string
}

// downPaymentReferences reads what the down payments name by id, once for
// all of them.
func (e *Endpoints) downPaymentReferences(ctx context.Context, ds []DownPayment) (downPaymentReferences, error) {
	refs := downPaymentReferences{companies: map[uuid.UUID]tenancy.Entity{}}
	var customers, entries []uuid.UUID
	for _, d := range ds {
		customers = append(customers, d.CustomerID)
		for _, id := range []*uuid.UUID{d.ReceiptEntryID, d.EntryID, d.ReversalEntryID} {
			if id != nil {
				entries = append(entries, *id)
			}
		}
		for _, c := range d.Clearings {
			entries = append(entries, c.EntryID)
			if c.ResetEntryID != nil {
				entries = append(entries, *c.ResetEntryID)
			}
		}
		if _, ok := refs.companies[d.LegalEntityID]; ok {
			continue
		}
		le, _, err := e.LegalEntities.Entity(ctx, d.LegalEntityID) // a stored down payment's company exists
		if err != nil {
			return downPaymentReferences{}, fmt.Errorf("receivables: company of customer down payment %s: %w", d.ID, err)
		}
		refs.companies[d.LegalEntityID] = le
	}
	var err error
	if refs.partners, err = e.Partners.Names(ctx, customers); err != nil {
		return downPaymentReferences{}, fmt.Errorf("receivables: customers of %d down payments: %w", len(ds), err)
	}
	if refs.numbers, err = e.Entries.Numbers(ctx, entries); err != nil {
		return downPaymentReferences{}, fmt.Errorf("receivables: journal entries of %d down payments: %w", len(ds), err)
	}
	return refs, nil
}

// entryNumber is the document number of the entry, unset for none.
func (r downPaymentReferences) entryNumber(id *uuid.UUID) gen.OptString {
	if id == nil {
		return gen.OptString{}
	}
	return gen.NewOptString(r.numbers[*id])
}

// downPaymentToAPI is a down payment as the API gives it, with what it
// names by id.
func downPaymentToAPI(d DownPayment, refs downPaymentReferences) gen.CustomerDownPayment {
	le, customer := refs.companies[d.LegalEntityID], refs.partners[d.CustomerID]
	out := gen.CustomerDownPayment{ID: d.ID, Version: d.Version, CreatedAt: d.CreatedAt, CreatedBy: d.CreatedBy, UpdatedAt: d.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(d.UpdatedBy), DocumentNumber: d.DocumentNumber, Status: d.Status, LegalEntityID: d.LegalEntityID, CompanyCode: le.Code,
		CompanyName: le.Name, CustomerID: d.CustomerID, CustomerNumber: customer.Number, CustomerName: customer.Name,
		Amount: apitypes.Money(d.Amount, d.Currency, d.Exponent), TaxCode: apitypes.OptString(d.TaxCode), TaxJurisdiction: apitypes.OptString(d.TaxJurisdiction),
		TaxAmount: apitypes.Money(d.TaxAmount, d.Currency, d.Exponent), DueDate: d.DueDate, Reference: apitypes.OptString(d.Reference),
		CancelReason: apitypes.OptString(d.CancelReason), ReceiptJournalEntryID: apitypes.OptUUID(d.ReceiptEntryID),
		ReceiptJournalEntryNumber: refs.entryNumber(d.ReceiptEntryID), JournalEntryID: apitypes.OptUUID(d.EntryID),
		JournalEntryNumber: refs.entryNumber(d.EntryID), PostingDate: apitypes.OptDate(d.PostingDate), ReversalJournalEntryID: apitypes.OptUUID(d.ReversalEntryID),
		ReversalJournalEntryNumber: refs.entryNumber(d.ReversalEntryID), ReversalReason: apitypes.OptString(d.ReversalReason)}
	if d.EntryYear != nil {
		out.JournalEntryYear.SetTo(int32(*d.EntryYear))
	}
	left, leftTax := d.left()
	out.LeftAmount, out.LeftTaxAmount = gen.NewOptMoney(apitypes.Money(left, d.Currency, d.Exponent)), gen.NewOptMoney(apitypes.Money(leftTax, d.Currency, d.Exponent))
	out.Clearings = make([]gen.CustomerDownPaymentClearing, len(d.Clearings))
	for i, c := range d.Clearings {
		out.Clearings[i] = gen.CustomerDownPaymentClearing{ID: c.ID, CustomerInvoiceID: c.InvoiceID, CustomerInvoiceNumber: c.InvoiceNumber,
			Amount: apitypes.Money(c.Amount, d.Currency, d.Exponent), TaxAmount: apitypes.Money(c.TaxAmount, d.Currency, d.Exponent), JournalEntryID: c.EntryID,
			JournalEntryYear: int32(c.EntryYear), JournalEntryNumber: refs.numbers[c.EntryID], PostingDate: c.PostingDate, Status: c.Status,
			ReversalJournalEntryID: apitypes.OptUUID(c.ResetEntryID), ReversalJournalEntryNumber: refs.entryNumber(c.ResetEntryID)}
	}
	return out
}

// downPaymentResponse is the down payment with what it names, and its
// entity tag.
func (e *Endpoints) downPaymentResponse(ctx context.Context, d DownPayment) (gen.CustomerDownPayment, gen.OptString, error) {
	refs, err := e.downPaymentReferences(ctx, []DownPayment{d})
	if err != nil {
		return gen.CustomerDownPayment{}, gen.OptString{}, err
	}
	return downPaymentToAPI(d, refs), gen.NewOptString(etag.Format(d.Version)), nil
}

// CreateCustomerDownPayment implements POST /v1/customer-down-payments.
func (e *Endpoints) CreateCustomerDownPayment(ctx context.Context, req *gen.CustomerDownPaymentCreate,
	_ gen.CreateCustomerDownPaymentParams) (gen.CreateCustomerDownPaymentRes, error) {
	d, err := e.RequestDownPayment(ctx, DownPaymentInput{LegalEntityID: req.LegalEntityID, CustomerID: req.CustomerID,
		Amount: Amount{req.Amount.Amount, req.Amount.Currency}, TaxCode: apitypes.Ptr[string](req.TaxCode), TaxJurisdiction: apitypes.Ptr[string](req.TaxJurisdiction),
		DueDate: req.DueDate, Reference: apitypes.Ptr[string](req.Reference)})
	if err != nil {
		return nil, err
	}
	out, tag, err := e.downPaymentResponse(ctx, d)
	if err != nil {
		return nil, err
	}
	return &gen.CustomerDownPaymentHeaders{ETag: tag, Location: gen.NewOptString("/v1/customer-down-payments/" + d.ID.String()), Response: out}, nil
}

// GetCustomerDownPayment implements GET /v1/customer-down-payments/{id}.
func (e *Endpoints) GetCustomerDownPayment(ctx context.Context, params gen.GetCustomerDownPaymentParams) (gen.GetCustomerDownPaymentRes, error) {
	d, err := GetDownPayment(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, tag, err := e.downPaymentResponse(ctx, d)
	if err != nil {
		return nil, err
	}
	return &gen.GetCustomerDownPaymentOKHeaders{ETag: tag, Response: out}, nil
}

// changed answers a change to a down payment.
func (e *Endpoints) changed(ctx context.Context, d DownPayment, err error) (*gen.CancelCustomerDownPaymentOKHeaders, error) {
	if err != nil {
		return nil, err
	}
	out, tag, err := e.downPaymentResponse(ctx, d)
	if err != nil {
		return nil, err
	}
	return &gen.CancelCustomerDownPaymentOKHeaders{ETag: tag, Response: out}, nil
}

// ReceiveCustomerDownPayment implements POST /v1/customer-down-payments/{id}:receive.
func (e *Endpoints) ReceiveCustomerDownPayment(ctx context.Context, req *gen.CustomerDownPaymentReceive,
	params gen.ReceiveCustomerDownPaymentParams) (gen.ReceiveCustomerDownPaymentRes, error) {
	d, err := e.ReceiveDownPayment(ctx, params.ID, etag.IfMatch(params.IfMatch),
		DownPaymentReceipt{EntryID: req.ReceiptJournalEntryID, PostingDate: apitypes.Ptr[time.Time](req.PostingDate)})
	return e.changed(ctx, d, err)
}

// CancelCustomerDownPayment implements POST /v1/customer-down-payments/{id}:cancel.
func (e *Endpoints) CancelCustomerDownPayment(ctx context.Context, req *gen.ReasonInput,
	params gen.CancelCustomerDownPaymentParams) (gen.CancelCustomerDownPaymentRes, error) {
	d, err := e.CancelDownPayment(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	return e.changed(ctx, d, err)
}

// ReverseCustomerDownPayment implements POST /v1/customer-down-payments/{id}:reverse.
func (e *Endpoints) ReverseCustomerDownPayment(ctx context.Context, req *gen.ReasonInput,
	params gen.ReverseCustomerDownPaymentParams) (gen.ReverseCustomerDownPaymentRes, error) {
	d, err := e.ReverseDownPayment(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	return e.changed(ctx, d, err)
}

// ClearCustomerDownPayment implements POST /v1/customer-down-payments/{id}:clear.
func (e *Endpoints) ClearCustomerDownPayment(ctx context.Context, req *gen.CustomerDownPaymentClear,
	params gen.ClearCustomerDownPaymentParams) (gen.ClearCustomerDownPaymentRes, error) {
	in := DownPaymentClearingInput{InvoiceID: req.CustomerInvoiceID, PostingDate: apitypes.Ptr[time.Time](req.PostingDate)}
	if a, ok := req.Amount.Get(); ok {
		in.Amount = &Amount{a.Amount, a.Currency}
	}
	d, err := e.ClearDownPayment(ctx, params.ID, etag.IfMatch(params.IfMatch), in)
	return e.changed(ctx, d, err)
}

// ReverseCustomerDownPaymentClearing implements POST
// /v1/customer-down-payments/{id}:reverseClearing.
func (e *Endpoints) ReverseCustomerDownPaymentClearing(ctx context.Context,
	params gen.ReverseCustomerDownPaymentClearingParams) (gen.ReverseCustomerDownPaymentClearingRes, error) {
	d, err := e.ReverseDownPaymentClearing(ctx, params.ID, etag.IfMatch(params.IfMatch))
	return e.changed(ctx, d, err)
}

var downPaymentSort = pagination.Sort{Default: "due_date", Fields: []pagination.Field{{Name: "due_date", Column: "d.due_date", Type: "date"}}}

// ListCustomerDownPayments implements GET /v1/customer-down-payments.
func (e *Endpoints) ListCustomerDownPayments(ctx context.Context, params gen.ListCustomerDownPaymentsParams) (gen.ListCustomerDownPaymentsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, customer := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.CustomerID)
	scope := fmt.Sprintf("listCustomerDownPayments|%s|%s|%s", le, customer, params.Status.Value)
	ks, err := e.Pages.Keyset(downPaymentSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("receivables: company access: %w", err)
	}
	q, args := ks.SQL(downPaymentSelect+` WHERE ($1 OR d.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR d.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR d.customer_id = $4) AND ($5 = '' OR d.status = $5)`, []any{access.All, access.IDs, le, customer, params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	ds, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (DownPayment, error) { return scanDownPayment(r) })
	if err != nil {
		return nil, fmt.Errorf("receivables: list customer down payments: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, ds, func(d DownPayment) (string, uuid.UUID) { return d.DueDate.Format(time.DateOnly), d.ID },
		func(ds []DownPayment) (downPaymentReferences, error) { return e.downPaymentReferences(ctx, ds) }, downPaymentToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.CustomerDownPaymentPage{Items: items, NextPageToken: next}, nil
}
