package sales_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestListsReadOnlyTheirPageInASharedTable: a page of a company's sales
// orders, and of its billing documents, reads the rows on it in a table
// another tenant's 49,000 share with the company's 1,000, where the
// planner multiplies the tenant's and the company's frequencies as if
// they were independent and estimates the company's rows at about 20,
// below a page (ADR-0045 As built, keyset). Each sort, in either
// direction, walks its page index (sales_order_by_date,
// billing_document_by_date, the document number's unique keys).
func TestListsReadOnlyTheirPageInASharedTable(t *testing.T) {
	e, o := setup(t), setup(t)
	_, mine, _ := e.billedOrder(t, []string{e.item(line{})}, "1 1 EA")
	_, other, _ := o.billedOrder(t, []string{o.item(line{})}, "1 1 EA")
	seed := map[string]string{"document_number": `'SEED' || lpad(g::text, 6, '0')`}
	for _, c := range []struct {
		table pgx.Identifier
		mine  string
		other string
	}{
		{pgx.Identifier{"sales", "sales_order"}, e.ordered(t), o.ordered(t)},
		{pgx.Identifier{"sales", "billing_document"}, mine, other},
	} {
		pgtest.CopyRows(t, c.table, c.other, 48999, seed)
		pgtest.CopyRows(t, c.table, c.mine, 999, seed)
	}
	h := endpoints(t, time.Now())
	const size = 50
	lists := map[string]func(ctx context.Context, order string) (int, error){
		"sales_order": func(ctx context.Context, order string) (int, error) {
			res, err := h.ListSalesOrders(ctx, gen.ListSalesOrdersParams{LegalEntityID: gen.NewOptUUID(e.DE), PageSize: gen.NewOptInt32(size),
				OrderBy: gen.NewOptString(order)})
			if err != nil {
				return 0, err
			}
			return len(res.(*gen.SalesOrderPage).Items), nil
		},
		"billing_document": func(ctx context.Context, order string) (int, error) {
			res, err := h.ListBillingDocuments(ctx, gen.ListBillingDocumentsParams{LegalEntityID: gen.NewOptUUID(e.DE), PageSize: gen.NewOptInt32(size),
				OrderBy: gen.NewOptString(order)})
			if err != nil {
				return 0, err
			}
			return len(res.(*gen.BillingDocumentPage).Items), nil
		},
	}
	for _, c := range []struct{ table, order string }{
		{"sales_order", "order_date"}, {"sales_order", "order_date desc"}, {"sales_order", "document_number"}, {"sales_order", "document_number desc"},
		{"billing_document", "billing_date"}, {"billing_document", "billing_date desc"}, {"billing_document", "document_number"},
		{"billing_document", "document_number desc"},
	} {
		t.Run(c.table+" "+c.order, func(t *testing.T) {
			if err := e.inRequest(t, func(ctx context.Context) error {
				tx, _ := reqctx.TxFrom(ctx) // InRequest always puts its transaction in the context
				return pgtest.ReadsAPage(t, ctx, tx, "sales", strings.ReplaceAll(c.table, "_", `\_`), size, func() (int, error) { return lists[c.table](ctx, c.order) })
			}); err != nil {
				t.Fatalf("list: %v", err)
			}
		})
	}
}
