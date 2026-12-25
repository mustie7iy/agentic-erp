package receivables_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestListReadsOnlyItsPageInASharedTable: a page of a company's customer
// invoices reads the invoices on it in a table another tenant's 49,000
// invoices share with the company's 1,000, where the planner multiplies
// the tenant's and the company's frequencies as if they were independent
// and estimates the company's invoices at about 20, below a page
// (ADR-0045 As built, keyset). Each sort, in either direction, walks its
// page index (customer_invoice_by_date, customer_invoice_number_once).
func TestListReadsOnlyItsPageInASharedTable(t *testing.T) {
	e, o := setup(t), setup(t)
	mine, _ := e.Must(201, "POST", "/v1/customer-invoices", e.invoice(e.customer, "2026-03-10", e.item("10.00", "A1")), "")
	other, _ := o.Must(201, "POST", "/v1/customer-invoices", o.invoice(o.customer, "2026-03-10", o.item("10.00", "A1")), "")
	table, seed := pgx.Identifier{"receivables", "customer_invoice"}, map[string]string{"document_number": `'SEED' || lpad(g::text, 6, '0')`}
	pgtest.CopyRows(t, table, other["id"], 48999, seed)
	pgtest.CopyRows(t, table, mine["id"], 999, seed)
	h := endpoints(t)
	const size = 50
	for _, order := range []string{"invoice_date", "invoice_date desc", "document_number", "document_number desc"} {
		t.Run(order, func(t *testing.T) {
			if err := e.inRequest(t, func(ctx context.Context) error {
				tx, _ := reqctx.TxFrom(ctx) // InRequest always puts its transaction in the context
				return pgtest.ReadsAPage(t, ctx, tx, "receivables", `customer\_invoice`, size, func() (int, error) {
					res, err := h.ListCustomerInvoices(ctx, gen.ListCustomerInvoicesParams{LegalEntityID: gen.NewOptUUID(e.DE),
						PageSize: gen.NewOptInt32(size), OrderBy: gen.NewOptString(order)})
					if err != nil {
						return 0, err
					}
					return len(res.(*gen.CustomerInvoicePage).Items), nil
				})
			}); err != nil {
				t.Fatalf("list: %v", err)
			}
		})
	}
}
