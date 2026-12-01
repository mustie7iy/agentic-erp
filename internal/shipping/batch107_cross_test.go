package shipping_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Batch 107S's cross-lane check of a quantity change keeping the promise
// (S2j5) against a delivery closed short (S2b6, batch 106S).

// TestQuantityChangeAfterCloseShort (batch 107S: S2j5 × S2b6): the
// bracket has 10 days' lead time at P1 and an order of 12 BOX asked for on
// 5 January 2099 is confirmed the 10 BOX in stock. Its delivery of the
// 10, issued in part (4 BOX) and closed short, gives the 6 back to the
// order item, which keeps its confirmation. Raised, the item keeps the 10
// on their day and only the rest is checked: the stock left is the item's
// own promise, so nothing more is confirmed and nothing moves later. Cut,
// it loses the cut off its line, never below the 4 delivered, which a cut
// below them is refused for.
func TestQuantityChangeAfterCloseShort(t *testing.T) {
	e := setup(t)
	e.leadTime(t, e.bracket, 10)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	if got := confirmedOf(t, e.confirmedOn(t, id)); got != "10 BOX" {
		t.Fatalf("confirmed: got %s, want the stock alone, 10 BOX", got)
	}
	d, tag := e.picked(t, id.String(), "1 10 BOX")
	_, tag = e.partly(t, d, tag, part("1 4 BOX", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+d+":pick", pick("1 4 BOX"), tag)
	e.closeShort(t, d, tag)
	for _, c := range []struct{ name, quantity, want string }{
		{"raised: the promise kept", "14", "10 BOX: 1:2099-01-05 10 BOX: 4 delivered, 0 in delivery, 0 billed"},
		{"cut: off its line, not below what is delivered", "5", "5 BOX: 1:2099-01-05 5 BOX: 4 delivered, 0 in delivery, 0 billed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := e.changedOn(t, id, sales.OrderChangeInput{Items: boxes(c.quantity)})
			if got := confirmedOf(t, o) + ": " + linesOf(t, o) + ": " + e.orderItem(t, id.String()); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	_, tag = e.Must(200, "GET", "/v1/sales-orders/"+id.String(), "", "")
	e.Problem(422, "sales.quantity_below_delivered", "POST", "/v1/sales-orders/"+id.String()+":change",
		`{"reason": "Fewer", "items": [{"item_no": 1, "quantity": {"value": "3", "unit": "BOX"}}]}`, tag)
}
