package payables_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestListReadsOnlyItsPageInASharedTable: a page of a company's supplier
// invoices reads the invoices on it in a table another tenant's 49,000
// invoices share with the company's 1,000, one a day, where the planner
// multiplies the tenant's and the company's frequencies as if they were
// independent and estimates the company's invoices at about 20, below a
// page (ADR-0045 As built, keyset). By document number it walks the
// document number's unique key, by invoice date the page index
// supplier_invoice_page_date (000674), in either direction; without that
// index the page by invoice date read and sorted the company's 1,000. The
// company's page is planned for its first rows (companyPageServed), which
// this test could not make necessary: planned for every row it expects,
// the page walked too, at every mix of 200 to 5,000 company invoices
// beside 26,000 to 49,800 of another tenant's tried, so it guards the
// walk rather than proving the first-rows plan.
func TestListReadsOnlyItsPageInASharedTable(t *testing.T) {
	e, o := setup(t), setup(t)
	mine, _ := e.Must(201, "POST", "/v1/supplier-invoices", e.invoice(e.Supplier, "INV-1", "1.00", "0.00", accountItem(e.expense, "1.00")), "")
	other, _ := o.Must(201, "POST", "/v1/supplier-invoices", o.invoice(o.Supplier, "INV-1", "1.00", "0.00", accountItem(o.expense, "1.00")), "")
	table := pgx.Identifier{"payables", "supplier_invoice"}
	seed := map[string]string{"document_number": `'SEED' || lpad(g::text, 6, '0')`, "supplier_reference": `'SEED-' || g`,
		"invoice_date": `r.invoice_date - g`}
	pgtest.CopyRows(t, table, other["id"], 48999, seed)
	pgtest.CopyRows(t, table, mine["id"], 999, seed)
	h := endpoints(nil)
	const size = 50
	for _, order := range []string{"document_number", "document_number desc", "invoice_date", "invoice_date desc"} {
		t.Run(order, func(t *testing.T) {
			if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
				tx, _ := reqctx.TxFrom(ctx) // InRequest always puts its transaction in the context
				return pgtest.ReadsAPage(t, ctx, tx, "payables", `supplier\_invoice`, size, func() (int, error) {
					res, err := h.ListSupplierInvoices(ctx, gen.ListSupplierInvoicesParams{LegalEntityID: gen.NewOptUUID(e.DE),
						PageSize: gen.NewOptInt32(size), OrderBy: gen.NewOptString(order)})
					if err != nil {
						return 0, err
					}
					return len(res.(*gen.SupplierInvoicePage).Items), nil
				})
			}); err != nil {
				t.Fatalf("list: %v", err)
			}
		})
	}
}
