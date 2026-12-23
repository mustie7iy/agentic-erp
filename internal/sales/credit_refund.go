package sales

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// Refunds is receivables' published API as a posted credit memo request's
// credit is paid out to the customer instead of cleared (V306; ADR-0067
// As built V306): the V015 refund of the request's credit memo, and the
// refund as the API answers it.
type Refunds interface {
	RefundCreditMemo(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, method, reference *string) (receivables.Refund, error)
	RefundAnswer(ctx context.Context, r receivables.Refund) (gen.CustomerRefund, gen.OptString, error)
}

// RefundCreditMemoRequest implements POST
// /v1/credit-memo-requests/{id}:refund (V306): the credit memo a posted
// request posted is paid out to the customer, at the request's version,
// by the refund receivables requests of it (V015); the request itself is
// not changed. One not posted is refused (409 sales.invalid_status), a
// debit memo request (V302) too, which has no credit (409
// sales.not_a_credit).
func (e *Endpoints) RefundCreditMemoRequest(ctx context.Context, req *gen.CustomerCreditMemoRefund,
	params gen.RefundCreditMemoRequestParams) (gen.RefundCreditMemoRequestRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := creditRequest(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	if err := etag.IfMatch(params.IfMatch)(r.Version); err != nil {
		return nil, err
	}
	if r.Kind == DebitRequest {
		return nil, problem.Conflict("sales.not_a_credit", "Credit memo request "+r.DocumentNumber+
			" is a debit memo request: it charges the customer, and has no credit to pay out.")
	}
	if r.Status != Posted || r.InvoiceID == nil {
		return nil, problem.Conflict("sales.invalid_status", "Credit memo request "+r.DocumentNumber+" is "+r.Status+
			"; only a posted one has a credit memo to pay out.")
	}
	// No version of the memo is checked: the caller named the request, and the ledger's hold on the memo's
	// credit items, not a version, refuses a second payout (409 ledger.item_reserved).
	refund, err := e.Refunds.RefundCreditMemo(ctx, *r.InvoiceID, func(int32) error { return nil }, apitypes.Ptr[string](req.PaymentMethod),
		apitypes.Ptr[string](req.Reference))
	if err != nil {
		return nil, fmt.Errorf("sales: pay out credit memo request %s: %w", r.DocumentNumber, err)
	}
	out, tag, err := e.Refunds.RefundAnswer(ctx, refund)
	if err != nil {
		return nil, fmt.Errorf("sales: refund %s of credit memo request %s: %w", refund.DocumentNumber, r.DocumentNumber, err)
	}
	return &gen.CustomerRefundHeaders{ETag: tag, Location: gen.NewOptString("/v1/customer-refunds/" + refund.ID.String()), Response: out}, nil
}
