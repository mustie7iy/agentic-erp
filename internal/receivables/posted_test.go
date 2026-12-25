package receivables_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// TestIssuedInvoicesOutsideARequest: the listing reads in the request's
// transaction alone (its rows are read through the einvoicing worklist's
// tests, ADR-0061 As built E3).
func TestIssuedInvoicesOutsideARequest(t *testing.T) {
	if _, err := receivables.IssuedInvoices(context.Background(), uuid.New(), time.Now(), time.Now()); err == nil {
		t.Error("got nil error, want an error")
	}
}

// TestIssuedInvoicesAdditionalTaxInvoice (V307b; ADR-0061 As built
// V307b): the worklist's listing holds a debit memo naming the document
// it corrects and bearing tax, which e-invoicing renders as a tax
// invoice, and leaves out a debit memo naming none and one bearing no
// tax, which it does not render.
func TestIssuedInvoicesAdditionalTaxInvoice(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	day := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
	post := func(ctx context.Context, kind string, ref *uuid.UUID, code *string, tax *money.Minor) (receivables.Invoice, error) {
		in := receivables.Input{LegalEntityID: e.DE, CustomerID: e.customer, Kind: kind, ReferenceInvoiceID: ref, InvoiceDate: day, Currency: "EUR",
			Items:  []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: "10.00", Currency: "EUR"}, TaxCode: code, Tax: tax}},
			Source: &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "CR100001"}}
		v, err := h.CreateInvoice(ctx, in)
		if err != nil {
			return v, err
		}
		return h.PostInvoice(ctx, v.ID, func(int32) error { return nil }, &day)
	}
	code := "A1"
	if err := e.inRequest(t, func(ctx context.Context) error {
		credit, err := post(ctx, receivables.KindCreditMemo, nil, &code, nil)
		if err != nil {
			return err
		}
		taxed, err := post(ctx, receivables.KindDebitMemo, &credit.ID, &code, &credit.Tax)
		if err != nil {
			return err
		}
		untaxed, err := post(ctx, receivables.KindDebitMemo, &credit.ID, nil, nil)
		if err != nil {
			return err
		}
		unlinked, err := post(ctx, receivables.KindDebitMemo, nil, nil, nil)
		if err != nil {
			return err
		}
		issued, err := receivables.IssuedInvoices(ctx, e.DE, day, day)
		if err != nil {
			return err
		}
		listed := map[uuid.UUID]bool{}
		for _, d := range issued {
			listed[d.ID] = true
		}
		for _, c := range []struct {
			name string
			v    receivables.Invoice
			want bool
		}{{"the credit memo", credit, true}, {"the additional tax invoice", taxed, true}, {"a debit bearing no tax", untaxed, false},
			{"a debit naming nothing", unlinked, false}} {
			if listed[c.v.ID] != c.want {
				t.Errorf("%s (tax %d) listed: got %v, want %v", c.name, c.v.Tax, listed[c.v.ID], c.want)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
