package sales_test

import (
	"fmt"
	"testing"
)

// TestRejectedRestOfABlockedOrder (batch 108S: T78f × T77e, T77f, batch
// 105F; V063): an order of 10 EA (119.00 gross) within its customer's
// limit of 200.00 has 5 delivered, and a change raising it to 20 EA
// (238.00) blocks it for credit. The rest of its item is then rejected
// (the lane's default 11): the order keeps the 5 delivered at 50.00 net
// and is complete, and the change checks the blocked order again (V063):
// 59.50 gross is within the limit, so the block is lifted and the order
// leaves the credit block worklist. With no block left, rejecting it is
// refused (409 sales.order_not_credit_blocked), and cancelling it is
// refused since something of it is delivered (409 sales.order_delivered).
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
	if s := fmt.Sprint(got["credit_block"], " ", got["complete"], " ", amount(t, got, "net_amount")); s != "none true 50.00 EUR" {
		t.Errorf("the rest rejected: got %s, want none true 50.00 EUR, the block lifted", s)
	}
	page, _ := e.Must(200, "GET", "/v1/credit-block-worklist?legal_entity_id="+e.DE.String()+"&customer_id="+buyer.String(), "", "")
	if listed := items(t, page); len(listed) != 0 {
		t.Errorf("the worklist: got %d orders, want none", len(listed))
	}
	e.Problem(409, "sales.order_not_credit_blocked", "POST", "/v1/sales-orders/"+id+":rejectCreditBlock", `{"reason": "Not paid"}`, tag)
	e.Problem(409, "sales.order_delivered", "POST", "/v1/sales-orders/"+id+":cancel", `{"reason": "Not paid"}`, tag)
	after, _ := e.Must(200, "GET", "/v1/sales-orders/"+id, "", "")
	if s := fmt.Sprint(after["status"], " ", after["credit_block"]); s != "confirmed none" {
		t.Errorf("the order after the refusals: got %s, want confirmed none", s)
	}
}
