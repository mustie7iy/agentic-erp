package sales_test

import (
	"fmt"
	"testing"
)

// TestRejectedRestOfABlockedOrder (batch 108S: T78f × T77e, T77f, batch
// 105F): an order of 10 EA (119.00 gross) within its customer's limit of
// 200.00 has 5 delivered, and a change raising it to 20 EA (238.00) blocks
// it for credit. The rest of its item is then rejected (the lane's
// default 11): the order keeps the 5 delivered at 50.00 net and is
// complete, and stays blocked, as a lower value leaves the block as it
// is; the credit block worklist still shows the 238.00 its block recorded,
// the value it was blocked at. Rejecting the blocked order is refused as
// its cancellation is, since something of it is delivered (409
// sales.order_delivered), and leaves it confirmed and blocked.
func TestRejectedRestOfABlockedOrder(t *testing.T) {
	e := setupRejecting(t)
	buyer := e.buyer(t, "BP70000108", "200.00")
	order := e.placed(t, buyer, e.item(line{quantity: "10", code: "A1"}))
	id := order["id"].(string)
	e.Must(201, "POST", deliveries(id), delivered(order["order_date"].(string), "1 5 EA"), "")
	changed, _ := e.Must(200, "POST", changing(id), `{"items": [{"item_no": 1, "quantity": {"value": "20", "unit": "EA"}}]}`, e.version(t, id))
	if changed["credit_block"] != "blocked" {
		t.Fatalf("credit_block after the increase: got %v, want blocked: 238.00 against 200.00", changed["credit_block"])
	}
	got, tag := e.Must(200, "POST", changing(id), rejecting("", "1 LATE"), e.version(t, id))
	if s := fmt.Sprint(got["credit_block"], " ", got["complete"], " ", amount(t, got, "net_amount")); s != "blocked true 50.00 EUR" {
		t.Errorf("the rest rejected: got %s, want blocked true 50.00 EUR", s)
	}
	page, _ := e.Must(200, "GET", "/v1/credit-block-worklist?legal_entity_id="+e.DE.String()+"&customer_id="+buyer.String(), "", "")
	listed := items(t, page)
	if len(listed) != 1 {
		t.Fatalf("the worklist: got %d orders, want the blocked one", len(listed))
	}
	if g := amount(t, listed[0], "gross_amount"); g != "238.00 EUR" {
		t.Errorf("the worklist's gross value: got %s, want 238.00 EUR, the value the block recorded", g)
	}
	e.Problem(409, "sales.order_delivered", "POST", "/v1/sales-orders/"+id+":rejectCreditBlock", `{"reason": "Not paid"}`, tag)
	e.Problem(409, "sales.order_delivered", "POST", "/v1/sales-orders/"+id+":cancel", `{"reason": "Not paid"}`, tag)
	after, _ := e.Must(200, "GET", "/v1/sales-orders/"+id, "", "")
	if s := fmt.Sprint(after["status"], " ", after["credit_block"]); s != "confirmed blocked" {
		t.Errorf("the order after the refusals: got %s, want confirmed blocked", s)
	}
}
