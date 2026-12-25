package collections_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// TestResolveKeepsTheSoldToParty (ADR-0067 As built V251 billing): a
// dispute over an invoice billed to Northwind as payer and sold to
// Southwind is resolved by a credit memo to Northwind that keeps Southwind
// as the party sold to, as the invoice it credits does.
func TestResolveKeepsTheSoldToParty(t *testing.T) {
	e := setupResolving(t)
	h := endpoints(t)
	day, err := time.Parse(time.DateOnly, "2026-03-10")
	if err != nil {
		t.Fatal(err)
	}
	var invoice receivables.Invoice
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		v, err := h.Invoices.CreateInvoice(ctx, receivables.Input{LegalEntityID: e.DE, CustomerID: e.north, SoldToID: &e.south, InvoiceDate: day,
			PostingDate: &day, Currency: "EUR", Source: &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "BD100254"},
			Items: []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: "100.00", Currency: "EUR"}}}})
		if err != nil {
			return err
		}
		invoice, err = h.Invoices.PostInvoice(ctx, v.ID, func(int32) error { return nil }, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	id, tag := e.caseOn(t, invoice.EntryID.String()+" 40.00")
	got, _ := e.Must(200, "POST", "/v1/dispute-cases/"+id+":resolve", `{"resolution": "credit_memo", "reason": "Late delivery", "posting_date": "2026-06-30",
		"items": [{"item_no": 1, "accepted_amount": {"amount": "40.00", "currency": "EUR"}}]}`, tag)
	memo := objects(t, got, "items")[0]["credit_memo_id"]
	var customer, soldTo uuid.UUID
	pgtest.Scan(t, `SELECT customer_id, sold_to_id FROM receivables.customer_invoice WHERE id = $1`, []any{memo}, &customer, &soldTo)
	if customer != e.north || soldTo != e.south {
		t.Errorf("the memo's customer and sold-to party: got %s and %s, want Northwind %s and Southwind %s", customer, soldTo, e.north, e.south)
	}
}
