package shipping_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Batch 109S's cross-lane checks of cancelling a delivery (S2b7) against
// batch 105F's credit block (T77e, T77f) and batch 108S's rejected item
// rest (T78f).

// TestCancelDeliveryOfABlockedOrder (batch 109S: S2b7 × T77e): Northwind's
// order of 6 BOX of the bracket, confirmed within its credit, has a
// delivery of the 6 created. Its credit limit is then set to 1.00 EUR, and
// a change raising the order to 8 BOX blocks it for credit at 8.00 EUR.
// The delivery, nothing of it issued, is cancelled (a credit block does
// not stop it: it ships nothing): the 6 are no longer in delivery, the
// order stays confirmed and blocked, and the credit block worklist still
// shows the 8.00 EUR its block recorded.
func TestCancelDeliveryOfABlockedOrder(t *testing.T) {
	e := setupWith(t, valued, "credit.limit.write", "sales.order.credit_release")
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "6 BOX"))
	e.confirmedOn(t, id)
	order := id.String()
	d, _ := e.Must(201, "POST", deliveries, e.create(order), "")
	limit, _ := e.Must(201, "POST", "/v1/credit-limits", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "limit": {"amount": "1.00", "currency": "EUR"}}`,
		e.DE, e.customer), "")
	pending, ok := limit["pending_change_id"].(string)
	if !ok {
		t.Fatalf("the credit limit: got pending_change_id %v, want the change waiting for approval", limit["pending_change_id"])
	}
	e.Controller(t)
	e.Approve(t, pending)
	_, otag := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	changed, _ := e.Must(200, "POST", "/v1/sales-orders/"+order+":change", `{"items": [{"item_no": 1, "quantity": {"value": "8", "unit": "BOX"}}]}`, otag)
	if changed["credit_block"] != "blocked" {
		t.Fatalf("credit_block after the increase: got %v, want blocked", changed["credit_block"])
	}
	_, tag := e.Must(200, "GET", deliveries+"/"+d["id"].(string), "", "")
	if got, _ := e.cancel(t, d["id"].(string), tag, "Held while the customer's credit is reviewed"); got["status"] != "cancelled" {
		t.Fatalf("the delivery: got %v, want cancelled", got["status"])
	}
	after, _ := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	if got := fmt.Sprint(after["status"], " ", after["credit_block"]); got != "confirmed blocked" {
		t.Errorf("the order after the cancellation: got %s, want confirmed blocked", got)
	}
	if got := e.orderItem(t, order); got != "0 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's item: got %s, want nothing in delivery", got)
	}
	page, _ := e.Must(200, "GET", "/v1/credit-block-worklist?legal_entity_id="+e.DE.String(), "", "")
	items := rows(t, page, "items")
	if len(items) != 1 {
		t.Fatalf("the worklist: got %d orders, want the blocked one", len(items))
	}
	gross, ok := items[0]["gross_amount"].(map[string]any)
	if !ok {
		t.Fatalf("the worklist's order: got gross_amount %v, want an amount", items[0]["gross_amount"])
	}
	if got, want := fmt.Sprint(items[0]["sales_order_id"], " ", gross["amount"], " ", gross["currency"]), order+" 8.00 EUR"; got != want {
		t.Errorf("the block's record: got %s, want %s, as the block recorded it", got, want)
	}
}

// TestRejectionAfterACancelledDelivery (batch 109S: S2b7 × T78f): an
// order of 8 BOX of the bracket, 3 BOX delivered by a first delivery and
// 2 BOX held by a second, picked and not issued: its rest is not rejected
// while the second holds them (422 sales.order_item_not_rejectable). The
// second is cancelled, which gives the 2 BOX back to the order, so the
// order's rest is rejected: the item is complete at the 3 BOX delivered.
func TestRejectionAfterACancelledDelivery(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Sales.RejectionReasons = []config.RejectionReason{{Code: "LATE", Description: "Delivery too late"}}
	})
	a, _ := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "8 BOX"))
	ship := func(quantity string) (string, string) {
		t.Helper()
		d, tag := e.Must(201, "POST", deliveries, e.create(a, "1 "+quantity+" BOX"), "")
		id, ok := d["id"].(string)
		if !ok {
			t.Fatalf("the delivery of %s BOX: got id %v, want one", quantity, d["id"])
		}
		_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 "+quantity+" BOX"), tag)
		return id, tag
	}
	first, firstTag := ship("3")
	e.issued(t, first, firstTag)
	held, heldTag := ship("2")
	reject := `{"rejected_items": [{"item_no": 1, "reason_code": "LATE"}]}`
	_, order := e.confirmedNow(t, a)
	refused := e.Problem(422, "sales.order_item_not_rejectable", "POST", "/v1/sales-orders/"+a+":change", reject, order)
	if d := fmt.Sprint(refused["detail"]); !strings.Contains(d, "2 BOX in outbound deliveries") {
		t.Errorf("held by an open delivery: got %q, want the 2 BOX in delivery named", d)
	}
	if got, _ := e.cancel(t, held, heldTag, "The customer takes no more"); got["status"] != "cancelled" {
		t.Fatalf("the second delivery: got %v, want cancelled", got["status"])
	}
	if got := e.orderItem(t, a); got != "3 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's item after the cancellation: got %s, want nothing in delivery", got)
	}
	_, order = e.confirmedNow(t, a)
	got, _ := e.Must(200, "POST", "/v1/sales-orders/"+a+":change", reject, order)
	if c := confirmedOf(t, got); c != "3 BOX" || got["complete"] != true {
		t.Errorf("the rejected rest: got %s confirmed, complete %v; want 3 BOX, the delivered part, and complete", c, got["complete"])
	}
}
