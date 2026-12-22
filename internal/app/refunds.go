package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/payments"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// customerRefunds gives the payments context the receivables context's
// customer refunds (V011, ADR-0038 As built V011). The adapter lives here,
// in the composition root, so neither context imports the other.
type customerRefunds struct{ refunds receivables.Refunds }

// newCustomerRefunds is the adapter over the refunds read as the
// receivables context names its companies and customers.
func newCustomerRefunds() customerRefunds {
	return customerRefunds{refunds: receivables.Refunds{LegalEntities: tenancy.Directory{}, Partners: partner.Payees{}}}
}

func (c customerRefunds) Due(ctx context.Context, legalEntity uuid.UUID, currency string, by time.Time) ([]payments.Refund, error) {
	due, err := c.refunds.Due(ctx, legalEntity, currency, by)
	out := make([]payments.Refund, len(due))
	for i, r := range due {
		out[i] = refund(r)
	}
	return out, err
}

func (c customerRefunds) Refund(ctx context.Context, id uuid.UUID) (payments.Refund, error) {
	r, err := c.refunds.Refund(ctx, id)
	return refund(r), err
}

func (c customerRefunds) Numbers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return c.refunds.Numbers(ctx, ids)
}

func (c customerRefunds) Paid(ctx context.Context, id uuid.UUID, paid payments.RefundPaid) error {
	return c.refunds.Paid(ctx, id, receivables.RefundPayment(paid))
}

func refund(r receivables.Refund) payments.Refund {
	out := payments.Refund{ID: r.ID, CustomerID: r.CustomerID, DocumentNumber: r.DocumentNumber, Currency: r.Currency, Amount: r.Amount,
		Method: r.PaymentMethod, RequestedOn: r.RequestedOn, Items: make([]payments.RefundItem, len(r.Items))}
	for i, it := range r.Items {
		out.Items[i] = payments.RefundItem{ItemRef: it.Ref(), Amount: it.Amount, PostingDate: it.PostingDate}
	}
	return out
}
