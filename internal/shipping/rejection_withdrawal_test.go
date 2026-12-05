package shipping_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestWithdrawnRejectionChecksTheRestOnly (T78g; ADR-0067 As built T78g,
// with S2j5's kept promise): an order of 8 of the plant's 10 boxes of the
// bracket ships 5 and has its rest rejected, its confirmation cut to the
// 5 delivered; a second order is confirmed the 5 boxes left. The first
// order's rejection withdrawn, its item has its 8 boxes again and is
// checked as a raise is: it keeps the 5 it had confirmed, and only the 3
// it takes back are checked, which the plant no longer has beyond the
// second order's promise, so they stay unconfirmed and the second
// order's 5 stay its own; the order is no longer complete.
func TestWithdrawnRejectionChecksTheRestOnly(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Sales.RejectionReasons = []config.RejectionReason{{Code: "LATE", Description: "Delivery too late"}}
	})
	a, _ := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "8 BOX"))
	d, tag := e.Must(201, "POST", deliveries, e.create(a, "1 5 BOX"), "")
	_, tag = e.Must(200, "POST", deliveries+"/"+d["id"].(string)+":pick", pick("1 5 BOX"), tag)
	e.issued(t, d["id"].(string), tag)
	_, order := e.confirmedNow(t, a)
	e.Must(200, "POST", "/v1/sales-orders/"+a+":change", `{"rejected_items": [{"item_no": 1, "reason_code": "LATE"}]}`, order)
	b, second := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "8 BOX"))
	if c := confirmedOf(t, second); c != "5 BOX" {
		t.Fatalf("the second order: got %s, want 5 BOX, the plant's boxes left", c)
	}
	_, order = e.confirmedNow(t, a)
	got, _ := e.Must(200, "POST", "/v1/sales-orders/"+a+":withdrawItemRejection", `{"item_no": 1, "reason": "The customer waits after all"}`, order)
	if c := confirmedOf(t, got); c != "5 BOX" || got["complete"] != false {
		t.Errorf("the withdrawal: got %s confirmed, complete %v; want 5 BOX, the promise kept and the rest short, and not complete", c, got["complete"])
	}
	if c, _ := e.confirmedNow(t, b); c != "5 BOX" {
		t.Errorf("the second order after the withdrawal: got %s, want its 5 BOX kept", c)
	}
	if a := e.audits(t, a, "sales.sales_order.withdraw_item_rejection"); len(a) != 1 || a[0]["availability"] == nil {
		t.Errorf("the withdrawal's audits: got %v, want one with its item's check", a)
	}
}
