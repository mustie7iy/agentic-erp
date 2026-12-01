package shipping_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestRejectedRestGivesItsPromiseBack (T78f; ADR-0067 As built T78f,
// with S2j's availability): an order of 8 of the plant's 10 boxes of the
// bracket ships 3; while a second outbound delivery holds 2 more, its
// item's rest is not rejected; once that delivery's goods issue is
// posted it is: the item's confirmed quantity is cut to the 5 delivered,
// as a lower quantity cuts it, so a new order is confirmed the plant's 5
// boxes left rather than the 2 the first order's promise left; the first
// order is complete and takes no delivery. The second delivery's goods
// issue reversed afterwards, the item is still not removed: its rest is
// rejected, so it changes no more (review:batch108 round 1).
func TestRejectedRestGivesItsPromiseBack(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Sales.RejectionReasons = []config.RejectionReason{{Code: "LATE", Description: "Delivery too late"}}
	})
	a, _ := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "8 BOX"))
	ship := func(quantity string) (string, string) {
		t.Helper()
		d, tag := e.Must(201, "POST", deliveries, e.create(a, "1 "+quantity+" BOX"), "")
		_, tag = e.Must(200, "POST", deliveries+"/"+d["id"].(string)+":pick", pick("1 "+quantity+" BOX"), tag)
		return d["id"].(string), tag
	}
	first, firstTag := ship("3")
	e.issued(t, first, firstTag)
	held, heldTag := ship("2")
	reject := `{"rejected_items": [{"item_no": 1, "reason_code": "LATE"}]}`
	_, order := e.confirmedNow(t, a)
	refused := e.Problem(422, "sales.order_item_not_rejectable", "POST", "/v1/sales-orders/"+a+":change", reject, order)
	if d := fmt.Sprint(refused["detail"]); field(refused) != "rejected_items[0].item_no" || !strings.Contains(d, "2 BOX in outbound deliveries") {
		t.Errorf("held by a delivery: got %v %q, want rejected_items[0].item_no naming the 2 BOX in delivery", field(refused), d)
	}
	_, heldTag = e.issued(t, held, heldTag)
	_, order = e.confirmedNow(t, a)
	got, _ := e.Must(200, "POST", "/v1/sales-orders/"+a+":change", reject, order)
	if c := confirmedOf(t, got); c != "5 BOX" || got["complete"] != true {
		t.Errorf("the rejected rest: got %s confirmed, complete %v; want 5 BOX, the delivered part, and complete", c, got["complete"])
	}
	_, second := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "8 BOX"))
	if c := confirmedOf(t, second); c != "5 BOX" {
		t.Errorf("a new order: got %s, want 5 BOX, the 100 EA left with nothing promised", c)
	}
	e.Problem(422, "sales.nothing_to_deliver", "POST", deliveries, e.create(a), "")
	if a := e.audits(t, a, "sales.sales_order.change"); len(a) != 2 || a[1]["availability"] == nil {
		t.Errorf("the change's audits: got %v, want the refusal's and the rejection's with its item's check", a)
	}
	e.Must(200, "POST", deliveries+"/"+held+":reverseGoodsIssue", "", heldTag)
	_, order = e.confirmedNow(t, a)
	refused = e.Problem(422, "sales.order_item_rejected", "POST", "/v1/sales-orders/"+a+":change", `{"removed_items": [1]}`, order)
	if f := field(refused); f != "removed_items[0]" {
		t.Errorf("a rejected item removed: field got %v, want removed_items[0]", f)
	}
}
