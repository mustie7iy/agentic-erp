package shipping_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// deliveredWhole gives an order the rule complete_item (V260), as its
// customer's sales data would have when it was created (the sales tests
// take that path), the order's own rules, which keep its rule fixed, set
// aside: an order with something of an item held under the rule cannot
// come about otherwise.
func deliveredWhole(t *testing.T, order string) {
	t.Helper()
	pgtest.Exec(t, `DO $$ BEGIN SET LOCAL session_replication_role = replica;
		UPDATE sales.sales_order SET partial_delivery = 'complete_item' WHERE id = '`+order+`'; END $$`)
}

// TestPartialDeliveryRules: orders delivered complete_item take no outbound delivery of part of an item; one of all
// of it is created, and its goods issue issues all of it at once: a
// partial goods issue and a goods issue of less than was picked are
// refused, and nothing is issued. A delivery of what is open takes the
// items open in full and leaves an item open in part, and is refused when
// only such an item is open (V260).
func TestPartialDeliveryRules(t *testing.T) {
	e := setup(t)
	earlier := e.order(t, false, e.ofMaterial(e.bracket, "4 BOX"), e.ofMaterial(e.bracket, "2 BOX"))
	e.Must(201, "POST", deliveries, e.create(earlier, "1 1 BOX"), "")
	deliveredWhole(t, earlier)
	d, _ := e.Must(201, "POST", deliveries, e.create(earlier), "")
	if got := rows(t, d, "items"); len(got) != 1 || fmt.Sprint(got[0]["order_item_no"]) != "2" {
		t.Errorf("a delivery of what is open: got items %v, want item 2 alone, item 1 open in part", got)
	}
	e.Problem(422, "sales.nothing_to_deliver", "POST", deliveries, e.create(earlier), "")
	order := e.order(t, false, e.ofMaterial(e.bracket, "5 BOX"))
	deliveredWhole(t, order)
	m := e.Problem(422, "sales.partial_delivery_not_allowed", "POST", deliveries, e.create(order, "1 2 BOX"), "")
	if f := field(m); f != "items[0].quantity.value" {
		t.Errorf("the refusal of part of an item: got field %v, want items[0].quantity.value", f)
	}
	id, tag := e.picked(t, order, "1 5 BOX")
	e.Problem(409, "sales.partial_delivery_not_allowed", "POST", deliveries+"/"+id+":postPartialGoodsIssue", issueBody(t, part("1 2 BOX", "")), tag)
	short := e.order(t, false, e.ofMaterial(e.bracket, "4 BOX"))
	deliveredWhole(t, short)
	other, otherTag := e.picked(t, short, "1 3 BOX")
	e.Problem(409, "sales.partial_delivery_not_allowed", "POST", deliveries+"/"+other+":postGoodsIssue", "", otherTag)
	for _, d := range []string{id, other} {
		got, _ := e.Must(200, "GET", deliveries+"/"+d, "", "")
		if got["status"] != "created" {
			t.Errorf("delivery %s after the refusal: got %v, want created, nothing issued", d, got["status"])
		}
	}
	e.issued(t, id, tag)
	if got := e.orderItem(t, order); got != "5 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's item after its goods issue: got %s, want all 5 delivered at once", got)
	}
}
