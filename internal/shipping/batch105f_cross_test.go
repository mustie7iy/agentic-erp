package shipping_test

import (
	"fmt"
	"testing"
)

// Batch 105F's cross-lane check of rejecting an order blocked for credit
// (T77f) against closing its delivery short (S2b6, batch 106S).

// TestRejectionAfterCloseShort (batch 105F: T77f × S2b6): Northwind's
// order of 10 BOX of the bracket, confirmed within its credit, is
// delivered: 4 BOX issued, the delivery closed short, the 6 open on the
// order again. Its credit limit is then set to 1.00 EUR, and a change
// raising the order to 12 BOX blocks it for credit. Something of it is
// delivered, so its rejection is refused as its cancellation is (409
// sales.order_delivered), and it stays confirmed and blocked.
func TestRejectionAfterCloseShort(t *testing.T) {
	e := setupWith(t, valued, "credit.limit.write", "sales.order.credit_release")
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "10 BOX"))
	e.confirmedOn(t, id)
	order := id.String()
	d, tag := e.picked(t, order, "1 10 BOX")
	_, tag = e.partly(t, d, tag, part("1 4 BOX", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+d+":pick", pick("1 4 BOX"), tag)
	e.closeShort(t, d, tag)
	limit, _ := e.Must(201, "POST", "/v1/credit-limits", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "limit": {"amount": "1.00", "currency": "EUR"}}`,
		e.DE, e.customer), "")
	e.Controller(t)
	e.Approve(t, limit["pending_change_id"].(string))
	o, tag := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	changed, tag := e.Must(200, "POST", "/v1/sales-orders/"+order+":change", `{"items": [{"item_no": 1, "quantity": {"value": "12", "unit": "BOX"}}]}`, tag)
	if changed["credit_block"] != "blocked" {
		t.Fatalf("credit_block after the increase: got %v (before %v), want blocked", changed["credit_block"], o["credit_block"])
	}
	const reason = `{"reason": "Not paid"}`
	e.Problem(409, "sales.order_delivered", "POST", "/v1/sales-orders/"+order+":rejectCreditBlock", reason, tag)
	e.Problem(409, "sales.order_delivered", "POST", "/v1/sales-orders/"+order+":cancel", reason, tag)
	after, _ := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	if got := fmt.Sprint(after["status"], " ", after["credit_block"]); got != "confirmed blocked" {
		t.Errorf("the order after the refusals: got %s, want confirmed blocked", got)
	}
	if got := e.orderItem(t, order); got != "4 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's item: got %s, want the 4 delivered kept", got)
	}
}
