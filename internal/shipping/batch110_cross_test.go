package shipping_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestWithdrawalWithAnOpenDelivery (batch 110S: T78g × S2b3): an order
// of 8 boxes of the bracket ships 5 and has its rest rejected, keeping
// the 5; the goods issue reversed, the 5 are open again and a new
// outbound delivery holds them. The rejection is withdrawn while that
// delivery is open: a withdrawal raises the item's quantity, as a raise
// does with a delivery open, whereas a rejection lowers it below what a
// delivery holds and so waits for it (rejectable); the item has its 8
// boxes again with the 5 still in delivery, and a delivery takes the 3
// beyond them.
func TestWithdrawalWithAnOpenDelivery(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Sales.RejectionReasons = []config.RejectionReason{{Code: "LATE", Description: "Delivery too late"}}
	})
	a, _ := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "8 BOX"))
	d, tag := e.shipped(t, a, "1 5 BOX")
	_, order := e.confirmedNow(t, a)
	e.Must(200, "POST", "/v1/sales-orders/"+a+":change", `{"rejected_items": [{"item_no": 1, "reason_code": "LATE"}]}`, order)
	e.reverse(t, d["id"].(string), tag)
	e.Must(201, "POST", deliveries, e.create(a, "1 5 BOX"), "")
	if h := e.inDelivery(t, a); h != "5 BOX" {
		t.Fatalf("in delivery before the withdrawal: got %s, want the 5 BOX the new delivery holds", h)
	}
	_, order = e.confirmedNow(t, a)
	got, _ := e.Must(200, "POST", "/v1/sales-orders/"+a+":withdrawItemRejection", `{"item_no": 1, "reason": "The customer waits"}`, order)
	it := rows(t, got, "items")[0]
	if q := fmt.Sprint(it["quantity"].(map[string]any)["value"], " ", it["in_delivery_quantity"].(map[string]any)["value"], " ", got["complete"]); q != "8 5 false" {
		t.Errorf("the withdrawal: got quantity, in delivery and complete %s, want 8 5 false", q)
	}
	more, _ := e.Must(201, "POST", deliveries, e.create(a), "")
	if s := items(t, more); s != "1: 3 BOX, picked 0" {
		t.Errorf("a delivery after the withdrawal: got %s, want the 3 BOX beyond the open delivery's 5", s)
	}
}
