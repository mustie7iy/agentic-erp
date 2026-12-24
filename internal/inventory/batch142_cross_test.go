package inventory_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestBatch142NamedReturnErased (batch 142's cross check, erase_tenant
// over V376): a tenant holding a return to the supplier that names its
// goods receipt (receipt_movement_id, receipt_item_no) is erased, its
// receipt and the return together, nothing of either left.
func TestBatch142NamedReturnErased(t *testing.T) {
	e := setupOrders(t)
	po := e.stockOrder(t, "PO-1", "EUR")
	gr := e.receive(t, po, 1, "10", 2, "5")
	e.Must(201, "POST", "/v1/goods-receipts", e.namedReturn(t, po, returning{1, "4", gr, 1}), "")
	var erased map[string]int64
	pgtest.Scan(t, `SELECT platform.erase_tenant($1)`, []any{e.Tenant.ID}, &erased)
	if got := erased["procurement.goods_movement_item"]; got < 3 {
		t.Errorf("goods movement items erased: got %d, want the receipt's two and the return's (counts %v)", got, erased)
	}
	var left int
	pgtest.Scan(t, `SELECT count(*) FROM procurement.goods_movement_item WHERE tenant_id = $1`, []any{e.Tenant.ID}, &left)
	if left != 0 {
		t.Errorf("goods movement items left: got %d, want 0", left)
	}
}
