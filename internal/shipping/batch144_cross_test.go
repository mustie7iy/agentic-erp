package shipping_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestPlannedReceiptsCompletedByHand (batch 144's cross check, V445 ×
// V381): where the company counts planned receipts, a purchase order item
// set delivery completed by hand is no planned receipt, whatever it still
// has open: procurement's open items leave it out (openSQL) for the
// availability check as for the planning run. An order of 60 EA due on
// 10 January 2099 counts 60 for an order asked for in March; once a buyer
// sets its item delivery completed by hand, the next order counts none.
func TestPlannedReceiptsCompletedByHand(t *testing.T) {
	e := countingReceipts(t)
	po := e.onOrder(t, "4500000001", "released", e.bracket, "60", "EA", "2099-01-10")
	id := e.askedFor(t, "2099-03-01", e.ofMaterial(e.bracket, "1 EA"))
	e.confirmedOn(t, id)
	if got, want := e.receiptsOf(t, id), "map[due_by:2099-03-01 quantity:60 unit:EA]"; got != want {
		t.Errorf("counted before the setting: got %s, want %s", got, want)
	}
	pgtest.Unguarded(t, `INSERT INTO procurement.purchase_order_item_completion (tenant_id, purchase_order_id, item_no, setting_no, completed, created_by)
		VALUES ($1, $2, 1, 1, true, $3)`, e.Tenant.ID, po, e.Tenant.Human.ID)
	id = e.askedFor(t, "2099-03-01", e.ofMaterial(e.bracket, "1 EA"))
	e.confirmedOn(t, id)
	if got, want := e.receiptsOf(t, id), "map[due_by:2099-03-01 quantity:0 unit:EA]"; got != want {
		t.Errorf("counted after the item was set delivery completed by hand: got %s, want %s", got, want)
	}
}
