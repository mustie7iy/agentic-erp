package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Requesting a customer down payment or a refund, and refunding a credit
// memo request's credit memo, on the records' forms (lane scrcoll,
// collforms.go): what differs from the collector's forms is what is sent.

// The longest reference the API keeps on a down payment or a refund.
const maxArReference = 40

// arRequestSend checks what a down payment's, a refund's or a credit memo
// request's form typed and sends it; checked is false, nothing sent, when
// something is wrong (said at its field).
func (s *Server) arRequestSend(r *http.Request, m me, kind string, t *collTyped, key string, company, customer uuid.UUID) (any, error, bool) {
	ctx := r.Context()
	var method, reference gen.OptString
	setString(&method, t.values[ui.FieldCollPaymentMethod])
	collOptional(t, ui.FieldCollReference, maxArReference, &reference)
	switch kind {
	case ui.CollDownPayments:
		body := downPaymentBody(r, t, company, customer)
		body.Reference = reference
		if t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.CreateCustomerDownPayment(ctx, &body, gen.CreateCustomerDownPaymentParams{IdempotencyKey: key})
		return res, err, true
	case ui.CollRefunds:
		body := gen.CustomerRefundCreate{LegalEntityID: company, CustomerID: customer, PaymentMethod: method, Reference: reference}
		for _, c := range t.items {
			if ref, ok := downPaymentRef(c); ok {
				body.Items = append(body.Items, ref)
			}
		}
		if len(body.Items) == 0 {
			t.fail(ui.FieldClearingItem, i18n.ArDocMemoItemsNeeded)
		}
		if t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.CreateCustomerRefund(ctx, &body, gen.CreateCustomerRefundParams{IdempotencyKey: key})
		return res, err, true
	default:
		return s.requestRefundSend(r, m, t, key, company, gen.CustomerCreditMemoRefund{PaymentMethod: method, Reference: reference})
	}
}

// downPaymentBody is the down payment to request: its amount in the
// currency typed, its tax code and emirate, its due date.
func downPaymentBody(r *http.Request, t *collTyped, company, customer uuid.UUID) gen.CustomerDownPaymentCreate {
	v := t.values
	body := gen.CustomerDownPaymentCreate{LegalEntityID: company, CustomerID: customer}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	amount, valid := loc.Amount(v[ui.FieldCollAmount])
	switch {
	case v[ui.FieldCollAmount] == "":
		t.fail(ui.FieldCollAmount, i18n.ArDocAmountNeeded)
	case !valid:
		t.fail(ui.FieldCollAmount, i18n.CollectionAmountInvalid)
	}
	if v[ui.FieldCurrency] == "" {
		t.fail(ui.FieldCurrency, i18n.ArDocCurrencyNeeded)
	}
	body.Amount = gen.Money{Amount: amount, Currency: v[ui.FieldCurrency]}
	setString(&body.TaxCode, v[ui.FieldCollTaxCode])
	setString(&body.TaxJurisdiction, v[ui.FieldCollJurisdiction])
	due, why := dateParam(v[ui.FieldCollDueDate])
	switch {
	case v[ui.FieldCollDueDate] == "":
		t.fail(ui.FieldCollDueDate, i18n.CollRecDateNeeded)
	case why != "":
		t.fail(ui.FieldCollDueDate, why)
	}
	body.DueDate = due.Value
	return body
}

// requestRefundSend refunds the credit memo of the company's credit memo
// request with the number typed, at the request's version as the API
// lists it: a number that names none is said at its field.
func (s *Server) requestRefundSend(r *http.Request, m me, t *collTyped, key string, company uuid.UUID, body gen.CustomerCreditMemoRefund) (any,
	error, bool) {
	number := t.values[ui.FieldCollRequest]
	if number == "" {
		t.fail(ui.FieldCollRequest, i18n.ArDocRequestNeeded)
	}
	if t.errs != nil {
		return nil, nil, false
	}
	ctx := r.Context()
	res, err := s.API.ListCreditMemoRequests(ctx, gen.ListCreditMemoRequestsParams{LegalEntityID: gen.NewOptUUID(company),
		DocumentNumber: gen.NewOptString(number), PageSize: gen.NewOptInt32(1)})
	page, ok := res.(*gen.CreditMemoRequestPage)
	if !ok {
		return res, err, true
	}
	if len(page.Items) == 0 {
		t.fail(ui.FieldCollRequest, i18n.ArDocRequestUnknown)
		return nil, nil, false
	}
	req := page.Items[0]
	refunded, err := s.API.RefundCreditMemoRequest(ctx, &body, gen.RefundCreditMemoRequestParams{ID: req.ID, IfMatch: etag.Format(req.Version),
		IdempotencyKey: key})
	return refunded, err, true
}
