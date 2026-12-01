package shipping_test

import (
	"fmt"
	"testing"
)

// Batch 105F's cross-lane checks of an order blocked for credit and its
// rejection (T77e, T77f) against closing its delivery short (S2b6, batch
// 106S) and a quantity change that keeps the promise (S2j5, batch 107S).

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

// TestRejectionOfAnOrderBlockedByARaise (batch 105F: T77e, T77f × S2j5):
// Northwind's order of 6 BOX of the bracket, asked for on 5 January 2099,
// is confirmed from stock within its credit. Its credit limit is then set
// to 1.00 EUR, and a change raising the order to 8 BOX blocks it: the 6
// BOX promised are kept on their line and the 2 added confirmed from the
// stock that promise does not take (S2j5), and the block records the
// order's new gross value (T77e). Rejected (T77f), the order is cancelled
// and its 8 BOX are no longer promised: another order of 10 BOX is
// confirmed the 10 BOX in stock, as after a cancellation.
func TestRejectionOfAnOrderBlockedByARaise(t *testing.T) {
	e := setupWith(t, valued, "credit.limit.write", "sales.order.credit_release")
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "6 BOX"))
	if got := confirmedOf(t, e.confirmedOn(t, id)); got != "6 BOX" {
		t.Fatalf("confirmed: got %s, want 6 BOX from stock", got)
	}
	order := id.String()
	limit, _ := e.Must(201, "POST", "/v1/credit-limits", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "limit": {"amount": "1.00", "currency": "EUR"}}`,
		e.DE, e.customer), "")
	e.Controller(t)
	e.Approve(t, limit["pending_change_id"].(string))
	_, tag := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	changed, tag := e.Must(200, "POST", "/v1/sales-orders/"+order+":change", `{"items": [{"item_no": 1, "quantity": {"value": "8", "unit": "BOX"}}]}`, tag)
	if got, want := fmt.Sprint(changed["credit_block"], ": ", confirmedOf(t, changed), ": ", linesOf(t, changed)), "blocked: 8 BOX: 1:2099-01-05 8 BOX"; got != want {
		t.Errorf("raised: got %s, want %s (the 6 kept, the 2 added from stock, blocked)", got, want)
	}
	page, _ := e.Must(200, "GET", "/v1/credit-block-worklist?legal_entity_id="+e.DE.String(), "", "")
	items := rows(t, page, "items")
	if len(items) != 1 {
		t.Fatalf("the worklist: got %d orders, want the raised one", len(items))
	}
	gross := items[0]["gross_amount"].(map[string]any)
	if got, want := fmt.Sprint(items[0]["sales_order_id"], " ", gross["amount"], " ", gross["currency"]), order+" 8.00 EUR"; got != want {
		t.Errorf("the block's record: got %s, want %s, the order's gross value after the raise (8 BOX at 1.00, no tax)", got, want)
	}
	rejected, _ := e.Must(200, "POST", "/v1/sales-orders/"+order+":rejectCreditBlock", `{"reason": "Not paid"}`, tag)
	if got := fmt.Sprint(rejected["status"], " ", rejected["credit_block"]); got != "cancelled rejected" {
		t.Errorf("rejected: got %s, want cancelled rejected", got)
	}
	other := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "10 BOX"))
	if got := confirmedOf(t, e.confirmedOn(t, other)); got != "10 BOX" {
		t.Errorf("another order after the rejection: got %s, want the 10 BOX in stock, none still promised to the rejected order", got)
	}
}
