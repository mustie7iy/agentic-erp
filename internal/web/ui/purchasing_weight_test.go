package ui

import (
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// purchasingBudget is the most HTML a Purchasing page may weigh at a
// full page of rows: ADR-0052 §10 allows 100 KB, and the screens keep
// well under it so that a long name or a wider navigation does not
// reach it.
const purchasingBudget = 80_000

// grown is rows repeated up to n: a full page of a list, or a document
// with as many lines, from the rows its fixture has.
func grown[T any](rows []T, n int) []T {
	out := make([]T, 0, n)
	for i := range n {
		out = append(out, rows[i%len(rows)])
	}
	return out
}

// TestPurchasingPagesWeigh: every list of the Purchasing screens at the
// 25 rows its handler asks the API for, and every document with 25
// lines (an order's page and its match with the ten receipts and the
// ten changes their handlers ask for at a time), in the shell of a person who holds every permission (the
// longest navigation), stays under purchasingBudget bytes of HTML as
// served (icons by reference to the sprite, as the Sales pages' test
// measures them; inline, Controlling's rows took the navigation over the
// budget in the batch 121 scaffold).
func TestPurchasingPagesWeigh(t *testing.T) {
	const rows = 25
	s := signedIn()
	s.Nav = NavFor(func(string) bool { return true })
	orders, requisitions, rfqs, contracts, receipts, changes := poList(true), requisitionList(), rfqList(), contractList(), grList(true), poChangeList()
	orders.Rows, requisitions.Rows, rfqs.Rows = grown(orders.Rows, rows), grown(requisitions.Rows, rows), grown(rfqs.Rows, rows)
	contracts.Rows, receipts.Rows, changes.Rows = grown(contracts.Rows, rows), grown(receipts.Rows, rows), grown(changes.Rows, rows)
	order, match, requisition, rfq := poPage(true), poMatchPage(true), requisitionDoc(true), rfqPage(true)
	order.Items, order.Receipts, order.Changes = grown(order.Items, rows), grown(order.Receipts, 10), grown(order.Changes, 10)
	match.Items, match.Receipts = grown(match.Items, rows), grown(match.Receipts, 10)
	requisition.Items, rfq.Items, rfq.Quotations = grown(requisition.Items, rows), grown(rfq.Items, rows), grown(rfq.Quotations, rows)
	contract, receipt, change, comparison := contractPageOf(true), grPage(true), poChangePage(true), rfqComparisonOf(true)
	contract.Items, contract.Schedule = grown(contract.Items, rows), grown(contract.Schedule, rows)
	receipt.Items, change.Items, comparison.Items = grown(receipt.Items, rows), grown(change.Items, rows), grown(comparison.Items, rows)
	for name, page := range map[string]templ.Component{
		"purchase orders":        PurchaseOrders(s, orders),
		"requisitions":           Requisitions(s, requisitions),
		"requests":               Rfqs(s, rfqs),
		"contracts":              Contracts(s, contracts),
		"goods receipts":         GoodsReceipts(s, receipts),
		"an order's changes":     POChanges(s, changes),
		"a purchase order":       PODocument(s, order),
		"an order's match":       POMatch(s, match),
		"a requisition":          Requisition(s, requisition),
		"a request":              Rfq(s, rfq),
		"a request's comparison": RfqCompare(s, comparison),
		"a contract":             Contract(s, contract),
		"a goods receipt":        GoodsReceipt(s, receipt),
		"an order's change":      POChange(s, change),
		"spend":                  Spend(s, spendFigures(true)),
		"delivery performance":   Delivery(s, delivery(true)),
	} {
		t.Run(name, func(t *testing.T) {
			got := len(markupOf(t, ds.WithIconSprite(locale(t), "/static/img/icons.0123456789ab.svg"), page))
			t.Logf("%s: %d bytes", name, got)
			if got > purchasingBudget {
				t.Errorf("%s at %d rows: got %d bytes of HTML, want at most %d", name, rows, got, purchasingBudget)
			}
		})
	}
}
