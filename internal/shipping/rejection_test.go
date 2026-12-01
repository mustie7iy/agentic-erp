package shipping_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestRejectedRestGivesItsPromiseBack (T78f; ADR-0067 As built T78f,
// with S2j's availability): an order of 8 of the plant's 10 boxes of the
// bracket ships 3; its item's rest cannot be rejected while an outbound
// delivery holds part of it, and once the goods issue is posted it can:
// the item's confirmed quantity is cut to the 3 delivered, as a lower
// quantity cuts it, so a second order is confirmed the plant's 7 boxes
// left rather than the 2 the first order's promise left; the first order
// is complete and takes no delivery.
func TestRejectedRestGivesItsPromiseBack(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Sales.RejectionReasons = []config.RejectionReason{{Code: "LATE", Description: "Delivery too late"}}
	})
	a, _ := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "8 BOX"))
	d, tag := e.Must(201, "POST", deliveries, e.create(a, "1 3 BOX"), "")
	reject := `{"rejected_items": [{"item_no": 1, "reason_code": "LATE"}]}`
	_, order := e.confirmedNow(t, a)
	refused := e.Problem(422, "sales.order_item_not_rejectable", "POST", "/v1/sales-orders/"+a+":change", reject, order)
	if f := field(refused); f != "rejected_items[0].item_no" {
		t.Errorf("held by a delivery: field got %v, want rejected_items[0].item_no", f)
	}
	_, tag = e.Must(200, "POST", deliveries+"/"+d["id"].(string)+":pick", pick("1 3 BOX"), tag)
	e.issued(t, d["id"].(string), tag)
	_, order = e.confirmedNow(t, a)
	got, _ := e.Must(200, "POST", "/v1/sales-orders/"+a+":change", reject, order)
	if c := confirmedOf(t, got); c != "3 BOX" || got["complete"] != true {
		t.Errorf("the rejected rest: got %s confirmed, complete %v; want 3 BOX, the delivered part, and complete", c, got["complete"])
	}
	_, second := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "8 BOX"))
	if c := confirmedOf(t, second); c != "7 BOX" {
		t.Errorf("a second order: got %s, want 7 BOX, the 140 EA left with nothing promised", c)
	}
	e.Problem(422, "sales.nothing_to_deliver", "POST", deliveries, e.create(a), "")
	if a := e.audits(t, a, "sales.sales_order.change"); len(a) != 2 || a[1]["availability"] == nil {
		t.Errorf("the change's audits: got %v, want the refusal's and the rejection's with its item's check", a)
	}
}
