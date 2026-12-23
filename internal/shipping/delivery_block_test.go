package shipping_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// blockForDelivery sets a delivery block on the order as a change would
// (V259), the order's own rules set aside: what a delivery refuses is the
// block, however it came.
func blockForDelivery(t *testing.T, order string) {
	t.Helper()
	pgtest.Exec(t, `DO $$ BEGIN SET LOCAL session_replication_role = replica;
		UPDATE sales.sales_order SET delivery_block_code = 'PREPAY', delivery_block = 'Awaiting prepayment' WHERE id = '`+order+`'; END $$`)
}

// TestDeliveryBlocked: an order blocked for delivery takes no outbound
// delivery, and a delivery made before the block is not goods-issued
// while it stands; nothing is held or issued (V259).
func TestDeliveryBlocked(t *testing.T) {
	e := setup(t)
	blocked := e.order(t, false, e.ofMaterial(e.bracket, "1 BOX"))
	blockForDelivery(t, blocked)
	m := e.Problem(409, "sales.order_delivery_blocked", "POST", deliveries, e.create(blocked), "")
	if d, _ := m["detail"].(string); d == "" {
		t.Errorf("the refusal's detail: got %v, want the block named", m["detail"])
	}
	order := e.order(t, false, e.ofMaterial(e.bracket, "5 BOX"))
	d, tag := e.Must(201, "POST", deliveries, e.create(order, "1 1 BOX"), "")
	id := d["id"].(string)
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 1 BOX"), tag)
	blockForDelivery(t, order)
	e.Problem(409, "sales.order_delivery_blocked", "POST", deliveries+"/"+id+":postGoodsIssue", "", tag)
	got, _ := e.Must(200, "GET", deliveries+"/"+id, "", "")
	if got["status"] != "created" {
		t.Errorf("the delivery after the refusal: got %v, want created, nothing issued", got["status"])
	}
}
