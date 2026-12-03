package shipping_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
)

// TestWithdrawalWithAnOpenDelivery (batch 110S: T78g × S2b3, S2b7): an order
// of 8 boxes of the bracket ships 5 and has its rest rejected, keeping
// the 5; the goods issue reversed, the 5 are open again and a new
// outbound delivery holds them. The rejection is withdrawn while that
// delivery is open: a withdrawal raises the item's quantity, as a raise
// does with a delivery open, whereas a rejection lowers it below what a
// delivery holds and so waits for it (rejectable); the item has its 8
// boxes again with the 5 still in delivery, and a delivery takes the 3
// beyond them. That open delivery cancelled (batch 109S's S2b7) gives its
// 5 back to the order (giveBack): a cancelled delivery is not open, and a
// new delivery takes the 5 again.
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
	open, openTag := e.Must(201, "POST", deliveries, e.create(a, "1 5 BOX"), "")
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
	e.cancel(t, open["id"].(string), openTag, "Shipped together later")
	if h := e.inDelivery(t, a); h != "3 BOX" {
		t.Errorf("in delivery after the cancellation: got %s, want 3 BOX, the cancelled delivery's 5 given back", h)
	}
	again, _ := e.Must(201, "POST", deliveries, e.create(a), "")
	if s := items(t, again); s != "1: 5 BOX, picked 0" {
		t.Errorf("a delivery after the cancellation: got %s, want the 5 BOX the cancelled delivery held, open again", s)
	}
}

// TestOpenOrdersAfterAWithdrawnRejection (batch 110S: T78g × T91c, batch
// 106F), beside TestOpenOrdersAfterARejectedRest: an order of 8 BOX at
// 1.00 EUR ships 3 and has its rest rejected, so nothing of it is open;
// the rejection withdrawn gives the item its 8 BOX and 8.00 EUR back, so
// the 5 BOX not delivered are open again at 5.00 EUR (the item's net
// value less its delivered share, money.Share). The withdrawal is
// published as sales_order_changed, which marks the tenant due an
// extract.
func TestOpenOrdersAfterAWithdrawnRejection(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Sales.RejectionReasons = []config.RejectionReason{{Code: "LATE", Description: "Delivery too late"}}
	}, "tenancy.org.read", "partner.supplier.read")
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "8 BOX"))
	e.confirmedOn(t, id)
	order := id.String()
	d, tag := e.Must(201, "POST", deliveries, e.create(order, "1 3 BOX"), "")
	_, tag = e.Must(200, "POST", deliveries+"/"+d["id"].(string)+":pick", pick("1 3 BOX"), tag)
	e.issued(t, d["id"].(string), tag)
	_, version := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	e.Must(200, "POST", "/v1/sales-orders/"+order+":change", `{"rejected_items": [{"item_no": 1, "reason_code": "LATE"}]}`, version)
	if got := e.openOrders(t, order); got != "" {
		t.Fatalf("the rest rejected: got %q, want nothing open", got)
	}
	before := len(apitest.Published(t, e.Tenant, outbox.Event{Context: "sales", Name: "sales_order_changed"}))
	_, version = e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	got, _ := e.Must(200, "POST", "/v1/sales-orders/"+order+":withdrawItemRejection", `{"item_no": 1, "reason": "The customer waits"}`, version)
	it := rows(t, got, "items")[0]
	if q, n := it["quantity"].(map[string]any)["value"], it["net_amount"].(map[string]any)["amount"]; q != "8" || n != "8.00" {
		t.Errorf("the item after the withdrawal: got %v BOX worth %v, want 8 worth 8.00", q, n)
	}
	if got := e.openOrders(t, order); got != "5.00 EUR past due false" {
		t.Errorf("the rejection withdrawn: got %q, want the 5 BOX open again, 5.00 EUR, not past due", got)
	}
	if after := len(apitest.Published(t, e.Tenant, outbox.Event{Context: "sales", Name: "sales_order_changed"})); after != before+1 {
		t.Errorf("sales_order_changed events: got %d after the withdrawal, want %d", after, before+1)
	}
}
